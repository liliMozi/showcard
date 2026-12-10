package main

import (
	"log"
	"os"
	"runtime/debug"

	"github.com/egoist/mygo"

	"showcard-desktop/internal/app"
	"showcard-desktop/internal/control/client"
)

func main() {
	// Dispatch pure-stdlib MCP and CLI subcommands before touching mygo GUI.
	if handled, code := runControlCommand(os.Args[1:]); handled {
		os.Exit(code)
	}

	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	if os.Getenv("GOGC") == "" {
		debug.SetGCPercent(50)
	}

	dataDir := client.DefaultDataDir()
	exePath := resolveExecutablePath()

	mygo.App.WhenReady(func() {
		if _, err := app.Start(dataDir, exePath); err != nil {
			log.Fatalf("showcard-desktop: start: %v", err)
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
