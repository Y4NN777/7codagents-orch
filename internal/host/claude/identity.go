package claude

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

var errProcessIdentity = errors.New("claude: process identity unavailable")

// processIdentity returns boot_id:starttime for pid from /proc so the
// controller can persist a crash-reconciliation identity that survives PID
// reuse and reboots.
func processIdentity(pid int) (string, error) {
	if pid <= 0 {
		return "", fmt.Errorf("%w: invalid pid %d", errProcessIdentity, pid)
	}
	rawBoot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "", fmt.Errorf("%w: boot id: %v", errProcessIdentity, err)
	}
	bootID := strings.TrimSpace(string(rawBoot))
	if bootID == "" {
		return "", fmt.Errorf("%w: empty boot id", errProcessIdentity)
	}
	rawStat, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return "", fmt.Errorf("%w: %v", errProcessIdentity, err)
	}
	text := string(rawStat)
	end := strings.LastIndexByte(text, ')')
	if end < 0 || end+2 > len(text) {
		return "", fmt.Errorf("%w: malformed stat for %d", errProcessIdentity, pid)
	}
	fields := strings.Fields(text[end+2:])
	if len(fields) < 20 {
		return "", fmt.Errorf("%w: short stat for %d", errProcessIdentity, pid)
	}
	return bootID + ":" + fields[19], nil
}
