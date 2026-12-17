package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestValidatePathsAcceptsSiblingDirectories(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	gotSrc, gotDest, err := ValidatePaths(src, filepath.Join(base, "dest"))
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc != src {
		t.Fatalf("src = %q", gotSrc)
	}
	if gotDest != filepath.Join(base, "dest") {
		t.Fatalf("dest = %q", gotDest)
	}
}

func TestValidatePathsRejectsSymlinkedLayouts(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hello.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(src, alias); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if _, _, err := ValidatePaths(alias, filepath.Join(base, "ws1")); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("symlinked source error = %v, want %v", err, ErrInvalidSource)
	}
	if _, _, err := ValidatePaths(src, filepath.Join(alias, "child")); !errors.Is(err, ErrOverlappingPaths) {
		t.Fatalf("symlinked destination overlap error = %v, want %v", err, ErrOverlappingPaths)
	}

	container := filepath.Join(base, "container")
	realSrc := filepath.Join(container, "src")
	if err := os.MkdirAll(realSrc, 0o755); err != nil {
		t.Fatal(err)
	}
	linkToContainer := filepath.Join(base, "link-container")
	if err := os.Symlink(container, linkToContainer); err != nil {
		t.Fatal(err)
	}
	gotSrc, gotDest, err := ValidatePaths(filepath.Join(linkToContainer, "src"), filepath.Join(base, "ws2"))
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc != realSrc {
		t.Fatalf("resolved source = %q, want %q", gotSrc, realSrc)
	}
	if gotDest != filepath.Join(base, "ws2") {
		t.Fatalf("dest = %q", gotDest)
	}

	outside := filepath.Join(base, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	linkToOutside := filepath.Join(base, "link-outside")
	if err := os.Symlink(outside, linkToOutside); err != nil {
		t.Fatal(err)
	}
	gotSrc, gotDest, err = ValidatePaths(src, filepath.Join(linkToOutside, "child"))
	if err != nil {
		t.Fatal(err)
	}
	if gotSrc != src {
		t.Fatalf("src = %q", gotSrc)
	}
	if want := filepath.Join(outside, "child"); gotDest != want {
		t.Fatalf("resolved dest = %q, want %q", gotDest, want)
	}
}

func TestCopyTreeRefusesSymlinkedDestinationParentInsideSource(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "hello.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(src, alias); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if err := CopyTree(src, filepath.Join(alias, "nested")); !errors.Is(err, ErrOverlappingPaths) {
		t.Fatalf("error = %v, want %v", err, ErrOverlappingPaths)
	}
	if _, err := os.Stat(filepath.Join(src, "nested")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination was created inside source: %v", err)
	}
	if err := CopyTree(alias, filepath.Join(base, "copy")); !errors.Is(err, ErrInvalidSource) {
		t.Fatalf("symlinked source error = %v, want %v", err, ErrInvalidSource)
	}
	if _, err := os.Stat(filepath.Join(base, "copy")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination created for symlinked source: %v", err)
	}
}

func TestValidatePathsRejectsBadLayouts(t *testing.T) {
	base := t.TempDir()
	src := filepath.Join(base, "source")
	if err := os.Mkdir(src, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(base, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(base, "existing")
	if err := os.Mkdir(existing, 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name string
		src  string
		dest string
		want error
	}{
		{"empty source", "", filepath.Join(base, "d1"), ErrInvalidSource},
		{"empty destination", src, "", ErrInvalidSource},
		{"missing source", filepath.Join(base, "nope"), filepath.Join(base, "d2"), ErrInvalidSource},
		{"source is a file", file, filepath.Join(base, "d3"), ErrInvalidSource},
		{"destination exists", src, existing, ErrDestinationExists},
		{"destination inside source", src, filepath.Join(src, "child"), ErrOverlappingPaths},
		{"source inside destination", filepath.Join(base, "nested", "src"), filepath.Join(base, "nested"), ErrInvalidSource},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := ValidatePaths(tc.src, tc.dest)
			if !errors.Is(err, tc.want) {
				t.Fatalf("error = %v, want %v", err, tc.want)
			}
		})
	}
}
