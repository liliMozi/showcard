package main

import (
	"fmt"
	"os"
	"path/filepath"

	"showcard-desktop/internal/control/client"
	"showcard-desktop/internal/control/ctl"
	"showcard-desktop/internal/control/mcp"
)

const appVersion = "0.1.1-beta"

// runControlCommand dispatches pure-stdlib CLI and MCP subcommands BEFORE any mygo call
// so `showcard-desktop mcp` and `showcard-desktop ctl` never initialize GUI or Dock icons.
func runControlCommand(args []string) (handled bool, code int) {
	if len(args) == 0 {
		return false, 0
	}
	dataDir := client.DefaultDataDir()
	exePath := resolveExecutablePath()

	switch args[0] {
	case "mcp":
		srv := mcp.New(os.Stdin, os.Stdout, client.New(dataDir, exePath))
		if err := srv.Serve(); err != nil {
			fmt.Fprintf(os.Stderr, "showcard mcp error: %v\n", err)
			return true, 1
		}
		return true, 0

	case "ctl":
		return true, ctl.Run(args[1:], os.Stdout, os.Stderr, dataDir, exePath, appVersion)

	case "-h", "--help", "help":
		return true, ctl.Run([]string{"--help"}, os.Stdout, os.Stderr, dataDir, exePath, appVersion)

	case "-v", "--version", "version":
		fmt.Fprintf(os.Stdout, "Showcard Desktop %s\n", appVersion)
		return true, 0
	}
	return false, 0
}

func resolveExecutablePath() string {
	exe, err := os.Executable()
	if err != nil {
		return "showcard-desktop"
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		return resolved
	}
	return exe
}
