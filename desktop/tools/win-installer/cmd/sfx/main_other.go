//go:build !windows

package main

import "os"

func main() {
	_, _ = os.Stderr.WriteString("win-installer sfx only runs on Windows\n")
	os.Exit(1)
}
