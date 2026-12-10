package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"showcard-desktop/internal/core/server"
)

// Client talks to the local Showcard companion daemon over loopback HTTP and auto-spawns it if absent.
type Client struct {
	DataDir string
	ExePath string
	httpCli *http.Client
}

// New creates a daemon client for dataDir.
func New(dataDir, exePath string) *Client {
	return &Client{
		DataDir: dataDir,
		ExePath: exePath,
		httpCli: &http.Client{
			Transport: &http.Transport{
				MaxIdleConns:        64,
				MaxIdleConnsPerHost: 32,
				IdleConnTimeout:     60 * time.Second,
			},
		},
	}
}

// DefaultDataDir resolves SHOWCARD_DATA_DIR or ~/.showcard-desktop.
func DefaultDataDir() string {
	if v := os.Getenv("SHOWCARD_DATA_DIR"); v != "" {
		return v
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".showcard-desktop"
	}
	return filepath.Join(home, ".showcard-desktop")
}

func (c *Client) infoPath() string {
	return filepath.Join(c.DataDir, "daemon.json")
}

// CheckAlive returns base URL and DaemonInfo if a live daemon is reachable.
func (c *Client) CheckAlive() (string, server.DaemonInfo, bool) {
	b, err := os.ReadFile(c.infoPath())
	if err != nil {
		return "", server.DaemonInfo{}, false
	}
	var info server.DaemonInfo
	if err := json.Unmarshal(b, &info); err != nil || info.Port <= 0 {
		return "", server.DaemonInfo{}, false
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", info.Port)
	cli := &http.Client{Timeout: 600 * time.Millisecond}
	resp, err := cli.Get(base + "/api/health")
	if err != nil {
		return "", server.DaemonInfo{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", server.DaemonInfo{}, false
	}
	return base, info, true
}

// EnsureRunning connects to the running companion daemon, auto-spawning `<exe> ctl serve` if needed.
func (c *Client) EnsureRunning() (string, server.DaemonInfo, error) {
	if base, info, ok := c.CheckAlive(); ok {
		return base, info, nil
	}
	if os.Getenv("SHOWCARD_NO_AUTOSPAWN") == "1" {
		return "", server.DaemonInfo{}, errors.New("showcard daemon is not running (auto-spawn disabled)")
	}
	exe := c.ExePath
	if exe == "" {
		var err error
		exe, err = os.Executable()
		if err != nil {
			return "", server.DaemonInfo{}, fmt.Errorf("resolve executable: %w", err)
		}
	}
	if err := os.MkdirAll(c.DataDir, 0o755); err != nil {
		return "", server.DaemonInfo{}, err
	}

	// Single-instance cold-start lock prevents N concurrent Coding Agents from spawning N daemons.
	lockPath := filepath.Join(c.DataDir, "daemon.spawn.lock")
	acquired := false
	for tries := 0; tries < 2; tries++ {
		f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(f, "%d\n", os.Getpid())
			_ = f.Close()
			acquired = true
			break
		}
		if fi, statErr := os.Stat(lockPath); statErr == nil && time.Since(fi.ModTime()) > 6*time.Second {
			_ = os.Remove(lockPath)
			continue
		}
		break
	}
	if acquired {
		defer os.Remove(lockPath)
		// Re-check once after acquiring lock in case a peer just finished booting.
		if base, info, ok := c.CheckAlive(); ok {
			return base, info, nil
		}
		cmd := exec.Command(exe, "ctl", "serve")
		cmd.Env = append(os.Environ(), "SHOWCARD_DATA_DIR="+c.DataDir)
		cmd.Stdin = nil
		cmd.Stdout = nil
		cmd.Stderr = nil
		if err := cmd.Start(); err != nil {
			return "", server.DaemonInfo{}, fmt.Errorf("spawn daemon: %w", err)
		}
		_ = cmd.Process.Release()
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if base, info, ok := c.CheckAlive(); ok {
			return base, info, nil
		}
		time.Sleep(60 * time.Millisecond)
	}
	return "", server.DaemonInfo{}, errors.New("timed out waiting for showcard daemon")
}

// DoJSON sends a JSON HTTP request to the live daemon with a default 8s timeout.
func (c *Client) DoJSON(method, path string, reqBody any) (int, map[string]any, error) {
	return c.DoJSONTimeout(method, path, reqBody, 8*time.Second)
}

// DoJSONTimeout sends a JSON HTTP request to the live daemon with an explicit timeout.
// If the daemon hands off (e.g. headless ctl serve replaced by GUI app), it reconnects and retries once.
func (c *Client) DoJSONTimeout(method, path string, reqBody any, timeout time.Duration) (int, map[string]any, error) {
	if timeout <= 0 {
		timeout = 8 * time.Second
	}
	var payloadBytes []byte
	if reqBody != nil {
		var err error
		payloadBytes, err = json.Marshal(reqBody)
		if err != nil {
			return 0, nil, err
		}
	}

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		base, info, err := c.EnsureRunning()
		if err != nil {
			return 0, nil, err
		}
		var bodyReader io.Reader
		if payloadBytes != nil {
			bodyReader = bytes.NewReader(payloadBytes)
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		req, err := http.NewRequestWithContext(ctx, method, base+path, bodyReader)
		if err != nil {
			cancel()
			return 0, nil, err
		}
		if info.Token != "" {
			req.Header.Set("X-Showcard-Token", info.Token)
		}
		if payloadBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := c.httpCli.Do(req)
		if err != nil {
			cancel()
			lastErr = err
			if errors.Is(err, context.DeadlineExceeded) {
				return 0, nil, err
			}
			time.Sleep(120 * time.Millisecond)
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			return resp.StatusCode, nil, readErr
		}
		out := map[string]any{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &out)
		}
		return resp.StatusCode, out, nil
	}
	return 0, nil, lastErr
}
