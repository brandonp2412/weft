package tui

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

func TestDecodePreviewJPEGOrientation(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 3, 2))
	copy(img.Pix, []byte{0, 50, 100, 150, 200, 250})
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, img, nil); err != nil {
		t.Fatal(err)
	}
	original := decodePreview(encoded.Bytes())
	if original == nil {
		t.Fatal("could not decode fixture")
	}
	for i, want := range [][6]int{
		{0, 1, 2, 3, 4, 5},
		{2, 1, 0, 5, 4, 3},
		{5, 4, 3, 2, 1, 0},
		{3, 4, 5, 0, 1, 2},
		{0, 3, 1, 4, 2, 5},
		{3, 0, 4, 1, 5, 2},
		{5, 2, 4, 1, 3, 0},
		{2, 5, 1, 4, 0, 3},
	} {
		orientation := i + 1
		// APP1 EXIF with a little-endian TIFF directory containing one SHORT.
		exif := []byte{
			0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0,
			'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0,
			0x12, 1, 3, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0,
		}
		binary.LittleEndian.PutUint16(exif[28:], uint16(orientation))
		data := bytes.Join([][]byte{encoded.Bytes()[:2], exif, encoded.Bytes()[2:]}, nil)
		got := decodePreview(data)
		width, height := 3, 2
		if orientation >= 5 {
			width, height = height, width
		}
		if got == nil || got.Bounds() != image.Rect(0, 0, width, height) {
			t.Fatalf("orientation %d: expected %dx%d image, got %v", orientation, width, height, got)
		}
		for j, pixel := range want {
			if got.NRGBAAt(j%width, j/width) != original.NRGBAAt(pixel%3, pixel/3) {
				t.Fatalf("orientation %d: wrong pixel at index %d", orientation, j)
			}
		}
	}
}

func TestStagedImagePreviewSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	err = png.Encode(f, img)
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("writing image: %v, %v", err, closeErr)
	}
	m := demoModel(t)
	m.input.SetValue("draft")
	_, cmd := m.Update(tea.PasteMsg{Content: path})
	if cmd != nil {
		t.Fatal("decoded an attachment with previews disabled")
	}
	m.settings.ImagePreviews = true
	updated, cmd := m.Update(tea.PasteMsg{Content: path})
	if cmd == nil {
		t.Fatal("preview was not requested")
	}
	preview := cmd()
	decoded := preview.(imagePreviewMsg).image
	if decoded == nil || decoded.Bounds() != img.Bounds() {
		t.Fatal("preview did not preserve the dimensions of a small source image")
	}
	updated, _ = updated.Update(preview)
	if !strings.Contains(updated.View().Content, "▀") || updated.(Model).input.Value() != "draft" {
		t.Fatal("staged preview or draft is missing")
	}
	updated, _ = updated.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	updated, _ = updated.Update(preview)
	if strings.Contains(updated.View().Content, "▀") {
		t.Fatal("discarded attachment preview reappeared")
	}
}

func TestSixelOutputDrawsAfterTextAndClearsRemovedImage(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := &sixelOutput{File: file}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 16))
	img.SetNRGBA(0, 0, color.NRGBA{R: 255, A: 255})
	tile := sixelTile{image: img, width: 8, height: 16, cellWidth: 8, cellHeight: 16}
	frame := []sixelPlacement{{tile: tile, x: 4, y: 2, rows: 1}}
	start := "\x1b]2;" + out.frameTitle("", frame) + "\x07first frame"
	remove := "\x1b]2;" + out.frameTitle("", nil) + "\x07second frame"
	for _, text := range []string{start, remove} {
		if written, err := out.Write([]byte(text)); err != nil || written != len(text) {
			t.Fatalf("write returned %d, %v", written, err)
		}
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	output := string(data)
	draw := strings.Index(output, "\x1b[3;5H\x1bP0;1q")
	clear := strings.Index(output, "\x1b[3;5H\x1b[1X")
	if strings.Contains(output, graphicsTitle) || draw < strings.Index(output, "first frame") ||
		clear <= draw || clear > strings.Index(output, "second frame") || strings.Count(output, "\x1bP0;1q") != 1 {
		t.Fatalf("unexpected terminal output: %q", output)
	}
}

func TestSixelOutputClearsBeforeScrollingUnchangedImages(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := &sixelOutput{File: file}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 16))
	tile := sixelTile{image: img, width: 8, height: 16, cellWidth: 8, cellHeight: 16}
	placements := []sixelPlacement{{tile: tile, x: 4, y: 2, rows: 1}}
	marker := "\x1b]2;" + out.frameTitle("", placements) + "\x07"
	if _, err := out.Write([]byte(marker)); err != nil {
		t.Fatal(err)
	}
	for _, diff := range []string{"\x1b[T", "\x1b[S", "\x1b[3;1H\x1b[L", "\x1b[3;1H\x1b[M"} {
		if err := file.Truncate(0); err != nil {
			t.Fatal(err)
		}
		if _, err := file.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		frame := "\x1b[?2026h" + diff + "\x1b[?2026l"
		if _, err := out.Write([]byte(frame)); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		output := string(data)
		clear := strings.Index(output, "\x1b[3;5H\x1b[1X")
		scroll := strings.Index(output, diff)
		draw := strings.Index(output, "\x1bP0;1q")
		end := strings.Index(output, "\x1b[?2026l")
		if !strings.HasPrefix(output, "\x1b[?2026h") || clear < len("\x1b[?2026h") || scroll <= clear || draw <= scroll || end <= draw {
			t.Fatalf("incorrect erase/scroll/draw order: %q", output)
		}
	}
}

