//go:build windows

package main

import (
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"showcard-desktop/tools/win-installer/sfxfmt"
)

func main() {
	selfPath, err := os.Executable()
	if err != nil {
		writeErr("executable path: " + err.Error())
		os.Exit(1)
	}

	f, ft, err := openSelf(selfPath)
	if err != nil {
		writeErr("open installer: " + err.Error())
		os.Exit(1)
	}

	args := os.Args[1:]
	if len(args) > 0 {
		switch args[0] {
		case "--smoke-verify":
			err := sfxfmt.VerifyAll(f, ft)
			_ = f.Close()
			if err != nil {
				writeErr("smoke-verify failed: " + err.Error())
				os.Exit(1)
			}
			_, _ = os.Stdout.WriteString("OK stub=" + strconv.FormatInt(ft.StubSize, 10) +
				" app=" + strconv.FormatInt(ft.AppSize, 10) +
				" sha256=" + hex.EncodeToString(ft.AppSHA256[:]) + "\n")
			os.Exit(0)

		case "--extract-only":
			if len(args) < 2 || args[1] == "" {
				_ = f.Close()
				writeErr("usage: --extract-only <dir>")
				os.Exit(2)
			}
			outDir := filepath.Clean(args[1])
			if err := os.MkdirAll(outDir, 0o755); err != nil {
				_ = f.Close()
				writeErr("mkdir failed: " + err.Error())
				os.Exit(1)
			}
			dstPath := filepath.Join(outDir, "Showcard.exe")
			dst, err := os.Create(dstPath)
			if err != nil {
				_ = f.Close()
				writeErr("create failed: " + err.Error())
				os.Exit(1)
			}
			err = sfxfmt.ExtractApp(f, ft, dst, nil)
			cerr := dst.Close()
			_ = f.Close()
			if err != nil || cerr != nil {
				_ = os.Remove(dstPath)
				if err != nil {
					writeErr("extract failed: " + err.Error())
				} else {
					writeErr("close failed: " + cerr.Error())
				}
				os.Exit(1)
			}
			_, _ = os.Stdout.WriteString("OK extracted=" + dstPath + " sha256=" + hex.EncodeToString(ft.AppSHA256[:]) + "\n")
			os.Exit(0)
		}
	}

	// GUI mode: extract ONLY the setup stub prefix to a per-run temp folder and run it.
	tmpDir := filepath.Join(
		os.TempDir(),
		"showcard-setup-"+strconv.Itoa(os.Getpid())+"-"+strconv.FormatInt(time.Now().UnixNano(), 36),
	)
	if err := os.MkdirAll(tmpDir, 0o755); err != nil {
		_ = f.Close()
		writeErr("mkdir temp failed: " + err.Error())
		os.Exit(1)
	}
	defer removeAllRetry(tmpDir)

	setupExe := filepath.Join(tmpDir, "setup.exe")
	out, err := os.Create(setupExe)
	if err != nil {
		_ = f.Close()
		writeErr("create setup.exe failed: " + err.Error())
		os.Exit(1)
	}
	err = sfxfmt.ExtractStub(f, ft, out)
	cerr := out.Close()
	_ = f.Close()
	if err != nil || cerr != nil {
		if err != nil {
			writeErr("extract setup.exe failed: " + err.Error())
		} else {
			writeErr("close setup.exe failed: " + cerr.Error())
		}
		os.Exit(1)
	}

	// Do not attach stdio pipes so detached Showcard.exe never holds handles open.
	cmd := exec.Command(setupExe, "--source", selfPath)
	cmd.Dir = tmpDir
	if err := cmd.Run(); err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			os.Exit(exitErr.ExitCode())
		}
		os.Exit(1)
	}
}

func openSelf(path string) (*os.File, sfxfmt.Footer, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, sfxfmt.Footer{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, sfxfmt.Footer{}, err
	}
	ft, err := sfxfmt.ReadFooter(f, fi.Size())
	if err != nil {
		_ = f.Close()
		return nil, sfxfmt.Footer{}, err
	}
	return f, ft, nil
}

func removeAllRetry(dir string) {
	for i := 0; i < 10; i++ {
		if os.RemoveAll(dir) == nil {
			return
		}
		time.Sleep(150 * time.Millisecond)
	}
}

func writeErr(s string) {
	_, _ = os.Stderr.WriteString(s + "\n")
}
