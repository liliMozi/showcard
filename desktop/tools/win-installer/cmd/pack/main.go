package main

import (
	"flag"
	"fmt"
	"os"

	"showcard-desktop/tools/win-installer/trailer"
)

func main() {
	sfx := flag.String("sfx", "", "path to compiled minimal Windows SFX bootstrapper EXE")
	stub := flag.String("stub", "", "path to compiled Windows setup GUI EXE")
	payload := flag.String("payload", "", "path to compiled Showcard.exe payload")
	out := flag.String("out", "", "output path for packed Showcard-Setup EXE")
	version := flag.String("version", "", "app version string (e.g. 0.1.0-beta)")
	appName := flag.String("app-name", "Showcard", "application display name")
	identifier := flag.String("identifier", "org.showcard.desktop", "application identifier")
	installDirName := flag.String("install-dir-name", "Showcard", "default install folder name under %LOCALAPPDATA%\\Programs")
	exeName := flag.String("exe-name", "Showcard.exe", "installed executable filename")
	flag.Parse()

	if *sfx == "" || *stub == "" || *payload == "" || *out == "" || *version == "" {
		fmt.Fprintln(os.Stderr, "usage: pack -sfx <sfx.exe> -stub <stub.exe> -payload <Showcard.exe> -version <ver> -out <setup.exe>")
		os.Exit(2)
	}

	stats, err := trailer.WriteSolidOverlay(*out, *sfx, *stub, *payload, trailer.Manifest{
		Version:        *version,
		AppName:        *appName,
		Identifier:     *identifier,
		InstallDirName: *installDirName,
		ExeName:        *exeName,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "pack failed: %v\n", err)
		os.Exit(1)
	}

	rawSum := stats.StubSize + stats.AppSize
	fmt.Printf("Packed %s\n", *out)
	fmt.Printf("  sfx:        %10d B (%.2f MB / %.2f MiB)\n", stats.SFXSize, float64(stats.SFXSize)/1e6, float64(stats.SFXSize)/(1024*1024))
	fmt.Printf("  stub (raw): %10d B (%.2f MB / %.2f MiB)\n", stats.StubSize, float64(stats.StubSize)/1e6, float64(stats.StubSize)/(1024*1024))
	fmt.Printf("  app  (raw): %10d B (%.2f MB / %.2f MiB)\n", stats.AppSize, float64(stats.AppSize)/1e6, float64(stats.AppSize)/(1024*1024))
	fmt.Printf("  solid zstd: %10d B (%.2f MB / %.2f MiB, %.1f%% of stub+app)\n", stats.CompressedSize, float64(stats.CompressedSize)/1e6, float64(stats.CompressedSize)/(1024*1024), 100*float64(stats.CompressedSize)/float64(rawSum))
	fmt.Printf("  total:      %10d B (%.2f MB / %.2f MiB)\n", stats.TotalSize, float64(stats.TotalSize)/1e6, float64(stats.TotalSize)/(1024*1024))
	fmt.Printf("  stub sha256: %s\n", stats.StubSHA256)
	fmt.Printf("  app  sha256: %s\n", stats.AppSHA256)
}
