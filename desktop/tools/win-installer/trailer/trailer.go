package trailer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/klauspost/compress/zstd"

	"showcard-desktop/tools/win-installer/sfxfmt"
)

// Manifest describes the app metadata bundled inside the installer overlay.
type Manifest struct {
	Version        string `json:"version"`
	AppName        string `json:"appName"`
	Identifier     string `json:"identifier"`
	InstallDirName string `json:"installDirName"`
	ExeName        string `json:"exeName"`
}

// Trailer holds the parsed binary footer and JSON manifest.
type Trailer struct {
	Footer   sfxfmt.Footer
	Manifest Manifest
}

// Stats reports the exact byte breakdown of a packed solid-zstd SFX installer.
type Stats struct {
	SFXSize        int64
	StubSize       int64
	AppSize        int64
	CompressedSize int64
	ManifestSize   int64
	TotalSize      int64
	StubSHA256     string
	AppSHA256      string
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// WriteSolidOverlay builds outPath as:
// [sfxPath][zstd(stubPath || appPath)][manifest JSON][128B SCSFX1 footer].
func WriteSolidOverlay(outPath, sfxPath, stubPath, appPath string, m Manifest) (Stats, error) {
	var stats Stats

	sfxFile, err := os.Open(sfxPath)
	if err != nil {
		return stats, fmt.Errorf("open sfx: %w", err)
	}
	defer sfxFile.Close()

	stubFile, err := os.Open(stubPath)
	if err != nil {
		return stats, fmt.Errorf("open stub: %w", err)
	}
	defer stubFile.Close()

	appFile, err := os.Open(appPath)
	if err != nil {
		return stats, fmt.Errorf("open app: %w", err)
	}
	defer appFile.Close()

	tmpPath := outPath + ".tmp"
	outFile, err := os.Create(tmpPath)
	if err != nil {
		return stats, fmt.Errorf("create output: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup {
			_ = outFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	sfxSize, err := io.Copy(outFile, sfxFile)
	if err != nil {
		return stats, fmt.Errorf("copy sfx: %w", err)
	}
	if sfxSize <= 0 {
		return stats, fmt.Errorf("sfx file is empty")
	}

	cw := &countingWriter{w: outFile}
	stubHash := sha256.New()
	appHash := sha256.New()

	stubSize, appSize, err := compressSolidZstd(cw, stubFile, appFile, stubHash, appHash)
	if err != nil {
		return stats, err
	}
	if stubSize <= 0 || appSize <= 0 || cw.n <= 0 {
		return stats, fmt.Errorf("empty payload stream")
	}

	manifestBytes, err := json.Marshal(m)
	if err != nil {
		return stats, fmt.Errorf("marshal manifest: %w", err)
	}
	if len(manifestBytes) == 0 || len(manifestBytes) > sfxfmt.MaxManifestSize {
		return stats, fmt.Errorf("manifest size out of range: %d", len(manifestBytes))
	}
	if _, err := outFile.Write(manifestBytes); err != nil {
		return stats, fmt.Errorf("write manifest: %w", err)
	}

	var ft sfxfmt.Footer
	ft.StreamOffset = sfxSize
	ft.StreamSize = cw.n
	ft.StubSize = stubSize
	ft.AppSize = appSize
	copy(ft.StubSHA256[:], stubHash.Sum(nil))
	copy(ft.AppSHA256[:], appHash.Sum(nil))
	ft.ManifestSize = int64(len(manifestBytes))

	footerBytes := sfxfmt.EncodeFooter(ft)
	if _, err := outFile.Write(footerBytes[:]); err != nil {
		return stats, fmt.Errorf("write footer: %w", err)
	}
	if err := outFile.Close(); err != nil {
		return stats, fmt.Errorf("close output: %w", err)
	}
	if err := os.Rename(tmpPath, outPath); err != nil {
		return stats, fmt.Errorf("rename output: %w", err)
	}
	cleanup = false

	stats = Stats{
		SFXSize:        sfxSize,
		StubSize:       stubSize,
		AppSize:        appSize,
		CompressedSize: cw.n,
		ManifestSize:   int64(len(manifestBytes)),
		TotalSize:      sfxSize + cw.n + int64(len(manifestBytes)) + sfxfmt.FooterSize,
		StubSHA256:     hex.EncodeToString(ft.StubSHA256[:]),
		AppSHA256:      hex.EncodeToString(ft.AppSHA256[:]),
	}
	return stats, nil
}

// compressSolidZstd compresses stub||app into dst as a solid zstd stream.
// Prefers external `zstd --ultra -22 --long=26` (64 MiB window covering full stub+app),
// falling back to pure-Go klauspost/compress/zstd when `zstd` CLI is absent.
func compressSolidZstd(dst io.Writer, stub, app io.Reader, stubHash, appHash io.Writer) (int64, int64, error) {
	if zstdBin, err := exec.LookPath("zstd"); err == nil {
		return compressWithExternalZstd(zstdBin, dst, stub, app, stubHash, appHash)
	}
	return compressWithPureGoZstd(dst, stub, app, stubHash, appHash)
}

func compressWithExternalZstd(zstdBin string, dst io.Writer, stub, app io.Reader, stubHash, appHash io.Writer) (int64, int64, error) {
	cmd := exec.Command(zstdBin, "--ultra", "-22", "--long=26", "--stdout", "-")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return 0, 0, fmt.Errorf("zstd stdin pipe: %w", err)
	}
	var stderr bytes.Buffer
	cmd.Stdout = dst
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return 0, 0, fmt.Errorf("start zstd: %w", err)
	}

	var stubSize, appSize int64
	var writeErr error
	stubSize, writeErr = io.Copy(io.MultiWriter(stdin, stubHash), stub)
	if writeErr == nil {
		appSize, writeErr = io.Copy(io.MultiWriter(stdin, appHash), app)
	}
	closeErr := stdin.Close()
	waitErr := cmd.Wait()
	if writeErr != nil {
		return 0, 0, fmt.Errorf("feed zstd: %w (%s)", writeErr, stderr.String())
	}
	if closeErr != nil {
		return 0, 0, fmt.Errorf("close zstd stdin: %w", closeErr)
	}
	if waitErr != nil {
		return 0, 0, fmt.Errorf("zstd failed: %w (%s)", waitErr, stderr.String())
	}
	return stubSize, appSize, nil
}

func compressWithPureGoZstd(dst io.Writer, stub, app io.Reader, stubHash, appHash io.Writer) (int64, int64, error) {
	zw, err := zstd.NewWriter(dst,
		zstd.WithEncoderLevel(zstd.SpeedBestCompression),
		zstd.WithWindowSize(32<<20),
	)
	if err != nil {
		return 0, 0, fmt.Errorf("init zstd writer: %w", err)
	}
	stubSize, err := io.Copy(io.MultiWriter(zw, stubHash), stub)
	if err != nil {
		_ = zw.Close()
		return 0, 0, fmt.Errorf("compress stub: %w", err)
	}
	appSize, err := io.Copy(io.MultiWriter(zw, appHash), app)
	if err != nil {
		_ = zw.Close()
		return 0, 0, fmt.Errorf("compress app: %w", err)
	}
	if err := zw.Close(); err != nil {
		return 0, 0, fmt.Errorf("close zstd writer: %w", err)
	}
	return stubSize, appSize, nil
}

// ReadTrailer reads and validates both the SCSFX1 binary footer and the JSON manifest.
func ReadTrailer(r io.ReaderAt, fileSize int64) (Trailer, error) {
	ft, err := sfxfmt.ReadFooter(r, fileSize)
	if err != nil {
		return Trailer{}, err
	}
	manifestOffset := ft.StreamOffset + ft.StreamSize
	manifestBytes := make([]byte, ft.ManifestSize)
	if _, err := r.ReadAt(manifestBytes, manifestOffset); err != nil {
		return Trailer{}, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(manifestBytes, &m); err != nil {
		return Trailer{}, fmt.Errorf("%w: %v", sfxfmt.ErrCorrupt, err)
	}
	return Trailer{Footer: ft, Manifest: m}, nil
}
