package isolation

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStartRegistered(t *testing.T) {
	for _, deny := range []bool{true, false} {
		path := filepath.Join(t.TempDir(), "marker")
		cmd := exec.Command("/bin/sh", "-c", `printf '%s:%s:' "$$" "$2" > "$1"; cat >> "$1"`, "stub", path, "literal $(data)")
		cmd.Stdin = strings.NewReader("unchanged prompt")
		refused := errors.New("not recorded")
		registered := 0
		identity, err := StartRegistered(cmd, func(pid int) (string, error) { return fmt.Sprint(pid), nil }, func(pid int, id string) error {
			if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) || pid <= 0 || id != fmt.Sprint(pid) {
				t.Fatal(pid, id, e)
			}
			registered = pid
			if deny {
				return refused
			}
			return nil
		})
		if deny {
			if !errors.Is(err, refused) || cmd.ProcessState == nil || registered == 0 {
				t.Fatal(err)
			}
			if _, e := os.Stat(path); !errors.Is(e, os.ErrNotExist) {
				t.Fatal("command ran without registration")
			}
			continue
		}
		if err != nil || identity != fmt.Sprint(registered) {
			t.Fatal(identity, err)
		}
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != identity+":literal $(data):unchanged prompt" {
			t.Fatal(string(data), err)
		}
	}
}
