//go:build linux

// Package execution supervises trusted local fixture processes. Process-group
// control is not filesystem, network, credential or hostile-child isolation.
package execution

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
)

var (
	ErrUnsupported = errors.New("execution: mandatory isolation unsupported")
	ErrAdvisory    = errors.New("execution: advisory execution requires explicit consent")
	ErrUncertain   = errors.New("execution: process state uncertain")
	ErrBusy        = errors.New("execution: controller already owns this state")
)

type Identity struct {
	PID        int    `json:"pid"`
	Group      int    `json:"group"`
	BootID     string `json:"boot_id"`
	StartTicks string `json:"start_ticks"`
}

type Record struct {
	SchemaVersion         string    `json:"schema_version"`
	Revision              int64     `json:"revision"`
	ID                    string    `json:"run_id"`
	MissionID             string    `json:"mission_id"`
	AssignmentID          string    `json:"assignment_id"`
	Workspace             string    `json:"workspace"`
	StateDir              string    `json:"state_dir"`
	State                 string    `json:"state"`
	Reason                string    `json:"reason,omitempty"`
	Process               Identity  `json:"process"`
	Deadline              time.Time `json:"deadline"`
	Argv                  []string  `json:"argv"`
	ExitCode              *int      `json:"exit_code,omitempty"`
	CancellationRequested bool      `json:"cancellation_requested"`
	TerminationConfirmed  bool      `json:"termination_confirmed"`
	OutputTruncated       bool      `json:"output_truncated"`
}

type Spec struct {
	ID               string
	MissionID        string
	AssignmentID     string
	Workspace        string
	StateDir         string
	Argv             []string
	Deadline         time.Time
	Grace            time.Duration
	OutputLimit      int64
	AllowAdvisory    bool
	RequireIsolation bool
	CancelFile       string
}

// Observe must durably persist each observation before returning. In
// particular, launch intent must be committed before any process is created.
type Observe func(Record) error