func TestSixelOutputSkipsRepaintWhileTyping(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := &sixelOutput{File: file}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 16))
	tile := sixelTile{image: img, width: 8, height: 16, cellWidth: 8, cellHeight: 16}
	placements := []sixelPlacement{{tile: tile, x: 4, y: 1, rows: 1}}
	title := out.frameTitle("header\nimage\ndraft", placements)
	if _, err := out.Write([]byte("\x1b]2;" + title + "\x07")); err != nil {
		t.Fatal(err)
	}
	if got := out.frameTitle("header\nimage\ndraft a", placements); got != title {
		t.Fatalf("typing below an image changed the frame marker: %q", got)
	}
	if err := file.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	keystroke := "\x1b[?2026h\x1b[3;7Ha\x1b[?2026l"
	if _, err := out.Write([]byte(keystroke)); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != keystroke {
		t.Fatalf("keystroke repainted images: %q", data)
	}
	if got := out.frameTitle("header\nchanged\ndraft a", placements); got == title {
		t.Fatal("changing text under an image must repaint it")
	}
}

func TestSixelRasterTopPaddingAndScrollCrop(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 24))
	for y := range 24 {
		for x := range 8 {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(y + 1), A: 255})
		}
	}
	tile := sixelTile{image: img, width: 8, height: 24, cellWidth: 8, cellHeight: 16, topPadding: 3}
	if tile.rows() != 2 {
		t.Fatal("incorrect padded row count")
	}
	first := sixelRaster(sixelPlacement{tile: tile, rows: 1})
	if first.NRGBAAt(0, 2) != previewBackground || first.NRGBAAt(0, 3).R != 1 || first.NRGBAAt(0, 15).R != 13 {
		t.Fatal("top padding or first crop is incorrect")
	}
	second := sixelRaster(sixelPlacement{tile: tile, firstRow: 1, rows: 1})
	if second.Bounds().Dy() != 11 || second.NRGBAAt(0, 0).R != 14 || second.NRGBAAt(0, 10).R != 24 {
		t.Fatal("scroll crop repeated padding or lost image pixels")
	}
}

// A hard scroll moves sixel pixels with the text, so every way the real
// renderer has of scrolling must be recognised.
func TestSixelOutputDetectsRendererScrolls(t *testing.T) {
	const width, height = 40, 20
	for _, shift := range []int{-3, -1, 1, 3} {
		for _, region := range [][2]int{{0, height}, {2, height - 3}, {2, height}} {
			var out bytes.Buffer
			renderer := uv.NewTerminalRenderer(&out, []string{"TERM=foot"})
			renderer.SetFullscreen(true)
			renderer.SetScrollOptim(true)
			screen := uv.NewScreenBuffer(width, height)
			render := func(offset int) {
				lines := make([]string, height)
				for y := range lines {
					lines[y] = fmt.Sprintf("fixed row %d", y)
					if y >= region[0] && y < region[1] {
						lines[y] = strings.Repeat(string(rune('A'+y+offset)), width-1)
					}
				}
				screen.Clear()
				uv.NewStyledString(strings.Join(lines, "\n")).Draw(screen, screen.Bounds())
				renderer.Render(screen.RenderBuffer)
				if err := renderer.Flush(); err != nil {
					t.Fatal(err)
				}
			}
			if shift == 1 && region == [2]int{0, height} {
				continue // a bare newline; Weft never scrolls its whole screen
			}
			render(4)
			out.Reset()
			render(4 + shift)
			// Scrolling renders far less than a full repaint of the region.
			if out.Len() < width*8 && !disturbsImages.Match(out.Bytes()) {
				t.Errorf("shift %d of rows %v went undetected: %q", shift, region, out.String())
			}
		}
	}
}

// The real renderer erases lines holding wide characters even when only
// another line changed, so the image rows on them must be painted again.
func TestSixelOutputRepaintsRowsBesideEmoji(t *testing.T) {
	file, err := os.CreateTemp(t.TempDir(), "terminal")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := &sixelOutput{File: file}
	img := image.NewNRGBA(image.Rect(0, 0, 8, 48))
	tile := sixelTile{image: img, width: 8, height: 48, cellWidth: 8, cellHeight: 16}
	placements := []sixelPlacement{{tile: tile, x: 30, y: 1, rows: 3}}
	renderer := uv.NewTerminalRenderer(out, []string{"TERM=foot"})
	renderer.SetFullscreen(true)
	screen := uv.NewScreenBuffer(40, 6)
	render := func(draft string) string {
		content := "header\nplain\n\U0001F6E1\uFE0F shield\n\U0001F3E1 house\nfooter\n" + draft
		title := out.frameTitle(content, placements)
		screen.Clear()
		uv.NewStyledString(content).Draw(screen, screen.Bounds())
		renderer.Render(screen.RenderBuffer)
		if err := file.Truncate(0); err != nil {
			t.Fatal(err)
		}
		if _, err := file.Seek(0, 0); err != nil {
			t.Fatal(err)
		}
		// Stand in for Bubble Tea, which sends the title with the first frame.
		if draft == "a" {
			if _, err := out.Write([]byte("\x1b]2;" + title + "\x07")); err != nil {
				t.Fatal(err)
			}
		}
		if err := renderer.Flush(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(file.Name())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	render("a")
	output := render("ab")
	if !strings.Contains(output, "\x1b[K") {
		t.Fatalf("renderer no longer erases emoji lines: %q", output)
	}
	erase := strings.LastIndex(output, "\x1b[K")
	for _, row := range []string{"\x1b[3;31H\x1bP", "\x1b[4;31H\x1bP"} {
		if strings.Index(output, row) < erase {
			t.Fatalf("image row %q not repainted after erase: %q", row, output)
		}
	}
	if count := strings.Count(output, "\x1bP"); count != 2 {
		t.Fatalf("repainted %d slices, want only the 2 emoji rows: %q", count, output)
	}
}
