// Command screenshot_checks validates freshly captured Weft screenshots and
// writes their manifest, replacing the ad-hoc checks that used to live inline
// in scripts/screenshots.sh.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
)

var pngSignature = []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}

type capture struct {
	name   string
	colors []string
	kitten bool
}

var captures = []capture{
	{name: "kitten-preview", colors: []string{"F0B76F", "B8CDE5", "23211E", "191816"}, kitten: true},
	{name: "room-picker", colors: []string{"F0B76F", "23211E"}},
}

var manifestNames = []string{
	"inbox", "keyboard-help", "message-selected", "room-filtered",
	"garden-room", "search-prompt", "search-results", "account-details",
	"pinned-room", "kitten-preview", "room-picker",
}

type entry struct {
	Name   string `json:"name"`
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	SHA256 string `json:"sha256"`
}

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: screenshot_checks WORKDIR")
		os.Exit(1)
	}
	root := os.Args[1]
	for _, c := range captures {
		if err := checkCapture(filepath.Join(root, c.name+".png"), c); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	if err := writeManifest(root); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func checkCapture(path string, c capture) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("%s: %v", c.name, err)
	}
	// PNG IHDR color type 2 explicitly encodes RGB without alpha.
	if !opaqueRGB(data) {
		return fmt.Errorf("%s: expected an opaque RGB PNG", c.name)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("%s: %v", c.name, err)
	}
	counts := palette(img)
	for _, color := range c.colors {
		rgb, err := parseHex(color)
		if err != nil {
			return fmt.Errorf("%s: %v", c.name, err)
		}
		if counts[rgb] == 0 {
			return fmt.Errorf("%s: missing expected color #%s", c.name, color)
		}
	}
	if c.kitten && !kittenPhotoPresent(counts) {
		return fmt.Errorf("%s: kitten photo is missing from the capture", c.name)
	}
	return nil
}

func opaqueRGB(data []byte) bool {
	return len(data) >= 26 && data[25] == 2
}

func palette(img image.Image) map[[3]byte]int {
	counts := make(map[[3]byte]int)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			r, g, bl, _ := img.At(x, y).RGBA()
			counts[[3]byte{byte(r >> 8), byte(g >> 8), byte(bl >> 8)}]++
		}
	}
	return counts
}

// kittenPhotoPresent reports whether the capture contains the seeded kitten
// photo. The photo adds many shades that cover more pixels than antialiased
// text, plus a measurable share of sky-blue pixels.
func kittenPhotoPresent(counts map[[3]byte]int) bool {
	photoColors, bluePixels := 0, 0
	for rgb, count := range counts {
		if count >= 30 && count <= 1200 {
			photoColors++
		}
		r, g, b := int(rgb[0]), int(rgb[1]), int(rgb[2])
		if r < g && g < b && b-r > 20 && b > 80 {
			bluePixels += count
		}
	}
	return photoColors >= 48 && bluePixels >= 15000
}

func parseHex(s string) ([3]byte, error) {
	if len(s) != 6 {
		return [3]byte{}, fmt.Errorf("bad color %q", s)
	}
	n, err := hex.DecodeString(s)
	if err != nil || len(n) != 3 {
		return [3]byte{}, fmt.Errorf("bad color %q", s)
	}
	return [3]byte{n[0], n[1], n[2]}, nil
}

func writeManifest(root string) error {
	seen := map[string]string{}
	entries := make([]entry, 0, len(manifestNames))
	for _, name := range manifestNames {
		data, err := os.ReadFile(filepath.Join(root, name+".png"))
		if err != nil {
			return fmt.Errorf("%s: %v", name, err)
		}
		if !bytes.HasPrefix(data, pngSignature) || len(data) < 24 {
			return fmt.Errorf("%s: not a PNG capture", name)
		}
		sum := sha256.Sum256(data)
		digest := hex.EncodeToString(sum[:])
		if prev, dup := seen[digest]; dup {
			return fmt.Errorf("Duplicate capture: %s (same as %s)", name, prev)
		}
		seen[digest] = name
		entries = append(entries, entry{
			Name:   name,
			File:   name + ".png",
			Width:  int(binary.BigEndian.Uint32(data[16:20])),
			Height: int(binary.BigEndian.Uint32(data[20:24])),
			SHA256: digest,
		})
	}
	encoded, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "manifest.json"), append(encoded, '\n'), 0o644)
}
