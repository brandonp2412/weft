package tui

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/sixel"
	"golang.org/x/image/draw"
)

// Run keeps terminal image painting synchronized with Bubble Tea's text frames.
func Run(ctx context.Context, m Model) (tea.Model, error) {
	options := []tea.ProgramOption{tea.WithContext(ctx), tea.WithFPS(120)}
	if m.settings.ImagePreviews {
		m.graphics = &sixelOutput{File: os.Stdout}
		options = append(options, tea.WithOutput(m.graphics))
	}
	return tea.NewProgram(m, options...).Run()
}

type sixelTile struct {
	image                 *image.NRGBA
	width, height         int
	cellWidth, cellHeight int
	topPadding            int
	// background fills the padding and any transparency; the zero value uses
	// the preview background.
	background color.NRGBA
}

func (tile sixelTile) rows() int {
	return (tile.topPadding + tile.height + tile.cellHeight - 1) / tile.cellHeight
}

func (tile sixelTile) columns() int {
	return (tile.width + tile.cellWidth - 1) / tile.cellWidth
}

type sixelPlacement struct {
	tile                 sixelTile
	x, y, firstRow, rows int
}

type sixelFrame struct {
	id     uint64
	images []sixelPlacement
	under  string // text rows covered by the images
	wiped  []sixelPlacement
}

type sixelOutput struct {
	*os.File
	mu      sync.Mutex
	pending []sixelFrame
	active  []sixelPlacement
	// One-row slices of active images that share a line with a wide character.
	wiped   []sixelPlacement
	frameID uint64
	encoded map[sixelCrop]string
}

type sixelCrop struct {
	tile           sixelTile
	firstRow, rows int
}

// Erase display (2J), scroll or insert/delete line (S, T, L, M), set a scroll
// region (r) and reverse index (ESC M). The renderer scrolls a region by one
// line with a bare newline or reverse index, so the region itself has to count.
// A newline scrolling the whole screen is not listed: it cannot be told from
// cursor movement, and Weft's header and footer never scroll with the rest.
var disturbsImages = regexp.MustCompile(`\x1b(M|\[(2J|[0-9]*[LMST]|[0-9;]*r))`)

const graphicsTitle = "weft:graphics:"
const graphicsTitleSequence = "\x1b]2;" + graphicsTitle

// Bubble Tea emits a changed window title in the same write as its text frame.
// Use that sequence as a frame marker and restore the normal title on output.
// The marker only changes, and images are only repainted, when the placements
// or the text rows under them change. Typing elsewhere stays cheap.
func (o *sixelOutput) frameTitle(content string, images []sixelPlacement) string {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.pending) == 0 && len(images) == 0 {
		return "weft"
	}
	under, wiped := coveredRows(content, images), wipedRows(content, images)
	if last := len(o.pending) - 1; last < 0 || o.pending[last].under != under || !slices.Equal(o.pending[last].images, images) || !slices.Equal(o.pending[last].wiped, wiped) {
		o.frameID++
		if len(o.pending) == 16 {
			o.pending = slices.Delete(o.pending, 0, 1)
		}
		o.pending = append(o.pending, sixelFrame{o.frameID, images, under, wiped})
	}
	return graphicsTitle + strconv.FormatUint(o.frameID, 10)
}

func coveredRows(content string, images []sixelPlacement) string {
	if len(images) == 0 {
		return ""
	}
	lines := strings.Split(content, "\n")
	var under strings.Builder
	for _, p := range images {
		for y := p.y; y < min(p.y+p.rows, len(lines)); y++ {
			// Only the columns under the image matter; the rest of the line
			// belongs to other panes that change on their own.
			under.WriteString(ansi.Cut(lines[y], p.x, p.x+p.tile.columns()))
			under.WriteByte('\n')
		}
	}
	return under.String()
}

// The renderer cannot trust the terminal to measure wide characters as it
// does, so whenever the screen changes it erases and rewrites every line that
// holds one, changed or not. That takes the image pixels on the line with it.
// Return those image rows as slices that can be repainted on their own.
func wipedRows(content string, images []sixelPlacement) []sixelPlacement {
	if len(images) == 0 {
		return nil
	}
	lines := strings.Split(content, "\n")
	var wiped []sixelPlacement
	for _, p := range images {
		for row := range min(p.rows, len(lines)-p.y) {
			if hasWideCharacter(lines[p.y+row]) {
				wiped = append(wiped, sixelPlacement{tile: p.tile, x: p.x, y: p.y + row, firstRow: p.firstRow + row, rows: 1})
			}
		}
	}
	return wiped
}

func hasWideCharacter(line string) bool {
	for text := ansi.Strip(line); text != ""; {
		cluster, width := ansi.FirstGraphemeCluster(text, ansi.GraphemeWidth)
		if cluster == "" {
			break
		}
		if width > 1 || ansi.StringWidthWc(cluster) != width {
			return true
		}
		text = text[len(cluster):]
	}
	return false
}

