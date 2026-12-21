package tui

import (
	"context"
	"hash/fnv"
	"image"
	"image/color"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"

	"weft/internal/store"
)

// Avatars are two columns by one row, which is square on a typical cell
// (about twice as tall as it is wide). With sixel they show the room picture;
// everywhere else, and for rooms without a picture, they show a coloured
// initial.
const (
	avatarColumns = 2
	avatarSource  = 64 // stored size of the square picture
	// sidebarTop is the first room row in the sidebar.
	sidebarTop = 4
	// The small-screen header picture spans both heading rows, still square.
	headerAvatarColumns = 4
	headerAvatarRows    = 2
)

// roomAvatarMsg reports the avatar URI found for a room, "" for none.
type roomAvatarMsg struct {
	room, url string
	err       error
}

type avatarMsg struct {
	url   string
	image *image.NRGBA
}

var avatarPalette = []color.Color{
	lipgloss.Color("#E0A458"), lipgloss.Color("#8FB996"), lipgloss.Color("#7FA7C9"), lipgloss.Color("#C98FB0"),
	lipgloss.Color("#C9856B"), lipgloss.Color("#A79BD1"), lipgloss.Color("#78B7B2"), lipgloss.Color("#D1C27A"),
}

func avatarInitial(title string) string {
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return string(unicode.ToUpper(r))
		}
	}
	return "#"
}

func avatarColor(roomID string) color.Color {
	h := fnv.New32a()
	_, _ = h.Write([]byte(roomID))
	return avatarPalette[int(h.Sum32())%len(avatarPalette)]
}

// decodeAvatar crops the picture to a centred square.
func decodeAvatar(data []byte) *image.NRGBA {
	source := decodeImageFit(data, 256, 256)
	if source == nil {
		return nil
	}
	b := source.Bounds()
	side := min(b.Dx(), b.Dy())
	square := image.Rect(0, 0, side, side).Add(image.Pt(b.Min.X+(b.Dx()-side)/2, b.Min.Y+(b.Dy()-side)/2))
	out := image.NewNRGBA(image.Rect(0, 0, min(side, avatarSource), min(side, avatarSource)))
	draw.CatmullRom.Scale(out, out.Bounds(), source, square, draw.Src, nil)
	return out
}

// nextAvatar fetches one missing avatar for a visible room at a time.
func (m *Model) nextAvatar() tea.Cmd {
	if !m.settings.ImagePreviews || !m.sixelSupported || m.backend == nil || m.avatarLoading != "" {
		return nil
	}
	for _, r := range m.avatarRooms() {
		if r.Avatar == "" {
			if m.avatarChecked[r.ID] || r.Membership == "invite" {
				continue
			}
			m.avatarLoading = "room:" + r.ID
			backend, ctx, room := m.backend, m.ctx, r.ID
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				url, err := backend.FetchRoomAvatar(ctx, room)
				return roomAvatarMsg{room: room, url: url, err: err}
			}
		}
		if _, known := m.avatars[r.Avatar]; known {
			continue
		}
		m.avatarLoading = r.Avatar
		backend, ctx, url := m.backend, m.ctx, r.Avatar
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			data, err := backend.RoomAvatar(ctx, url)
			if err != nil {
				return avatarMsg{url: url}
			}
			return avatarMsg{url: url, image: decodeAvatar(data)}
		}
	}
	return nil
}

// avatarRooms lists the rooms whose pictures are on screen: the sidebar rows,
// or just the open room when the sidebar is hidden.
func (m Model) avatarRooms() []store.Room {
	if m.sidebarWidth() == 0 {
		if m.current == "" {
			return nil
		}
		return []store.Room{m.room()}
	}
	start, end := m.sidebarRoomRange()
	return m.rooms[start:end]
}

func (m *Model) receiveRoomAvatar(v roomAvatarMsg) {
	m.avatarLoading = ""
	if m.avatarChecked == nil {
		m.avatarChecked = make(map[string]bool)
	}
	// A failed lookup is retried once the avatar cache is rebuilt, not now.
	m.avatarChecked[v.room] = true
	for i := range m.rooms {
		if m.rooms[i].ID == v.room {
			m.rooms[i].Avatar = v.url
		}
	}
}

func (m *Model) receiveAvatar(v avatarMsg) {
	m.avatarLoading = ""
	if m.avatars == nil {
		m.avatars = make(map[string]*image.NRGBA)
	}
	m.avatars[v.url] = v.image // nil records a failure so it is not retried
}

func (m Model) avatarsDrawn() bool {
	return m.settings.ImagePreviews && m.graphics != nil && m.sixelSupported && m.cellWidth > 0 && m.cellHeight > 0
}

