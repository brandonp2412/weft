package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestAvatarInitial(t *testing.T) {
	for title, want := range map[string]string{"The studio": "T", "#matrix": "M", "!abc:x": "A", "漢字": "漢", "": "#"} {
		if got := avatarInitial(title); got != want {
			t.Errorf("avatarInitial(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestDecodeAvatarIsSquare(t *testing.T) {
	img := decodeAvatar(demoImage)
	if img == nil {
		t.Fatal("demo image did not decode")
	}
	if b := img.Bounds(); b.Dx() != b.Dy() || b.Dx() > avatarSource {
		t.Errorf("avatar is %dx%d, want a square of at most %d", b.Dx(), b.Dy(), avatarSource)
	}
}

func sixelDemo(t *testing.T) Model {
	m := demoModel(t)
	m.graphics = &sixelOutput{}
	m.sixelSupported, m.cellWidth, m.cellHeight = true, 10, 20
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return updated.(Model)
}

func TestSidebarAvatarsAreSquareAndOnRoomRows(t *testing.T) {
	m := sixelDemo(t)
	placements := m.sidebarAvatars()
	if len(placements) != 1 {
		t.Fatalf("got %d placements, want 1 (only The garden has a picture)", len(placements))
	}
	p := placements[0]
	if p.tile.width != p.tile.height || p.tile.columns() != avatarColumns || p.rows != 1 || p.tile.rows() != 1 {
		t.Errorf("tile %dx%d covers %d columns, %d rows", p.tile.width, p.tile.height, p.tile.columns(), p.tile.rows())
	}
	lines := strings.Split(ansi.Strip(m.sidebar()), "\n")
	if !strings.Contains(lines[p.y], "The garden") {
		t.Errorf("avatar row %d is %q, want The garden", p.y, lines[p.y])
	}
}

func TestSidebarWithoutSixelUsesInitials(t *testing.T) {
	m := demoModel(t)
	m.avatars = nil
	if len(m.sidebarAvatars()) != 0 {
		t.Error("placements without sixel support")
	}
	if !strings.Contains(ansi.Strip(m.sidebar()), "T  The studio") {
		t.Errorf("missing initial block: %q", ansi.Strip(m.sidebar()))
	}
}

func TestCoveredRowsIgnoresOtherColumns(t *testing.T) {
	p := []sixelPlacement{{tile: sixelTile{width: 20, height: 20, cellWidth: 10, cellHeight: 20}, x: 1, y: 0, rows: 1}}
	a := coveredRows("a  side text|timeline one", p)
	b := coveredRows("a  side text|timeline two", p)
	if a != b {
		t.Errorf("timeline text changed the covered region: %q vs %q", a, b)
	}
	if c := coveredRows("axxside text|timeline one", p); c == a {
		t.Error("text under the image did not change the covered region")
	}
}

func TestReceiveRoomAvatarSetsRoomAndMarksChecked(t *testing.T) {
	m := demoModel(t)
	room := m.rooms[0].ID
	m.avatarLoading = "room:" + room
	m.receiveRoomAvatar(roomAvatarMsg{room: room, url: "mxc://x/y"})
	if m.rooms[0].Avatar != "mxc://x/y" || !m.avatarChecked[room] || m.avatarLoading != "" {
		t.Errorf("room %+v checked=%v loading=%q", m.rooms[0], m.avatarChecked[room], m.avatarLoading)
	}
}