func Run(ctx context.Context, spec Spec, observe Observe) (Record, error) {
	if err := ctx.Err(); err != nil {
		return Record{}, err
	}
	if spec.RequireIsolation {
		return Record{}, ErrUnsupported
	}
	if !spec.AllowAdvisory {
		return Record{}, ErrAdvisory
	}
	if !mission.ValidID(spec.ID) || !mission.ValidID(spec.MissionID) || !mission.ValidID(spec.AssignmentID) || len(spec.Argv) == 0 || !filepath.IsAbs(spec.Argv[0]) || observe == nil {
		return Record{}, errors.New("execution: IDs, argv and durable observer required")
	}
	if !spec.Deadline.After(time.Now()) || time.Until(spec.Deadline) > 24*time.Hour {
		return Record{}, errors.New("execution: deadline must be within 24 hours")
	}
	info, err := os.Lstat(spec.Workspace)
	if err != nil || !info.IsDir() {
		return Record{}, errors.New("execution: real workspace directory required")
	}
	if !filepath.IsAbs(spec.Workspace) || !filepath.IsAbs(spec.StateDir) {
		return Record{}, errors.New("execution: absolute workspace and state paths required")
	}
	if spec.Grace == 0 {
		spec.Grace = 200 * time.Millisecond
	}
	if spec.Grace < 0 || spec.Grace > 5*time.Second {
		return Record{}, errors.New("execution: grace must be between 0 and 5 seconds")
	}
	if spec.OutputLimit == 0 {
		spec.OutputLimit = 1 << 20
	}
	if spec.OutputLimit < 1 || spec.OutputLimit > 16<<20 {
		return Record{}, errors.New("execution: output limit must be between 1 byte and 16 MiB per stream")
	}
	if err := os.Mkdir(spec.StateDir, 0o700); err != nil {
		return Record{}, err
	}
	for _, name := range []string{"home", "tmp"} {
		if err := os.Mkdir(filepath.Join(spec.StateDir, name), 0o700); err != nil {
			return Record{}, err
		}
	}
	stdout, err := os.OpenFile(filepath.Join(spec.StateDir, "stdout.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Record{}, err
	}
	defer stdout.Close()
	stderr, err := os.OpenFile(filepath.Join(spec.StateDir, "stderr.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return Record{}, err
	}
	defer stderr.Close()
	r := Record{SchemaVersion: "1", Revision: 1, ID: spec.ID, MissionID: spec.MissionID, AssignmentID: spec.AssignmentID, Workspace: spec.Workspace, StateDir: spec.StateDir, State: "Intent", Deadline: spec.Deadline, Argv: append([]string(nil), spec.Argv...)}
	if err := observe(r); err != nil {
		return r, err
	}
	if err := ctx.Err(); err != nil {
		r.State, r.Reason, r.TerminationConfirmed, r.CancellationRequested = "Finished", "cancelled", true, true
		r.Revision++
		return r, observe(r)
	}
	overflow := make(chan struct{}, 1)
	var once sync.Once
	limitOut := &boundedWriter{file: stdout, left: spec.OutputLimit, overflow: overflow, once: &once}
	limitErr := &boundedWriter{file: stderr, left: spec.OutputLimit, overflow: overflow, once: &once}
	cmd := exec.Command(spec.Argv[0], spec.Argv[1:]...)
	cmd.Dir = spec.Workspace
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C", "HOME=" + filepath.Join(spec.StateDir, "home"), "TMPDIR=" + filepath.Join(spec.StateDir, "tmp"), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Stdout, cmd.Stderr = limitOut, limitErr
	cmd.WaitDelay = 100 * time.Millisecond
	if err := cmd.Start(); err != nil {
		r.State, r.Reason, r.TerminationConfirmed = "Finished", "launch_failed", true
		r.Revision++
		return r, errors.Join(err, observe(r))
	}
	r.Process, err = readIdentity(cmd.Process.Pid)
	if err != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
		r.State, r.Reason = "Uncertain", "identity_unavailable"
		r.Revision++
		return r, errors.Join(err, ErrUncertain, observe(r))
	}
	r.State = "Running"
	r.Revision++
	if err := observe(r); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		cleanupErr := terminateGroup(cleanupCtx, r.Process, spec.Grace)
		cancel()
		if cleanupErr == nil {
			_ = cmd.Wait()
		}
		r.State, r.Reason, r.TerminationConfirmed = "Uncertain", "persistence_failed", cleanupErr == nil
		return r, errors.Join(err, cleanupErr)
	}
	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	deadline := time.NewTimer(time.Until(spec.Deadline))
	defer deadline.Stop()
	tick := time.NewTicker(20 * time.Millisecond)
	defer tick.Stop()
	var waitErr error
	finished := false
	for !finished {
		select {
		case waitErr = <-wait:
			finished = true
		case <-ctx.Done():
			r.Reason = "cancelled"
			finished = true
		case <-deadline.C:
			r.Reason = "timeout"
			finished = true
		case <-overflow:
			r.Reason = "output_limit"
			finished = true
		case <-tick.C:
			if spec.CancelFile != "" {
				if _, err := os.Lstat(spec.CancelFile); err == nil {
					r.Reason = "cancelled"
					finished = true
				} else if !errors.Is(err, fs.ErrNotExist) {
					r.Reason = "cancel_check_failed"
					finished = true
				}
			}
		}
	}
	cancelled := r.Reason != ""
	r.CancellationRequested = cancelled
	cleanupCtx, cancel := context.WithTimeout(context.Background(), spec.Grace+2*time.Second)
	cleanupErr := terminateGroup(cleanupCtx, r.Process, spec.Grace)
	cancel()
	if cleanupErr != nil {
		r.State, r.Reason = "Uncertain", "termination_unconfirmed"
		r.Revision++
		return r, errors.Join(ErrUncertain, cleanupErr, observe(r))
	}
	if cancelled {
		waitErr = <-wait
	}
	r.TerminationConfirmed = cleanupErr == nil
	r.OutputTruncated = limitOut.truncated || limitErr.truncated || errors.Is(waitErr, exec.ErrWaitDelay)
	if cmd.ProcessState != nil {
		code := cmd.ProcessState.ExitCode()
		r.ExitCode = &code
	}
	if r.Reason == "" {
		r.Reason = "exited"
		if waitErr != nil {
			r.Reason = "exit_failed"
		}
	}
	if limitOut.truncated || limitErr.truncated {
		r.Reason = "output_limit"
	}
	if errors.Is(waitErr, exec.ErrWaitDelay) && r.Reason == "exit_failed" {
		r.Reason = "output_incomplete"
	}
	r.State = "Finished"
	r.Revision++
	if !r.TerminationConfirmed {
		r.State, r.Reason = "Uncertain", "termination_unconfirmed"
	}
	if err := errors.Join(stdout.Sync(), stderr.Sync()); err != nil {
		return r, errors.Join(err, cleanupErr)
	}
	return r, errors.Join(cleanupErr, observe(r))
}

