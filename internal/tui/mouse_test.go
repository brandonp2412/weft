package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"weft/internal/store"
)

func TestSidebarClickSwitchesRoomAndPreservesDraft(t *testing.T) {
	m := demoModel(t)
	m.current = m.rooms[1].ID
	previous := m.current
	target := m.rooms[0].ID
	m.input.SetValue("unfinished message")
	m.drafts[target] = "target draft"
	m.scroll = 5
	updated, _ := m.Update(tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft})
	m = updated.(Model)
	if m.current != target || m.scroll != 0 || m.input.Value() != "target draft" || m.drafts[previous] != "unfinished message" {
		t.Fatalf("sidebar click did not switch room with drafts preserved: current=%q scroll=%d draft=%q", m.current, m.scroll, m.input.Value())
	}
}

func TestSidebarClickUsesVisibleRoomRange(t *testing.T) {
	m := demoModel(t)
	m.height = 14
	// Repeat room entries to exercise the sidebar viewport with a long list.
	rooms := append(m.rooms[:len(m.rooms):len(m.rooms)], m.rooms...)
	m.rooms = rooms
	m.current = rooms[len(rooms)-1].ID
	start, _ := m.sidebarRoomRange()
	if start == 0 {
		t.Fatal("test needs a scrolled sidebar")
	}
	target := rooms[start].ID
	updated, _ := m.Update(tea.MouseClickMsg{X: 3, Y: 4, Button: tea.MouseLeft})
	if updated.(Model).current != target {
		t.Fatal("click did not select the visible first room")
	}
}

func TestSidebarClickIgnoresOtherAreas(t *testing.T) {
	for _, tc := range []struct {
		name   string
		x, y   int
		button tea.MouseButton
		mode   mode
		hidden bool
	}{
		{"header", 3, 3, tea.MouseLeft, modeNone, false},
		{"border", 24, 4, tea.MouseLeft, modeNone, false},
		{"timeline", 35, 4, tea.MouseLeft, modeNone, false},
		{"footer", 3, 29, tea.MouseLeft, modeNone, false},
		{"right click", 3, 4, tea.MouseRight, modeNone, false},
		{"modal", 3, 4, tea.MouseLeft, modeRooms, false},
		{"hidden sidebar", 3, 4, tea.MouseLeft, modeNone, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := demoModel(t)
			m.current = m.rooms[1].ID
			m.mode = tc.mode
			m.settings.ShowSidebar = !tc.hidden
			updated, _ := m.Update(tea.MouseClickMsg{X: tc.x, Y: tc.y, Button: tc.button})
			if updated.(Model).current != m.current {
				t.Fatal("click unexpectedly switched rooms")
			}
		})
	}
}

func TestClippedMessageCopyButton(t *testing.T) {
	for _, sidebar := range []bool{false, true} {
		t.Run(fmt.Sprintf("sidebar=%t", sidebar), func(t *testing.T) {
			m := demoModel(t)
			m.settings.ShowSidebar = sidebar
			body := "{\n" + strings.Repeat("\t\"key\": \"value\",\n", 30) + "\t\"end\": true\n}"
			m.messages = []store.Message{
				{ID: "large", Body: body, Sender: "@someone:weft.local"},
				{ID: "short", Body: "A short message", Sender: "@someone:weft.local"},
			}
			m.renderTimeline()
			m.scroll = 1
			if len(m.timelineCopy) != 1 || strings.Contains(m.View().Content, `"end": true`) {
				t.Fatal("expected one copy button and a clipped body")
			}
			start, end := m.visibleTimeline()
			for row, original := range m.timelineCopy {
				if original != body || row < start || row >= end {
					t.Fatal("copy button does not point to the visible original message")
				}
				click := tea.MouseClickMsg{X: m.sidebarWidth() + copyMessageColumn, Y: timelineTop + row - start, Button: tea.MouseLeft}
				if _, cmd := m.Update(click); cmd == nil {
					t.Fatal("copy button did not start a clipboard write")
				}
				click.X += len(copyMessageButton)
				if _, cmd := m.Update(click); cmd != nil {
					t.Fatal("click outside the button started a command")
				}
			}
		})
	}
}
