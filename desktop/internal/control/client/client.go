package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"showcard-desktop/internal/core/server"
)

// Client talks to the local Showcard companion daemon over loopback HTTP and auto-spawns it if absent.
type Client struct {
	DataDir   string
	ExePath   string
	httpCli   *http.Client
	healthCli *http.Client

	mu         sync.RWMutex
	cachedBase string
	cachedInfo server.DaemonInfo
}

// New creates a daemon client for dataDir with persistent keep-alive loopback transport.
func New(dataDir, exePath string) *Client {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   1500 * time.Millisecond,
			KeepAlive: 60 * time.Second,
		}).DialContext,
		MaxIdleConns:        128,
		MaxIdleConnsPerHost: 128,
		IdleConnTimeout:     90 * time.Second,
		DisableCompression:  true,
	}
	return &Client{
		DataDir:   dataDir,
		ExePath:   exePath,
		httpCli:   &http.Client{Transport: tr},
		healthCli: &http.Client{Transport: tr, Timeout: 400 * time.Millisecond},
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

func (c *Client) readDaemonInfo() (string, server.DaemonInfo, bool) {
	b, err := os.ReadFile(c.infoPath())
	if err != nil {
		return "", server.DaemonInfo{}, false
	}
	var info server.DaemonInfo
	if err := json.Unmarshal(b, &info); err != nil || info.Port <= 0 {
		return "", server.DaemonInfo{}, false
	}
	return fmt.Sprintf("http://127.0.0.1:%d", info.Port), info, true
}

func (c *Client) getCachedEndpoint() (string, server.DaemonInfo, bool) {
	c.mu.RLock()
	base, info := c.cachedBase, c.cachedInfo
	c.mu.RUnlock()
	if base != "" {
		return base, info, true
	}
	// Optimistically read daemon.json once without an extra /api/health HTTP preflight.
	if b, inf, ok := c.readDaemonInfo(); ok {
		c.setCachedEndpoint(b, inf)
		return b, inf, true
	}
	return "", server.DaemonInfo{}, false
}

func (c *Client) setCachedEndpoint(base string, info server.DaemonInfo) {
	c.mu.Lock()
	c.cachedBase = base
	c.cachedInfo = info
	c.mu.Unlock()
}

func (c *Client) invalidateCache() {
	c.mu.Lock()
	c.cachedBase = ""
	c.cachedInfo = server.DaemonInfo{}
	c.mu.Unlock()
}

// CheckAlive returns base URL and DaemonInfo if a live daemon is reachable.
func (c *Client) CheckAlive() (string, server.DaemonInfo, bool) {
	return c.CheckAliveContext(context.Background())
}

// CheckAliveContext checks daemon liveness using the shared keep-alive transport.
func (c *Client) CheckAliveContext(ctx context.Context) (string, server.DaemonInfo, bool) {
	base, info, ok := c.readDaemonInfo()
	if !ok {
		return "", server.DaemonInfo{}, false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/health", nil)
	if err != nil {
		return "", server.DaemonInfo{}, false
	}
	resp, err := c.healthCli.Do(req)
	if err != nil {
		return "", server.DaemonInfo{}, false
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", server.DaemonInfo{}, false
	}
	c.setCachedEndpoint(base, info)
	return base, info, true
}

// EnsureRunning connects to the running companion daemon, auto-spawning `<exe> ctl serve` if needed.
func (c *Client) EnsureRunning() (string, server.DaemonInfo, error) {
	return c.EnsureRunningContext(context.Background())
}

// EnsureRunningContext connects to the running companion daemon, auto-spawning a process-group-isolated
// `<exe> ctl serve` under a kernel advisory lock if absent.
func (c *Client) EnsureRunningContext(ctx context.Context) (string, server.DaemonInfo, error) {
	if base, info, ok := c.CheckAliveContext(ctx); ok {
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

	// Kernel advisory lock prevents N concurrent Coding Agents from spawning N daemons
	// and is released automatically by the OS if the spawner dies.
	lockPath := filepath.Join(c.DataDir, "daemon.spawn.lock")
	lockFile, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err == nil {
		if unlock, ok := tryLockSpawnFile(lockFile); ok {
			defer unlock()
			// Re-check once after acquiring lock in case a peer just finished booting.
			if base, info, alive := c.CheckAliveContext(ctx); alive {
				return base, info, nil
			}
			cmd := exec.Command(exe, "ctl", "serve")
			cmd.Env = append(os.Environ(), "SHOWCARD_DATA_DIR="+c.DataDir)
			cmd.Stdin = nil
			cmd.Stdout = nil
			cmd.Stderr = nil
			configureDetachedDaemon(cmd)
			if err := cmd.Start(); err != nil {
				return "", server.DaemonInfo{}, fmt.Errorf("spawn daemon: %w", err)
			}
			_ = cmd.Process.Release()
			return c.waitUntilAlive(ctx, 5*time.Second)
		}
		_ = lockFile.Close()
	}

	return c.waitUntilAlive(ctx, 5*time.Second)
}

func (c *Client) waitUntilAlive(ctx context.Context, maxWait time.Duration) (string, server.DaemonInfo, error) {
	deadline := time.Now().Add(maxWait)
	backoff := 5 * time.Millisecond
	for time.Now().Before(deadline) {
		if ctx.Err() != nil {
			return "", server.DaemonInfo{}, ctx.Err()
		}
		if base, info, ok := c.CheckAliveContext(ctx); ok {
			return base, info, nil
		}
		t := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			t.Stop()
			return "", server.DaemonInfo{}, ctx.Err()
		case <-t.C:
		}
		if backoff < 40*time.Millisecond {
			backoff *= 2
			if backoff > 40*time.Millisecond {
				backoff = 40 * time.Millisecond
			}
		}
	}
	return "", server.DaemonInfo{}, errors.New("timed out waiting for showcard daemon")
}

// DoJSON sends a JSON HTTP request to the live daemon with a default 8s timeout.
func (c *Client) DoJSON(method, path string, reqBody any) (int, map[string]any, error) {
	return c.DoJSONContext(context.Background(), method, path, reqBody, 8*time.Second)
}

// DoJSONTimeout sends a JSON HTTP request to the live daemon with an explicit timeout.
func (c *Client) DoJSONTimeout(method, path string, reqBody any, timeout time.Duration) (int, map[string]any, error) {
	return c.DoJSONContext(context.Background(), method, path, reqBody, timeout)
}

// DoJSONContext sends a JSON HTTP request directly over the cached keep-alive endpoint (zero preflight).
// If the daemon restarts or hands off (e.g. headless ctl serve replaced by GUI app), it invalidates
// the cache, ensures the daemon is running, and retries once cleanly.
func (c *Client) DoJSONContext(ctx context.Context, method, path string, reqBody any, timeout time.Duration) (int, map[string]any, error) {
	if ctx == nil {
		ctx = context.Background()
	}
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
		if ctx.Err() != nil {
			return 0, nil, ctx.Err()
		}
		var (
			base string
			info server.DaemonInfo
			ok   bool
			err  error
		)
		if attempt == 0 {
			base, info, ok = c.getCachedEndpoint()
		}
		if !ok {
			base, info, err = c.EnsureRunningContext(ctx)
			if err != nil {
				return 0, nil, err
			}
		}

		var bodyReader io.Reader
		if payloadBytes != nil {
			bodyReader = bytes.NewReader(payloadBytes)
		}
		reqCtx, cancel := context.WithTimeout(ctx, timeout)
		req, err := http.NewRequestWithContext(reqCtx, method, base+path, bodyReader)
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
			if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
				return 0, nil, err
			}
			c.invalidateCache()
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		cancel()
		if readErr != nil {
			if attempt == 0 && ctx.Err() == nil {
				c.invalidateCache()
				lastErr = readErr
				continue
			}
			return resp.StatusCode, nil, readErr
		}
		// Daemon restarted or handed off with a new auth token: refresh endpoint and retry once.
		if resp.StatusCode == http.StatusUnauthorized && attempt == 0 && ctx.Err() == nil {
			c.invalidateCache()
			continue
		}
		out := map[string]any{}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &out)
		}
		return resp.StatusCode, out, nil
	}
	return 0, nil, lastErr
}