type boundedWriter struct {
	file      *os.File
	left      int64
	truncated bool
	overflow  chan struct{}
	once      *sync.Once
}

func (w *boundedWriter) Write(data []byte) (int, error) {
	n := len(data)
	part := data
	if int64(n) > w.left {
		part = data[:w.left]
		w.truncated = true
		w.once.Do(func() { w.overflow <- struct{}{} })
	}
	if len(part) > 0 {
		if _, err := w.file.Write(part); err != nil {
			return 0, err
		}
		w.left -= int64(len(part))
	}
	return n, nil
}

func readIdentity(pid int) (Identity, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return Identity{}, err
	}
	fields, err := statFields(data)
	if err != nil {
		return Identity{}, err
	}
	group, err := strconv.Atoi(fields[2])
	if err != nil {
		return Identity{}, err
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return Identity{}, err
	}
	return Identity{PID: pid, Group: group, BootID: strings.TrimSpace(string(boot)), StartTicks: fields[19]}, nil
}

func statFields(data []byte) ([]string, error) {
	end := strings.LastIndex(string(data), ")")
	if end < 0 {
		return nil, ErrUncertain
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return nil, ErrUncertain
	}
	return fields, nil
}

func groupActive(group int) (bool, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if _, err := strconv.Atoi(entry.Name()); err != nil {
			continue
		}
		data, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat"))
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
			continue
		}
		if err != nil {
			return false, err
		}
		fields, err := statFields(data)
		if err != nil {
			return false, err
		}
		if fields[2] == strconv.Itoa(group) && fields[0] != "Z" && fields[0] != "X" {
			return true, nil
		}
	}
	return false, nil
}

// Inspect reconciles a saved identity without sending any signal. An absent
// leader with live group members is uncertain after controller ownership loss.
func Inspect(id Identity) (string, error) {
	if id.PID <= 1 || id.Group != id.PID || id.StartTicks == "" || id.BootID == "" {
		return "uncertain", ErrUncertain
	}
	boot, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	if err != nil {
		return "uncertain", err
	}
	if strings.TrimSpace(string(boot)) != id.BootID {
		return "gone", nil
	}
	current, err := readIdentity(id.PID)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		active, groupErr := groupActive(id.Group)
		if groupErr == nil && !active {
			return "gone", nil
		}
		return "uncertain", errors.Join(ErrUncertain, groupErr)
	}
	if err != nil || current != id {
		return "uncertain", errors.Join(ErrUncertain, err)
	}
	active, err := groupActive(id.Group)
	if err != nil {
		return "uncertain", err
	}
	if !active {
		return "gone", nil
	}
	return "live", nil
}

// Stop requires a matching live leader. It refuses stale or incomplete process
// identities; requested termination is never returned as confirmation.
func Stop(ctx context.Context, id Identity, grace time.Duration) error {
	if grace < 0 || grace > 5*time.Second {
		return errors.New("execution: grace must be between 0 and 5 seconds")
	}
	status, err := Inspect(id)
	if err != nil {
		return err
	}
	if status == "gone" {
		return nil
	}
	if status != "live" {
		return ErrUncertain
	}
	return terminateGroup(ctx, id, grace)
}

func terminateGroup(ctx context.Context, id Identity, grace time.Duration) error {
	if id.PID <= 1 || id.Group != id.PID || id.Group == syscall.Getpgrp() {
		return ErrUncertain
	}
	if current, err := readIdentity(id.PID); err == nil && current != id {
		return ErrUncertain
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	active, err := groupActive(id.Group)
	if err != nil || !active {
		return err
	}
	if err := syscall.Kill(-id.Group, syscall.SIGTERM); err != nil && err != syscall.ESRCH {
		return err
	}
	escalate := time.NewTimer(grace)
	defer escalate.Stop()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return errors.Join(ErrUncertain, ctx.Err())
		case <-escalate.C:
			if err := syscall.Kill(-id.Group, syscall.SIGKILL); err != nil && err != syscall.ESRCH {
				return err
			}
		case <-tick.C:
			active, err := groupActive(id.Group)
			if err != nil {
				return err
			}
			if !active {
				return nil
			}
		}
	}
}

// Lock excludes simultaneous controllers for the same durable store. Locks are
// released by the kernel after a crash; process reconciliation is still needed.
func Lock(path string) (func(), error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, errors.Join(ErrBusy, err)
	}
	return func() { _ = syscall.Flock(int(file.Fd()), syscall.LOCK_UN); _ = file.Close() }, nil
}
