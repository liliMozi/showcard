package trailer

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"showcard-desktop/tools/win-installer/sfxfmt"
)

func TestSolidOverlayRoundtripAndVerification(t *testing.T) {
	dir := t.TempDir()
	sfxPath := filepath.Join(dir, "sfx.exe")
	stubPath := filepath.Join(dir, "stub.exe")
	appPath := filepath.Join(dir, "Showcard.exe")
	outPath := filepath.Join(dir, "Showcard-Setup.exe")

	sfxData := []byte("MZ-sfx-bootstrapper-header-1234567890")
	sharedRuntime := bytes.Repeat([]byte("SHARED-GO-MYGO-RUNTIME-BLOCK-0123456789abcdef"), 2048)
	stubData := append(append([]byte(nil), sharedRuntime...), bytes.Repeat([]byte("STUB-ONLY-ASSETS"), 512)...)
	appData := append(append([]byte(nil), sharedRuntime...), bytes.Repeat([]byte("APP-ONLY-ENGINE-CODE"), 2048)...)

	for p, b := range map[string][]byte{
		sfxPath:  sfxData,
		stubPath: stubData,
		appPath:  appData,
	} {
		if err := os.WriteFile(p, b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	stats, err := WriteSolidOverlay(outPath, sfxPath, stubPath, appPath, Manifest{
		Version:        "0.1.0-beta",
		AppName:        "Showcard",
		Identifier:     "org.showcard.desktop",
		InstallDirName: "Showcard",
		ExeName:        "Showcard.exe",
	})
	if err != nil {
		t.Fatalf("WriteSolidOverlay: %v", err)
	}
	if stats.SFXSize != int64(len(sfxData)) || stats.StubSize != int64(len(stubData)) || stats.AppSize != int64(len(appData)) {
		t.Fatalf("unexpected stats: %+v", stats)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() != stats.TotalSize {
		t.Fatalf("file size = %d, want %d", fi.Size(), stats.TotalSize)
	}

	tr, err := ReadTrailer(f, fi.Size())
	if err != nil {
		t.Fatalf("ReadTrailer: %v", err)
	}
	if tr.Manifest.Version != "0.1.0-beta" || tr.Footer.StreamOffset != stats.SFXSize {
		t.Fatalf("unexpected trailer: %+v", tr)
	}

	var gotStub bytes.Buffer
	if err := sfxfmt.ExtractStub(f, tr.Footer, &gotStub); err != nil {
		t.Fatalf("ExtractStub: %v", err)
	}
	if !bytes.Equal(gotStub.Bytes(), stubData) {
		t.Fatalf("extracted stub differs")
	}

	var gotApp bytes.Buffer
	var lastDone, lastTotal int64
	if err := sfxfmt.ExtractApp(f, tr.Footer, &gotApp, func(done, total int64) {
		lastDone, lastTotal = done, total
	}); err != nil {
		t.Fatalf("ExtractApp: %v", err)
	}
	if lastDone != lastTotal || lastTotal != stats.StubSize+stats.AppSize {
		t.Fatalf("progress ended at %d/%d, want %d", lastDone, lastTotal, stats.StubSize+stats.AppSize)
	}
	if !bytes.Equal(gotApp.Bytes(), appData) {
		t.Fatalf("extracted app differs")
	}

	if err := sfxfmt.VerifyAll(f, tr.Footer); err != nil {
		t.Fatalf("VerifyAll: %v", err)
	}

	if _, err := sfxfmt.ReadFooter(bytes.NewReader(sfxData), int64(len(sfxData))); !errors.Is(err, sfxfmt.ErrNoTrailer) {
		t.Fatalf("expected ErrNoTrailer on plain sfx, got %v", err)
	}

	rawOut, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sfxfmt.ReadFooter(bytes.NewReader(rawOut[:len(rawOut)-10]), int64(len(rawOut)-10)); !errors.Is(err, sfxfmt.ErrNoTrailer) {
		t.Fatalf("expected ErrNoTrailer on truncated file, got %v", err)
	}

	tampered := append([]byte(nil), rawOut...)
	tampered[tr.Footer.StreamOffset+tr.Footer.StreamSize/2] ^= 0xff
	tamperedReader := bytes.NewReader(tampered)
	ft2, err := sfxfmt.ReadFooter(tamperedReader, int64(len(tampered)))
	if err != nil {
		t.Fatalf("ReadFooter on tampered stream should still parse footer: %v", err)
	}
	if err := sfxfmt.VerifyAll(tamperedReader, ft2); !errors.Is(err, sfxfmt.ErrIntegrity) {
		t.Fatalf("expected ErrIntegrity on tampered stream, got %v", err)
	}
}
