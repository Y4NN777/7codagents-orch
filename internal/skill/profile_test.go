package skill

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func apply(t *testing.T, r Request) Preview {
	t.Helper()
	preview, err := Change(r)
	if err != nil || preview.Applied || preview.Approval == "" {
		t.Fatalf("preview %v: %v", preview, err)
	}
	r.Approval = preview.Approval
	done, err := Change(r)
	if err != nil || !done.Applied {
		t.Fatal(done, err)
	}
	return done
}
func TestLifecycle(t *testing.T) {
	source := sample(t)
	profile := t.TempDir()
	dest := filepath.Join(profile, "skills", "greet")
	write(t, profile, "skills/other/user.txt", "retain")
	req := Request{Profile: profile, Name: "greet", Source: source, Action: "install"}
	p, err := Change(req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(dest); !os.IsNotExist(err) {
		t.Fatal("preview wrote skill")
	}
	write(t, source, "references/demo.txt", "changed")
	req.Approval = p.Approval
	if _, err := Change(req); !errors.Is(err, ErrConflict) {
		t.Fatal("stale review", err)
	}
	req.Approval = ""
	first := apply(t, req)
	if _, err := Change(req); !errors.Is(err, ErrConflict) {
		t.Fatal("duplicate install", err)
	}
	req.Action = "update"
	write(t, source, "references/demo.txt", "second")
	second := apply(t, req)
	if first.After == second.After {
		t.Fatal("unchanged")
	}
	req.Source = ""
	req.Action = "restore"
	req.Version = first.After
	apply(t, req)
	current, err := Inspect(dest)
	if err != nil || current.Digest != first.After {
		t.Fatal("restore failed", err)
	}
	req.Action = "remove"
	req.Version = ""
	apply(t, req)
	if _, err := os.Stat(dest); !os.IsNotExist(err) {
		t.Fatal("not removed")
	}
	if b, err := os.ReadFile(filepath.Join(profile, "skills/other/user.txt")); err != nil || string(b) != "retain" {
		t.Fatal("unrelated file lost")
	}
	h, err := History(profile, "greet")
	if err != nil || len(h) != 4 || h[2].Action != "restore" {
		t.Fatal(h, err)
	}
}
func TestLocalChanges(t *testing.T) {
	for _, kind := range []string{"unowned", "custom", "deleted", "linked"} {
		t.Run(kind, func(t *testing.T) {
			profile, source := t.TempDir(), sample(t)
			req := Request{Profile: profile, Name: "greet", Source: source, Action: "install"}
			dest := filepath.Join(profile, "skills", "greet")
			switch kind {
			case "unowned":
				write(t, dest, "mine", "retain")
			case "custom":
				apply(t, req)
				write(t, dest, "extra.txt", "retain")
				req.Action = "update"
			case "deleted":
				apply(t, req)
				if err := os.Rename(dest, dest+".saved"); err != nil {
					t.Fatal(err)
				}
				req.Action = "update"
			case "linked":
				if err := os.Symlink(t.TempDir(), filepath.Join(profile, "skills")); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := Change(req); err == nil {
				t.Fatal("would overwrite local change")
			}
		})
	}
}

func TestProfileControls(t *testing.T) {
	src, root := sample(t), t.TempDir()
	initial := apply(t, Request{Profile: root, Name: "greet", Action: "install", Source: src})
	change := func(action string) Request { return Request{Profile: root, Name: "greet", Action: action} }
	apply(t, change("pin"))
	write(t, src, "references/demo.txt", "new")
	update := change("update")
	update.Source = src
	if _, err := Change(update); !errors.Is(err, ErrConflict) {
		t.Fatal("ignored pin", err)
	}
	apply(t, change("disable"))
	if _, err := os.Stat(filepath.Join(root, "skills", "greet")); !os.IsNotExist(err) {
		t.Fatal("disabled package was visible")
	}
	apply(t, change("lock"))
	for _, cmd := range []string{"enable", "remove", "unpin", "restore"} {
		if _, err := Change(change(cmd)); !errors.Is(err, ErrConflict) {
			t.Fatal(cmd, err)
		}
	}
	apply(t, change("unlock"))
	if seen := apply(t, change("enable")); seen.After != initial.After {
		t.Fatal("reloaded changed source")
	}
	apply(t, change("unpin"))
	apply(t, update)
}
func TestProfileConflicts(t *testing.T) {
	root := t.TempDir()
	req := Request{Profile: root, Name: "greet", Action: "install", Source: sample(t)}
	_, release, err := lockProfile(root, "greet")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Change(req); !errors.Is(err, ErrConflict) {
		t.Fatal("concurrent mutation accepted", err)
	}
	release()
	first := apply(t, req)
	req.Source = ""
	req.Action = "remove"
	apply(t, req)
	write(t, root, ".orch-skills/greet/000000001/snapshot/greet/references/demo.txt", "broken")
	req.Action = "restore"
	req.Version = first.After
	if _, err := Change(req); !errors.Is(err, ErrConflict) {
		t.Fatal("damaged archive accepted", err)
	}
}