// avatarPicture returns the picture to draw for a room, or nil to show its
// coloured initial as text.
func (m Model) avatarPicture(r store.Room) *image.NRGBA {
	if !m.avatarsDrawn() {
		return nil
	}
	if r.Avatar == "" {
		return placeholderAvatar(r.ID, avatarInitial(oneLine(r.Title())))
	}
	return m.avatars[r.Avatar]
}

func (m Model) avatarTile(img *image.NRGBA, columns, rows int, background color.Color) sixelTile {
	side := min(columns*m.cellWidth, rows*m.cellHeight)
	return sixelTile{
		image: img, width: side, height: side, cellWidth: m.cellWidth, cellHeight: m.cellHeight,
		topPadding: (rows*m.cellHeight - side) / 2, background: color.NRGBAModel.Convert(background).(color.NRGBA),
	}
}

// avatarCell is the two-column text under (or instead of) an avatar picture.
// A nil background leaves the terminal's own, possibly translucent, one.
func (m Model) avatarCell(r store.Room, background color.Color) string {
	if m.avatarPicture(r) != nil {
		style := lipgloss.NewStyle()
		if background != nil {
			style = style.Background(background)
		}
		return style.Render(strings.Repeat(" ", avatarColumns))
	}
	return lipgloss.NewStyle().Foreground(bg).Background(avatarColor(r.ID)).Bold(true).
		Render(avatarInitial(oneLine(r.Title())) + " ")
}

// headerAvatar is the text for each heading row of the open room's picture on
// small screens, where no sidebar shows it, and the picture's placement.
func (m Model) headerAvatar() ([]string, []sixelPlacement) {
	r := m.room()
	if m.sidebarWidth() != 0 || r.ID == "" {
		return nil, nil
	}
	if img := m.avatarPicture(r); img != nil {
		blank := strings.Repeat(" ", headerAvatarColumns)
		tile := m.avatarTile(img, headerAvatarColumns, headerAvatarRows, bg)
		return []string{blank, blank}, []sixelPlacement{{tile: tile, x: 1, y: 0, rows: headerAvatarRows}}
	}
	block := lipgloss.NewStyle().Foreground(bg).Background(avatarColor(r.ID)).Bold(true)
	initial := avatarInitial(oneLine(r.Title()))
	return []string{block.Render(fit(" "+initial, headerAvatarColumns)), block.Render(strings.Repeat(" ", headerAvatarColumns))}, nil
}

// sidebarAvatars places the loaded room pictures over their sidebar rows.
func (m Model) sidebarAvatars() []sixelPlacement {
	if m.sidebarWidth() == 0 {
		return nil
	}
	var out []sixelPlacement
	start, end := m.sidebarRoomRange()
	for i, r := range m.rooms[start:end] {
		img := m.avatarPicture(r)
		if img == nil {
			continue
		}
		var background color.Color = bg
		if r.ID == m.current {
			background = line
		}
		tile := m.avatarTile(img, avatarColumns, 1, background)
		out = append(out, sixelPlacement{tile: tile, x: 1, y: sidebarTop + i, rows: 1})
	}
	return out
}

var (
	placeholders    sync.Map // roomID+initial -> *image.NRGBA
	placeholderFont *opentype.Font
	placeholderOnce sync.Once
)

// placeholderAvatar draws a coloured square with the room's initial centred
// in it. Text cells can't centre a letter in two columns, a picture can.
func placeholderAvatar(roomID, initial string) *image.NRGBA {
	key := roomID + "\x00" + initial
	if v, ok := placeholders.Load(key); ok {
		return v.(*image.NRGBA)
	}
	placeholderOnce.Do(func() { placeholderFont, _ = opentype.Parse(gobold.TTF) })
	if placeholderFont == nil {
		return nil
	}
	const size = avatarSource
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	fill := color.NRGBAModel.Convert(avatarColor(roomID)).(color.NRGBA)
	draw.Draw(img, img.Bounds(), image.NewUniform(fill), image.Point{}, draw.Src)
	face, err := opentype.NewFace(placeholderFont, &opentype.FaceOptions{Size: size * 0.6, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		return nil
	}
	defer face.Close()
	d := &font.Drawer{Dst: img, Src: image.NewUniform(color.NRGBAModel.Convert(bg)), Face: face}
	bounds, _ := d.BoundString(initial)
	w := (bounds.Max.X - bounds.Min.X).Round()
	h := (bounds.Max.Y - bounds.Min.Y).Round()
	d.Dot = fixed.Point26_6{
		X: fixed.I((size-w)/2) - bounds.Min.X,
		Y: fixed.I((size-h)/2) - bounds.Min.Y,
	}
	d.DrawString(initial)
	placeholders.Store(key, img)
	return img
}
