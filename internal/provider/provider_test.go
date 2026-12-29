package provider

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"
)

func TestProviderVersion(t *testing.T) {
	if _, err := New([]byte("# orch-provider-v2\n")); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
	if _, err := New(nil); !errors.Is(err, ErrUnavailable) {
		t.Fatal(err)
	}
}
func TestProviderProcess(t *testing.T) {
	if os.Getenv("ORCH_VERIFY_ISOLATION") != "1" {
		t.Skip("requires bwrap")
	}
	b, err := os.ReadFile("../../providers/reference.sh")
	if err != nil {
		t.Fatal(err)
	}
	p, err := New(b)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	v, err := p.Call(ctx, root, "M-1", Upper, "abc")
	if err != nil || v != "ABC" {
		t.Fatal(v, err)
	}
	v, err = p.Call(ctx, root, "M-2", Digest, v)
	if err != nil || v != "sha256:b5d4045c3f466fa91fe2cc6abe79232a1a57cdf104f7a26e716e0a1e2789df78" {
		t.Fatal(v, err)
	}
	for _, code := range []string{"printf wrong", "head -c 1048577 /dev/zero", "exit 1"} {
		bad, err := New([]byte("# orch-provider-v1\n" + code))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := bad.Call(ctx, root, "M-3", Upper, "abc"); err == nil {
			t.Fatal(code)
		}
	}
	slow, _ := New([]byte("# orch-provider-v1\nsleep 30"))
	short, stop := context.WithTimeout(ctx, 200*time.Millisecond)
	defer stop()
	if _, err := slow.Call(short, root, "M-4", Upper, "abc"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
		t.Fatal(files, err)
	}
}
