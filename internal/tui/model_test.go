package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"maunium.net/go/mautrix"
	"weft/internal/matrix"
	"weft/internal/store"
)

func demoModel(t *testing.T) Model {
	t.Helper()
	db, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { db.Close() })
	if e = SeedDemo(db); e != nil {
		t.Fatal(e)
	}
	return New(context.Background(), nil, db, true)
}
func TestOpeningThreadSchedulesReadReceipt(t *testing.T) {
	m := demoModel(t)
	m.demo = false
	m.backend = &matrix.Backend{Client: &mautrix.Client{UserID: "@you:weft.local"}}
	m.switchRoom("!studio:weft.local")

	if cmd := m.command("/thread $demo-1"); cmd == nil || m.lastRead[m.current] != "$demo-1" {
		t.Fatal("opening a thread should schedule a read receipt for its latest event")
	}
}

func TestNoticeKindMarkedApart(t *testing.T) {
	m := demoModel(t)
	m.demo = false
	m.backend = &matrix.Backend{Client: &mautrix.Client{UserID: "@brandon:matrix.presley.nz"}}
	now := time.Now().UnixMilli()
	sender := "@brandon:matrix.presley.nz"
	m.messages = []store.Message{
		{ID: "typed", RoomID: "!ctrl", Sender: sender, Body: "floor bob marley 100", Kind: "m.text", TS: now - 2000},
		{ID: "notice", RoomID: "!ctrl", Sender: sender, Body: "Large Bob Marley canvas portrait: floor $100 (listed at $150).", Kind: "m.notice", TS: now},
	}
	m.renderTimeline()
	got := ansi.Strip(strings.Join(m.rendered, "\n"))
	if !strings.Contains(got, noticeMarker+"Large Bob Marley") {
		t.Fatalf("notice body not marked apart from typed text: %q", got)
	}
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, "floor bob marley 100") && strings.Contains(line, noticeMarker) {
			t.Fatalf("typed message picked up the notice marker: %q", line)
		}
	}
}

func TestMessageContinuationIndent(t *testing.T) {
	rows := renderMessageBody("abcdefgh ijkl\nnext line", 12)
	got := ansi.Strip(strings.Join(rows, "\n"))
	want := "    abcdefgh\n  ijkl\n    next\n  line"
	if got != want {
		t.Fatalf("message rows = %q, want %q", got, want)
	}
}

func TestGroupedMessageUsesFullWidth(t *testing.T) {
	for _, width := range []int{36, 80, 120} {
		m := demoModel(t)
		m.width, m.height = width, 40
		m.settings.QueuedIndicatorDelayMS = 0
		m.settings.ShowSendingIndicators = true
		now := time.Now().UnixMilli()
		body := strings.Repeat("x", m.mainWidth()-6)
		m.messages = []store.Message{
			{ID: "first", Sender: m.userID(), Body: body, TS: now},
			{ID: "second", Sender: m.userID(), Body: body, TS: now},
		}
		m.selected = "second"
		m.renderTimeline()
		span := m.spans["second"]
		want := "▎   " + body
		if got := ansi.Strip(m.rendered[span[0]]); got != want || span[1]-span[0] != 2 {
			t.Fatalf("width %d: premature wrapping: %q, span %v", width, got, span)
		}
		for _, state := range []struct {
			pending     bool
			err, marker string
		}{
			{true, "", "…"}, {true, "offline", "!"}, {false, "", " "},
		} {
			m.messages[1].Pending, m.messages[1].Error = state.pending, state.err
			m.renderTimeline()
			if m.spans["second"] != span {
				t.Fatal("delivery state moved message")
			}
			if got := ansi.Strip(m.rendered[span[0]]); got != "▎ "+state.marker+" "+body {
				t.Fatalf("width %d: body or marker changed: %q", width, got)
			}
		}
	}
}

func TestQuoteRespectsMessageWidth(t *testing.T) {
	for _, row := range renderMessageBody("> "+strings.Repeat("漢", 30), 20) {
		if ansi.StringWidth(row) > 20 {
			t.Fatalf("quote overflow: %q", ansi.Strip(row))
		}
	}
}

func TestLayoutFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{36, 14}, {60, 20}, {80, 24}, {120, 40}, {180, 50}} {
		for _, mode := range []mode{modeNone, modeHelp, modeRooms, modeDetails, modeRecover, modeSearchResults} {
			m := demoModel(t)
			updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			m = updated.(Model)
			m.mode = mode
			m.details = strings.Repeat("Long details and Unicode 🌿 🧶 漢字\n", 100)
			view := m.View().Content
			lines := strings.Split(view, "\n")
			if len(lines) > size[1] {
				t.Errorf("%v mode %q: height %d exceeds %d", size, mode, len(lines), size[1])
			}
			if mode == modeNone {
				footer := ansi.Strip(lines[len(lines)-1])
				if len(lines) != size[1] || !strings.Contains(footer, "●") {
					t.Errorf("%v: connection footer must occupy the final terminal row, got %q", size, footer)
				}
				if m.sidebarWidth() > 0 && !strings.Contains(footer, "Find room") {
					t.Errorf("%v: room shortcut must occupy the final terminal row, got %q", size, footer)
				}
			}
			for i, l := range lines {
				if w := ansi.StringWidth(l); w > size[0] {
					t.Errorf("%v mode %q line %d: width %d exceeds %d: %q", size, mode, i, w, size[0], ansi.Strip(l))
				}
			}
		}
	}
}
func TestSecretPasteDoesNotReachComposer(t *testing.T) {
	m := demoModel(t)
	m.input.SetValue("draft")
	m.openPrompt(modeRecover)
	updated, _ := m.Update(tea.PasteMsg{Content: "super secret recovery key"})
	m = updated.(Model)
	if m.input.Value() != "draft" {
		t.Fatal("secret paste reached the composer")
	}
	if m.prompt.Value() != "super secret recovery key" {
		t.Fatal("secret paste was lost")
	}
	if strings.Contains(m.View().Content, "super secret") {
		t.Fatal("secret visible in UI")
	}
	m.closePrompt()
	if m.prompt.Value() != "" {
		t.Fatal("secret retained after closing prompt")
	}
}
func TestTerminalControlSequencesAreNotRendered(t *testing.T) {
	m := demoModel(t)
	evil := "text\x1b]52;c;YXR0YWNr\x07\x1b[31m\x1b[2J"
	msg := store.Message{ID: "$evil", RoomID: m.current, Sender: "@evil:x", Body: evil, TS: 9999999999999, Kind: "m.text"}
	if e := m.db.SaveMessage(msg, false); e != nil {
		t.Fatal(e)
	}
	_ = m.db.SetMember(m.current, msg.Sender, evil)
	m.reload()
	view := m.View().Content
	for _, sequence := range []string{"\x1b]52", "\x1b[31m", "\x1b[2J"} {
		if strings.Contains(view, sequence) {
			t.Fatalf("untrusted terminal sequence rendered: %q", sequence)
		}
	}
}
func TestRoomDraftsAndHistoryAnchor(t *testing.T) {
	m := demoModel(t)
	room := m.current
	m.input.SetValue("unfinished")
	m.nextRoom(1)
	if m.input.Value() != "" {
		t.Fatal("draft leaked across rooms")
	}
	m.switchRoom(room)
	if m.input.Value() != "unfinished" {
		t.Fatal("draft lost")
	}
	m.scroll = 5
	m.clampScroll()
	oldTop := len(m.rendered) - m.timelineHeight() - m.scroll
	oldLines := append([]string(nil), m.rendered...)
	_ = m.db.SaveMessage(store.Message{ID: "$new", RoomID: room, Sender: m.userID(), Body: "new message", Kind: "m.text", TS: 9999999999999}, false)
	m.reload()
	newTop := len(m.rendered) - m.timelineHeight() - m.scroll
	if oldTop >= 0 && newTop >= 0 && oldLines[oldTop] != m.rendered[newTop] {
		t.Fatal("incoming message moved the scrolled viewport")
	}
}
func TestHelpScrollsAndQueuedTargetsRejected(t *testing.T) {
	m := demoModel(t)
	m.mode = modeHelp
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
	m = updated.(Model)
	if m.promptIndex == 0 {
		t.Fatal("help did not scroll")
	}
	m.messages[0].Pending = true
	if _, e := m.target("#1"); e == nil {
		t.Fatal("queued message accepted as server event target")
	}
}

func TestLeavingRoomSelectsRemainingConversation(t *testing.T) {
	m := demoModel(t)
	left := m.current
	if e := m.db.RoomField(left, "membership", "leave"); e != nil {
		t.Fatal(e)
	}
	m.reload()
	if m.current == left || m.current == "" {
		t.Fatal("left room remained selected")
	}
	m.nextRoom(1)
	saved := m.current
	restarted := New(context.Background(), nil, m.db, true)
	if restarted.current != saved {
		t.Fatal("selected conversation not restored")
	}
}

