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
