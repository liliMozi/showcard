package ctl

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"showcard-desktop/internal/control/client"
	"showcard-desktop/internal/core/board"
	"showcard-desktop/internal/core/card"
	"showcard-desktop/internal/core/hosts"
	"showcard-desktop/internal/core/recipe"
	"showcard-desktop/internal/core/server"
	"showcard-desktop/internal/core/settings"
	"showcard-desktop/internal/webui"
)

// Run dispatches `showcard-desktop ctl ...` subcommands without initializing mygo GUI.
func Run(args []string, stdout, stderr io.Writer, dataDir, exePath, version string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		printHelp(stdout, version)
		return 0
	}
	cli := client.New(dataDir, exePath)

	switch args[0] {
	case "serve":
		return runServe(dataDir, exePath, stderr)

	case "status":
		_, data, err := cli.DoJSON(http.MethodGet, "/api/health", nil)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		printJSON(stdout, data)
		return 0

	case "shutdown":
		_, data, err := cli.DoJSON(http.MethodPost, "/api/shutdown", nil)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		printJSON(stdout, data)
		return 0

	case "cards":
		if len(args) < 2 || args[1] == "list" {
			_, data, err := cli.DoJSON(http.MethodGet, "/api/cards", nil)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		}
		if len(args) < 3 {
			fmt.Fprintln(stderr, "usage: ctl cards <detach|pin|delete|export> <cardId> [outPath]")
			return 2
		}
		sub, id := args[1], args[2]
		switch sub {
		case "detach":
			_, data, err := cli.DoJSON(http.MethodPost, "/api/cards/"+url.PathEscape(id)+"/detach", map[string]any{})
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		case "pin":
			_, data, err := cli.DoJSON(http.MethodPost, "/api/cards/"+url.PathEscape(id)+"/pin", map[string]any{})
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		case "delete":
			_, data, err := cli.DoJSON(http.MethodDelete, "/api/cards/"+url.PathEscape(id), nil)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		case "export":
			base, _, err := cli.EnsureRunning()
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			resp, err := http.Get(base + "/api/cards/" + url.PathEscape(id) + "/export")
			if err != nil || resp.StatusCode != http.StatusOK {
				fmt.Fprintf(stderr, "export failed: %v\n", err)
				return 1
			}
			defer resp.Body.Close()
			outPath := id + ".card.zip"
			if len(args) >= 4 {
				outPath = args[3]
			}
			b, _ := io.ReadAll(resp.Body)
			if err := os.WriteFile(outPath, b, 0o644); err != nil {
				fmt.Fprintf(stderr, "write failed: %v\n", err)
				return 1
			}
			fmt.Fprintf(stdout, "exported %s (%d bytes)\n", outPath, len(b))
			return 0
		}

	case "recipes":
		if len(args) < 2 || args[1] == "list" {
			_, data, err := cli.DoJSON(http.MethodGet, "/api/recipes", nil)
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		}
		if len(args) < 3 {
			fmt.Fprintln(stderr, "usage: ctl recipes <install|uninstall> <recipeId>")
			return 2
		}
		sub, id := args[1], args[2]
		if sub == "install" || sub == "uninstall" {
			_, data, err := cli.DoJSON(http.MethodPost, "/api/recipes/"+url.PathEscape(id)+"/"+sub, map[string]any{})
			if err != nil {
				fmt.Fprintf(stderr, "error: %v\n", err)
				return 1
			}
			printJSON(stdout, data)
			return 0
		}

	case "hosts":
		home, _ := os.UserHomeDir()
		env := hosts.Env{HomeDir: home, DataDir: dataDir, ExePath: exePath}
		list := hosts.DetectAll(env)
		if len(args) >= 2 && args[1] == "print" {
			for _, h := range list {
				fmt.Fprintf(stdout, "=== %s (%s) ===\n%s\n\n", h.Name, h.InlineLabel, h.Snippet)
			}
			return 0
		}
		printJSON(stdout, map[string]any{"ok": true, "hosts": list})
		return 0
	}

	fmt.Fprintf(stderr, "unknown ctl command: %s\n", args[0])
	return 2
}

func runServe(dataDir, exePath string, stderr io.Writer) int {
	cards, err := card.Open(filepath.Join(dataDir, "cards.json"))
	if err != nil {
		fmt.Fprintf(stderr, "open cards: %v\n", err)
		return 1
	}
	recipes, err := recipe.Open(filepath.Join(dataDir, "recipes.json"))
	if err != nil {
		fmt.Fprintf(stderr, "open recipes: %v\n", err)
		return 1
	}
	sets, err := settings.Open(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		fmt.Fprintf(stderr, "open settings: %v\n", err)
		return 1
	}
	boardStore, err := board.Open(filepath.Join(dataDir, "board.json"))
	if err != nil {
		fmt.Fprintf(stderr, "open board: %v\n", err)
		return 1
	}
	home, _ := os.UserHomeDir()
	done := make(chan struct{})
	srv, err := server.Start(server.Options{
		DataDir:       dataDir,
		PreferredPort: server.DefaultLoopbackPort,
		Mode:          "headless",
		Cards:      cards,
		Recipes:    recipes,
		Settings:   sets,
		Board:      boardStore,
		UIFS:       webui.FS,
		HostsEnv:   hosts.Env{HomeDir: home, DataDir: dataDir, ExePath: exePath},
		OnShutdown: func() { close(done) },
	})
	if err != nil {
		fmt.Fprintf(stderr, "start server: %v\n", err)
		return 1
	}
	defer srv.Close()

	sig := make(chan os.Signal, 1)
	signal.Ignore(syscall.SIGHUP, syscall.SIGPIPE)
	signal.Notify(sig, syscall.SIGINT, syscall.SIGTERM)
	select {
	case <-sig:
	case <-done:
	}
	return 0
}

func printJSON(w io.Writer, v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	_, _ = w.Write(append(b, '\n'))
}

func printHelp(w io.Writer, version string) {
	fmt.Fprintf(w, `Showcard Desktop %s

Usage:
  showcard-desktop              Launch the native menu-bar companion app
  showcard-desktop mcp          Run stdio MCP Apps server (auto-connects/spawns daemon)
  showcard-desktop ctl <cmd>    Control CLI:
    ctl serve                   Run headless companion daemon (no GUI)
    ctl status                  Show daemon status
    ctl shutdown                Stop running daemon
    ctl cards list|detach|pin|export|delete ...
    ctl recipes list|install|uninstall ...
    ctl hosts status|print
`, version)
}