func TestMessageTimeFormat(t *testing.T) {
	m := demoModel(t)
	for _, tc := range []struct{ format, want string }{
		{"24h", "00:05"}, {"12h", "12:05 AM"},
	} {
		m.settings.TimeFormat = tc.format
		m.messages = []store.Message{{ID: "$clock", Sender: "@clock:test", Body: "hello", TS: time.Date(2026, 11, 24, 0, 5, 0, 0, time.Local).UnixMilli()}}
		m.renderTimeline()
		timeline := ansi.Strip(strings.Join(m.rendered, "\n"))
		if !strings.Contains(timeline, "@clock:test  "+tc.want) || strings.Contains(timeline, "#1") {
			t.Fatalf("%s timeline: %s", tc.format, timeline)
		}
		m.mode = modeSearchResults
		m.search = m.messages
		if view := ansi.Strip(m.modalView()); !strings.Contains(view, "Nov 24 "+tc.want) {
			t.Fatalf("%s search: %s", tc.format, view)
		}
	}
}

func TestRoomPickerStaysStationaryWhileTyping(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {120, 40}} {
		m := demoModel(t)
		updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = updated.(Model)
		m.openPrompt(modeRooms)
		row := func() int {
			for i, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
				if strings.Contains(line, "Switch conversation") {
					return i
				}
			}
			t.Fatal("missing picker title")
			return -1
		}
		initial := row()
		for _, query := range []string{m.rooms[0].Title(), "no matching conversation", strings.Repeat("long query ", 30), ""} {
			m.prompt.SetValue(query)
			m.prompt.CursorEnd()
			if got := row(); got != initial {
				t.Fatalf("%v query %q: picker moved from row %d to %d", size, query, initial, got)
			}
			for _, line := range strings.Split(m.View().Content, "\n") {
				if ansi.StringWidth(line) > size[0] {
					t.Fatal("long query overflowed terminal")
				}
			}
		}
	}
}

func TestRoomPickerSelectionTracksQueryChanges(t *testing.T) {
	m := demoModel(t)
	m.openPrompt(modeRooms)
	press := func(code rune) {
		updated, _ := m.Update(tea.KeyPressMsg{Code: code})
		m = updated.(Model)
	}
	for range len(m.rooms) + 5 {
		press(tea.KeyDown)
	}
	if m.promptIndex != len(m.rooms)-1 {
		t.Fatal("selection moved beyond results")
	}
	press(tea.KeyLeft)
	if m.promptIndex != len(m.rooms)-1 {
		t.Fatal("cursor movement reset selection")
	}
	updated, _ := m.Update(tea.PasteMsg{Content: m.rooms[0].Title()})
	m = updated.(Model)
	if m.promptIndex != 0 {
		t.Fatal("pasted query did not reset selection")
	}
}

func TestTabCyclesModalOptions(t *testing.T) {
	for _, mode := range []mode{modeRooms, modeSearchResults} {
		t.Run(string(mode), func(t *testing.T) {
			m := demoModel(t)
			m.openPrompt(mode)
			m.search = []store.Message{{ID: "$first"}, {ID: "$second"}}
			count := len(m.search)
			if mode == modeRooms {
				count = len(m.filteredRooms())
			}
			for _, step := range []struct {
				shift bool
				want  int
			}{
				{false, 1},
				{true, 0},
				{true, count - 1},
				{false, 0},
			} {
				key := tea.KeyPressMsg{Code: tea.KeyTab}
				if step.shift {
					key.Mod = tea.ModShift
				}
				updated, _ := m.Update(key)
				m = updated.(Model)
				if m.mode != mode || m.promptIndex != step.want || m.prompt.Value() != "" {
					t.Fatalf("%s selected index %d, want %d with modal open and query unchanged", key.String(), m.promptIndex, step.want)
				}
			}
		})
	}
}

func TestTimelineGroupsConsecutiveMessagesBySender(t *testing.T) {
	m := demoModel(t)
	day := time.Date(2026, 11, 24, 12, 0, 0, 0, time.Local)
	m.messages = []store.Message{
		{ID: "1", Sender: "@alice:test", Body: "first", TS: day.UnixMilli()},
		{ID: "2", Sender: "@alice:test", Body: "second", TS: day.UnixMilli()},
		{ID: "3", Sender: "@bob:test", Body: "third", TS: day.UnixMilli()},
		{ID: "4", Sender: "@alice:test", Body: "fourth", TS: day.UnixMilli()},
		{ID: "5", Sender: "@alice:test", Body: "fifth", TS: day.AddDate(0, 0, 1).UnixMilli()},
	}
	m.selected = "2"
	m.renderTimeline()
	timeline := ansi.Strip(strings.Join(m.rendered, "\n"))
	if !strings.Contains(timeline, "    first\n▎   second\n\n  @bob:test") {
		t.Fatalf("consecutive messages should share a heading and retain selection:\n%s", timeline)
	}
	if strings.Count(timeline, "@alice:test") != 3 {
		t.Fatalf("sender should have a heading after a sender or date change:\n%s", timeline)
	}
}