func (o *sixelOutput) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	inputLength := len(p)
	var frame bytes.Buffer
	// Never draw into the normal screen on shutdown or suspension.
	leaving := bytes.Contains(p, []byte(ansi.ResetModeAltScreenSaveCursor))
	if leaving {
		o.active, o.wiped = nil, nil
	}
	marker := bytes.Index(p, []byte(graphicsTitleSequence))
	// Without a new marker the image rows are unchanged. Repaint anyway if the
	// renderer clears the screen or shifts lines, which can move the pixels.
	if marker < 0 && !leaving && (len(o.active) == 0 || !disturbsImages.Match(p)) {
		if len(o.wiped) == 0 || !bytes.Contains(p, []byte(ansi.EraseLineRight)) {
			return o.File.Write(p)
		}
		frame.Write(p)
		o.paint(&frame, o.wiped)
		if _, err := o.File.Write(frame.Bytes()); err != nil {
			return 0, err
		}
		return inputLength, nil
	}
	// The text renderer can scroll or insert/delete rows even when the
	// logical image placements are unchanged. Terminals move existing
	// sixels with those rows, so erase the old pixels before the text
	// diff and repaint afterward. Keep the erase inside synchronized
	// output when the renderer uses it.
	if len(o.active) != 0 {
		syncStart := []byte(ansi.SetModeSynchronizedOutput)
		if i := bytes.Index(p, syncStart); i >= 0 {
			end := i + len(syncStart)
			frame.Write(p[:end])
			p = p[end:]
		}
		clearSixels(&frame, o.active)
		marker = bytes.Index(p, []byte(graphicsTitleSequence))
	}
	if i := marker; i >= 0 {
		if end := bytes.IndexByte(p[i:], '\a'); end >= 0 {
			id, _ := strconv.ParseUint(string(p[i+len(graphicsTitleSequence):i+end]), 10, 64)
			for _, next := range o.pending {
				if !leaving && next.id == id {
					o.active, o.wiped = next.images, next.wiped
					break
				}
			}
			frame.Write(p[:i])
			frame.WriteString(ansi.SetWindowTitle("weft"))
			p = p[i+end+1:]
		}
	}
	frame.Write(p)
	o.paint(&frame, o.active)
	_, err := o.File.Write(frame.Bytes())
	if err != nil {
		return 0, err
	}
	return inputLength, nil
}

// paint draws after the text, so printing the cells under an image cannot
// erase it, and inside synchronized output when the frame uses it.
func (o *sixelOutput) paint(frame *bytes.Buffer, placements []sixelPlacement) {
	if len(placements) == 0 {
		return
	}
	var images bytes.Buffer
	images.WriteString(ansi.SaveCursor)
	for _, placement := range placements {
		images.WriteString(ansi.CursorPosition(placement.x+1, placement.y+1))
		images.WriteString(o.sixel(placement))
	}
	images.WriteString(ansi.RestoreCursor)
	if end := bytes.LastIndex(frame.Bytes(), []byte(ansi.ResetModeSynchronizedOutput)); end >= 0 {
		tail := bytes.Clone(frame.Bytes()[end:])
		frame.Truncate(end)
		frame.Write(images.Bytes())
		frame.Write(tail)
	} else {
		frame.Write(images.Bytes())
	}
}

func clearSixels(out *bytes.Buffer, images []sixelPlacement) {
	if len(images) == 0 {
		return
	}
	out.WriteString(ansi.SaveCursor)
	out.WriteString("\x1b[0m")
	for _, p := range images {
		for y := p.y; y < p.y+p.rows; y++ {
			out.WriteString(ansi.CursorPosition(p.x+1, y+1))
			fmt.Fprintf(out, "\x1b[%dX", p.tile.columns())
		}
	}
	out.WriteString(ansi.RestoreCursor)
}

func (o *sixelOutput) sixel(p sixelPlacement) string {
	key := sixelCrop{p.tile, p.firstRow, p.rows}
	if encoded, ok := o.encoded[key]; ok {
		return encoded
	}
	img := sixelRaster(p)
	var payload bytes.Buffer
	if err := (&sixel.Encoder{}).Encode(&payload, img); err != nil {
		return ""
	}
	encoded := ansi.SixelGraphics(0, 1, 0, payload.Bytes())
	if len(o.encoded) >= 256 || o.encoded == nil {
		o.encoded = make(map[sixelCrop]string)
	}
	o.encoded[key] = encoded
	return encoded
}

// sixelRaster crops the padded image in terminal-cell coordinates. Only
// the first visible portion of the image includes its original top padding.
func sixelRaster(p sixelPlacement) *image.NRGBA {
	tile := p.tile
	start := p.firstRow * tile.cellHeight
	height := min(tile.topPadding+tile.height-start, p.rows*tile.cellHeight)
	scaled := tile.image
	if tile.width != scaled.Bounds().Dx() || tile.height != scaled.Bounds().Dy() {
		scaled = image.NewNRGBA(image.Rect(0, 0, tile.width, tile.height))
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), tile.image, tile.image.Bounds(), draw.Src, nil)
	}
	img := image.NewNRGBA(image.Rect(0, 0, tile.width, height))
	fill := previewBackground
	if tile.background.A != 0 {
		fill = tile.background
	}
	draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	offset := tile.topPadding - start
	dst := img.Bounds().Intersect(image.Rect(0, offset, tile.width, offset+tile.height))
	if !dst.Empty() {
		draw.Draw(img, dst, scaled, scaled.Bounds().Min.Add(image.Pt(0, dst.Min.Y-offset)), draw.Over)
	}
	return img
}

func (m Model) imageTile(thumb *image.NRGBA, maxColumns, maxRows int) sixelTile {
	if thumb == nil || !m.sixelSupported || m.cellWidth <= 0 || m.cellHeight <= 0 || maxRows <= 0 || maxColumns <= 0 {
		return sixelTile{}
	}
	bounds := thumb.Bounds()
	width, height := previewSize(bounds.Dx(), bounds.Dy(), min(bounds.Dx(), maxColumns*m.cellWidth), min(bounds.Dy(), maxRows*m.cellHeight))
	return sixelTile{image: thumb, width: width, height: height, cellWidth: m.cellWidth, cellHeight: m.cellHeight}
}

func (tile sixelTile) blankLines() []string {
	rows := make([]string, tile.rows())
	blank := "    " + strings.Repeat(" ", tile.columns())
	for i := range rows {
		rows[i] = blank
	}
	return rows
}
