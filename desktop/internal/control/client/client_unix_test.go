//go:build !windows

package client

import (
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"showcard-desktop/internal/core/server"
)

func buildTestDesktopBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "showcard-test-bin")
	cmd := exec.Command("go", "build", "-o", bin, "../../..")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build showcard-desktop test binary: %v\n%s", err, string(out))
	}
	return bin
}

func TestColdSpawnStampedeAndStaleLockImmunity(t *testing.T) {
	bin := buildTestDesktopBinary(t)
	dataDir := t.TempDir()

	// Pre-create a stale unlocked daemon.spawn.lock (previously guaranteed a 5s timeout!).
	lockPath := filepath.Join(dataDir, "daemon.spawn.lock")
	if err := os.WriteFile(lockPath, []byte("999999\n"), 0o600); err != nil {
		t.Fatalf("write stale lock: %v", err)
	}

	const workers = 64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	pids := make(chan int, workers)

	start := time.Now()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			cli := New(dataDir, bin)
			status, data, err := cli.DoJSON(http.MethodGet, "/api/health", nil)
			if err != nil {
				errs <- err
				return
			}
			if status != http.StatusOK {
				errs <- os.ErrInvalid
				return
			}
			if pidF, ok := data["pid"].(float64); ok {
				pids <- int(pidF)
			}
		}()
	}
	wg.Wait()
	close(errs)
	close(pids)
	elapsed := time.Since(start)

	for err := range errs {
		t.Fatalf("stampede worker failed: %v", err)
	}
	seenPIDs := map[int]bool{}
	var daemonPID int
	for pid := range pids {
		seenPIDs[pid] = true
		daemonPID = pid
	}
	if len(seenPIDs) != 1 || daemonPID <= 0 {
		t.Fatalf("expected exactly 1 daemon PID across %d concurrent cold-spawns, got %v", workers, seenPIDs)
	}
	defer func() {
		cli := New(dataDir, bin)
		_, _, _ = cli.DoJSON(http.MethodPost, "/api/shutdown", nil)
	}()

	// Verify daemon runs in its own isolated OS process group (Setpgid: true).
	myPGID, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		t.Fatalf("Getpgid(self): %v", err)
	}
	daemonPGID, err := syscall.Getpgid(daemonPID)
	if err != nil {
		t.Fatalf("Getpgid(daemon=%d): %v", daemonPID, err)
	}
	if daemonPGID == myPGID {
		t.Fatalf("daemon PID %d shares parent process group %d (Setpgid missing!)", daemonPID, myPGID)
	}
	if daemonPGID != daemonPID {
		t.Fatalf("expected daemon PGID == PID (%d), got %d", daemonPID, daemonPGID)
	}

	// Verify daemon survives SIGHUP & repeated liveness checks.
	_ = syscall.Kill(daemonPID, syscall.SIGHUP)
	time.Sleep(30 * time.Millisecond)
	cli := New(dataDir, bin)
	if _, info, ok := cli.CheckAlive(); !ok || info.PID != daemonPID {
		t.Fatalf("daemon died after SIGHUP (ok=%v info=%+v)", ok, info)
	}

	// Verify daemon.json is clean valid JSON.
	raw, err := os.ReadFile(filepath.Join(dataDir, "daemon.json"))
	if err != nil {
		t.Fatalf("read daemon.json: %v", err)
	}
	var di server.DaemonInfo
	if err := json.Unmarshal(raw, &di); err != nil || di.PID != daemonPID {
		t.Fatalf("unexpected daemon.json: %s (err=%v)", string(raw), err)
	}
	t.Logf("64-worker cold-spawn stampede over stale lock succeeded in %v (single daemon PID=%d, isolated PGID=%d != %d)", elapsed, daemonPID, daemonPGID, myPGID)
}
