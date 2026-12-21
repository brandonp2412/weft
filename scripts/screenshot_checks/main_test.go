package main

import (
	"bytes"
	"compress/zlib"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTinyPNG writes a w×h color-type-2 RGB PNG whose pixels cycle through
// colors, so tests control the exact palette and dimensions.
func writeTinyPNG(t *testing.T, path string, w, h int, colors [][3]byte) {
	t.Helper()
	var buf bytes.Buffer
	buf.Write(pngSignature)
	chunk := func(typ string, data []byte) {
		var body bytes.Buffer
		body.WriteString(typ)
		body.Write(data)
		var size [4]byte
		binary.BigEndian.PutUint32(size[:], uint32(len(data)))
		buf.Write(size[:])
		buf.Write(body.Bytes())
		var crc [4]byte
		binary.BigEndian.PutUint32(crc[:], crc32.ChecksumIEEE(body.Bytes()))
		buf.Write(crc[:])
	}
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:], uint32(h))
	ihdr[8] = 8 // bit depth
	ihdr[9] = 2 // color type: RGB
	chunk("IHDR", ihdr)
	var raw bytes.Buffer
	for y := range h {
		raw.WriteByte(0) // filter: none
		for x := range w {
			c := colors[(y*w+x)%len(colors)]
			raw.Write(c[:])
		}
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	if _, err := zw.Write(raw.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	chunk("IDAT", zbuf.Bytes())
	chunk("IEND", nil)
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpaqueRGB(t *testing.T) {
	header := make([]byte, 26)
	copy(header, pngSignature)
	header[25] = 2
	if !opaqueRGB(header) {
		t.Error("color-type-2 header rejected")
	}
	header[25] = 6
	if opaqueRGB(header) {
		t.Error("RGBA header accepted as opaque RGB")
	}
	if opaqueRGB(header[:20]) {
		t.Error("truncated header accepted")
	}
}

func TestPalette(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	a := color.RGBA{0xF0, 0xB7, 0x6F, 0xFF}
	b := color.RGBA{0x23, 0x21, 0x1E, 0xFF}
	c := color.RGBA{0x19, 0x18, 0x16, 0xFF}
	img.Set(0, 0, a)
	img.Set(1, 0, b)
	img.Set(0, 1, a)
	img.Set(1, 1, c)
	want := map[[3]byte]int{{0xF0, 0xB7, 0x6F}: 2, {0x23, 0x21, 0x1E}: 1, {0x19, 0x18, 0x16}: 1}
	got := palette(img)
	if len(got) != len(want) {
		t.Fatalf("palette has %d colors, want %d", len(got), len(want))
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("color %v: count %d, want %d", k, got[k], v)
		}
	}
}

func TestCheckCaptureAcceptsRGB(t *testing.T) {
	path := filepath.Join(t.TempDir(), "room-picker.png")
	writeTinyPNG(t, path, 4, 1, [][3]byte{{0xF0, 0xB7, 0x6F}, {0x23, 0x21, 0x1E}})
	err := checkCapture(path, capture{name: "room-picker", colors: []string{"F0B76F", "23211E"}})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestCheckCaptureRejectsMissingColor(t *testing.T) {
	path := filepath.Join(t.TempDir(), "room-picker.png")
	writeTinyPNG(t, path, 2, 1, [][3]byte{{0xF0, 0xB7, 0x6F}})
	err := checkCapture(path, capture{name: "room-picker", colors: []string{"F0B76F", "23211E"}})
	if err == nil || !strings.Contains(err.Error(), "missing expected color #23211E") {
		t.Fatalf("expected missing-color error, got %v", err)
	}
}

func TestCheckCaptureRejectsNonRGB(t *testing.T) {
	data := make([]byte, 26)
	copy(data, pngSignature)
	data[25] = 6
	path := filepath.Join(t.TempDir(), "kitten-preview.png")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	err := checkCapture(path, captures[0])
	if err == nil || !strings.Contains(err.Error(), "expected an opaque RGB PNG") {
		t.Fatalf("expected opaque-RGB error, got %v", err)
	}
}

func TestKittenPhotoPresent(t *testing.T) {
	// Shades are deliberately non-blue (g > b) so only added entries count
	// toward bluePixels.
	shades := func(n int) map[[3]byte]int {
		m := make(map[[3]byte]int)
		for i := range n {
			m[[3]byte{byte(i), 0x80, 0x40}] = 100
		}
		return m
	}
	blue := [3]byte{10, 20, 100}

	counts := shades(48)
	counts[blue] = 15000
	if !kittenPhotoPresent(counts) {
		t.Error("48 in-range shades plus 15000 blue pixels should pass")
	}

	lowShades := shades(47)
	lowShades[blue] = 15000
	if kittenPhotoPresent(lowShades) {
		t.Error("47 shades should fail")
	}

	lowBlue := shades(48)
	lowBlue[blue] = 14999
	if kittenPhotoPresent(lowBlue) {
		t.Error("14999 blue pixels should fail")
	}

	// Boundaries are inclusive: exactly 30 and exactly 1200 count as shades.
	boundary := make(map[[3]byte]int)
	for i := range 46 {
		boundary[[3]byte{byte(i), 0x80, 0x40}] = 100
	}
	boundary[[3]byte{200, 0x80, 0x40}] = 30
	boundary[[3]byte{201, 0x80, 0x40}] = 1200
	boundary[blue] = 15000
	if !kittenPhotoPresent(boundary) {
		t.Error("counts of exactly 30 and 1200 should count as shades")
	}

	// Blue detection is strict: equal channels, b-r of exactly 20, or b of
	// exactly 80 do not count even at huge pixel volumes.
	notBlue := shades(48)
	notBlue[[3]byte{50, 50, 64}] = 99999 // r == g
	notBlue[[3]byte{10, 30, 50}] = 99999 // b <= 80
	notBlue[[3]byte{75, 90, 95}] = 99999 // b-r == 20, not > 20
	notBlue[[3]byte{60, 80, 80}] = 99999 // g == b
	if kittenPhotoPresent(notBlue) {
		t.Error("non-blue pixels should not contribute to bluePixels")
	}
}

func TestWriteManifest(t *testing.T) {
	dir := t.TempDir()
	for i, name := range manifestNames {
		writeTinyPNG(t, filepath.Join(dir, name+".png"), 3+i, 2, [][3]byte{{byte(i), 1, 2}})
	}
	if err := writeManifest(dir); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	prefix := "[\n  {\n    \"name\": \"inbox\",\n"
	if !bytes.HasPrefix(data, []byte(prefix)) || !bytes.HasSuffix(data, []byte("]\n")) {
		t.Errorf("manifest layout unexpected: %q...%q", data[:min(len(data), 40)], data[max(0, len(data)-10):])
	}
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		t.Fatal(err)
	}
	if len(entries) != len(manifestNames) {
		t.Fatalf("manifest has %d entries, want %d", len(entries), len(manifestNames))
	}
	first := entries[0]
	if first.Name != "inbox" || first.File != "inbox.png" || first.Width != 3 || first.Height != 2 {
		t.Errorf("first entry mismatch: %+v", first)
	}
	pngBytes, err := os.ReadFile(filepath.Join(dir, "inbox.png"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(pngBytes)
	if first.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("sha256 mismatch: %s", first.SHA256)
	}
}

func TestWriteManifestRejectsDuplicates(t *testing.T) {
	dir := t.TempDir()
	writeTinyPNG(t, filepath.Join(dir, "inbox.png"), 3, 2, [][3]byte{{9, 9, 9}})
	writeTinyPNG(t, filepath.Join(dir, "keyboard-help.png"), 3, 2, [][3]byte{{9, 9, 9}})
	err := writeManifest(dir)
	if err == nil || !strings.Contains(err.Error(), "Duplicate capture") {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}
