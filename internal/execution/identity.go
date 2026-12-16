package execution

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// ErrProcessIdentity reports that the identity of a process could not be read.
var ErrProcessIdentity = errors.New("process identity unavailable")

// ProcessIdentity returns a stable identity for pid: the kernel boot id and
// the process start time from /proc. A recycled PID gets a different start
// time, and a PID recorded before a reboot gets a different boot id, so a
// reconciled attempt is never confused with an unrelated process.
func ProcessIdentity(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("%w: invalid pid %d", ErrProcessIdentity, pid)
	}
	bootID, err := readBootID()
	if err != nil {
		return "", err
	}
	_, start, err := readProcStat(pid)
	if err != nil {
		return "", err
	}
	return bootID + ":" + start, nil
}

// Alive reports whether pid still exists with exactly identity and is not a
// zombie. A missing, empty or different identity is not alive.
func Alive(pid int, identity string) bool {
	if pid <= 0 || identity == "" {
		return false
	}
	state, _, err := readProcStat(pid)
	if err != nil {
		return false
	}
	switch state {
	case "Z", "X", "x":
		return false
	}
	current, err := ProcessIdentity(pid)
	if err != nil {
		return false
	}
	return current == identity
}

func readBootID() (string, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", fmt.Errorf("%w: boot id: %v", ErrProcessIdentity, err)
	}
	bootID := strings.TrimSpace(string(raw))
	if bootID == "" {
		return "", fmt.Errorf("%w: empty boot id", ErrProcessIdentity)
	}
	return bootID, nil
}

// readProcStat returns the state (field 3) and start time (field 22) from
// /proc/<pid>/stat. The comm field can contain spaces and parentheses, so the
// fields are only split after its last closing parenthesis.
func readProcStat(pid int) (state, start string, err error) {
	raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrProcessIdentity, err)
	}
	text := string(raw)
	end := strings.LastIndexByte(text, ')')
	if end < 0 || end+2 > len(text) {
		return "", "", fmt.Errorf("%w: malformed stat for %d", ErrProcessIdentity, pid)
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) < 20 {
		return "", "", fmt.Errorf("%w: short stat for %d", ErrProcessIdentity, pid)
	}
	return fields[0], fields[19], nil
}
