package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func input(t *testing.T) Spec {
	t.Helper()
	base := t.TempDir()
	source := filepath.Join(base, "source")
	if err := os.Mkdir(source, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "greet.sh"), []byte("#!/bin/bash\nprintf 'hello\\n'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return Spec{Root: filepath.Join(base, "workspaces"), Source: source, MissionID: "M-1", AssignmentID: "A-1"}
}

func TestPrepareOwnedIndependentRepository(t *testing.T) {
	spec := input(t)
	m, err := Prepare(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if m.SchemaVersion != "1" || m.MissionID != spec.MissionID || m.AssignmentID != spec.AssignmentID || m.Isolation != "advisory" || len(m.InputDigest) != 64 || len(m.BaseRevision) != 40 {
		t.Fatalf("manifest = %+v", m)
	}
	data, err := os.ReadFile(filepath.Join(filepath.Dir(m.Path), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var persisted Manifest
	if err := json.Unmarshal(data, &persisted); err != nil || persisted != m {
		t.Fatalf("persisted = %+v; %v", persisted, err)
	}
	cmd := exec.Command("git", "-C", m.Path, "rev-parse", "HEAD")
	got, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(got)) != m.BaseRevision {
		t.Fatalf("head = %s; %v", got, err)
	}
	info, err := os.Stat(filepath.Join(m.Path, "greet.sh"))
	if err != nil || info.Mode()&0o111 == 0 {
		t.Fatalf("executable bit: %v %v", info, err)
	}
	if err := os.WriteFile(filepath.Join(m.Path, "greet.sh"), []byte("changed"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err = os.ReadFile(filepath.Join(spec.Source, "greet.sh"))
	if err != nil || string(got) == "changed" {
		t.Fatalf("source mutated: %s %v", got, err)
	}
	if _, err := Prepare(context.Background(), spec); !errors.Is(err, ErrExists) {
		t.Fatalf("collision: %v", err)
	}
	got, _ = os.ReadFile(filepath.Join(m.Path, "greet.sh"))
	if string(got) != "changed" {
		t.Fatal("collision overwrote existing workspace")
	}
}

func TestPrepareDigestAndRepositoriesAreIndependent(t *testing.T) {
	spec := input(t)
	one, err := Prepare(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	spec.AssignmentID = "A-2"
	two, err := Prepare(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if one.Path == two.Path || one.InputDigest != two.InputDigest {
		t.Fatalf("one=%+v two=%+v", one, two)
	}
	if err := os.WriteFile(filepath.Join(spec.Source, "greet.sh"), []byte("different"), 0o755); err != nil {
		t.Fatal(err)
	}
	spec.AssignmentID = "A-3"
	three, err := Prepare(context.Background(), spec)
	if err != nil || three.InputDigest == one.InputDigest {
		t.Fatalf("changed input: %+v %v", three, err)
	}
}

func TestPrepareRejectsUnsafeInputs(t *testing.T) {
	for _, scenario := range []string{"mission escape", "assignment escape", "symlink source", "symlink file", "symlink root", "git metadata", "root in source", "isolation"} {
		t.Run(scenario, func(t *testing.T) {
			spec := input(t)
			switch scenario {
			case "mission escape":
				spec.MissionID = "../escape"
			case "assignment escape":
				spec.AssignmentID = "../escape"
			case "symlink source":
				link := spec.Source + "-link"
				if err := os.Symlink(spec.Source, link); err != nil {
					t.Fatal(err)
				}
				spec.Source = link
			case "symlink file":
				if err := os.Symlink("greet.sh", filepath.Join(spec.Source, "link")); err != nil {
					t.Fatal(err)
				}
			case "symlink root":
				if err := os.Symlink(spec.Source, spec.Root); err != nil {
					t.Fatal(err)
				}
			case "git metadata":
				if err := os.Mkdir(filepath.Join(spec.Source, ".git"), 0o700); err != nil {
					t.Fatal(err)
				}
			case "root in source":
				spec.Root = filepath.Join(spec.Source, "workspaces")
			case "isolation":
				spec.RequireIsolation = true
			}
			if _, err := Prepare(context.Background(), spec); err == nil {
				t.Fatal("unsafe input accepted")
			}
			if _, err := os.Stat(filepath.Join(spec.Source, "greet.sh")); err != nil {
				t.Fatal("source was removed")
			}
		})
	}
}

func TestPrepareIgnoresAmbientGitConfiguration(t *testing.T) {
	spec := input(t)
	t.Setenv("GIT_DIR", filepath.Join(spec.Source, "unrelated"))
	t.Setenv("GIT_WORK_TREE", spec.Source)
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "core.hooksPath")
	t.Setenv("GIT_CONFIG_VALUE_0", spec.Source)
	if _, err := Prepare(context.Background(), spec); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(spec.Source, "unrelated")); !os.IsNotExist(err) {
		t.Fatalf("ambient GIT_DIR used: %v", err)
	}
}

func TestPrepareCancelledAndOversizedInputs(t *testing.T) {
	spec := input(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Prepare(ctx, spec); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
	file, err := os.Create(filepath.Join(spec.Source, "large"))
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(17 << 20); err != nil {
		t.Fatal(err)
	}
	file.Close()
	if _, err := Prepare(context.Background(), spec); err == nil {
		t.Fatal("oversized snapshot accepted")
	}
	if _, err := os.Stat(filepath.Join(spec.Root, spec.MissionID, spec.AssignmentID)); !os.IsNotExist(err) {
		t.Fatalf("failed preparation left reservation: %v", err)
	}
}

func TestPrepareAccountsForEmptyDirectories(t *testing.T) {
	t.Run("input identity", func(t *testing.T) {
		spec := input(t)
		one, err := Prepare(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Mkdir(filepath.Join(spec.Source, "empty"), 0o755); err != nil {
			t.Fatal(err)
		}
		spec.AssignmentID = "A-2"
		two, err := Prepare(context.Background(), spec)
		if err != nil {
			t.Fatal(err)
		}
		if one.InputDigest == two.InputDigest {
			t.Fatal("empty directory changed input without changing its digest")
		}
	})
	t.Run("entry bound", func(t *testing.T) {
		spec := input(t)
		for i := 0; i < 1025; i++ {
			if err := os.Mkdir(filepath.Join(spec.Source, "d"+strconv.Itoa(i)), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := Prepare(context.Background(), spec); err == nil {
			t.Fatal("unbounded directory entries accepted")
		}
	})
}
