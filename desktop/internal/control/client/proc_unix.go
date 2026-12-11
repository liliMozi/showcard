//go:build !windows

package client

import (
	"os"
	"os/exec"
	"syscall"
)

// configureDetachedDaemon puts the auto-spawned Showcard companion daemon into its own
// process group so host session teardown (SIGINT/SIGTERM to an MCP subprocess group)
// can never kill the shared daemon.
func configureDetachedDaemon(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid: true,
	}
}

// tryLockSpawnFile acquires a non-blocking OS advisory exclusive lock on f.
// The kernel automatically releases the lock if the holder crashes or is SIGKILLed.
func tryLockSpawnFile(f *os.File) (func(), bool) {
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, false
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, true
}
