package main

import (
	"encoding/binary"
	"image"
	"image/color"
	"testing"
)

func TestBuildSysoAMD64(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 128, 128))
	for y := 0; y < 128; y++ {
		for x := 0; x < 128; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: 0x53, G: 0x7D, B: 0x96, A: 0xFF})
		}
	}
	raw, err := buildSyso(img, config{
		arch:        "amd64",
		version:     "0.1.0-beta",
		identifier:  "org.showcard.installer",
		productName: "Showcard Setup",
		exeName:     "Showcard-Setup.exe",
		companyName: "Showcard",
	})
	if err != nil {
		t.Fatalf("buildSyso: %v", err)
	}
	if len(raw) < 256 {
		t.Fatalf("unexpectedly small syso: %d B", len(raw))
	}
	le := binary.LittleEndian
	if got := le.Uint16(raw[0:2]); got != 0x8664 {
		t.Fatalf("COFF machine = %#x, want 0x8664", got)
	}
	if got := string(raw[20:25]); got != ".rsrc" {
		t.Fatalf("section name = %q, want .rsrc", got)
	}
	if got := le.Uint16(raw[52:54]); got != uint16(len(iconSizes)+3) {
		t.Fatalf("relocation count = %d, want %d", got, len(iconSizes)+3)
	}
	if got := le.Uint16(raw[60+14 : 60+16]); got != 4 {
		t.Fatalf("root resource types = %d, want 4", got)
	}
}
