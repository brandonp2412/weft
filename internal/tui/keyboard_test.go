package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"weft/internal/config"
	"weft/internal/store"
)

func TestViKeyboard(t *testing.T) {
	base := demoModel(t)
	settings := config.DefaultSettings()
	settings.KeyboardMode = "vi"
	settings.ShowSidebar = false
	settings.HistoryLimit = 20
	settings.HistoryPageSize = 10
	settings.MouseScrollLines = 7
	m := NewWithSettings(context.Background(), nil, base.db, true, settings)
	if m.viInsert || m.input.Focused() || m.sidebarWidth() != 0 || m.limit != 20 {
		t.Fatal("settings not applied")
	}
	press := func(code rune, text string) {
		updated, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
		m = updated.(Model)
	}
	initial := m.current
	press('j', "j")
	if m.current == initial || m.input.Value() != "" {
		t.Fatal("j did not switch chats")
	}
	updated, _ := m.Update(tea.PasteMsg{Content: "ignored"})
	m = updated.(Model)
	if m.input.Value() != "" {
		t.Fatal("paste reached navigation mode")
	}
	press('i', "i")
	press('x', "x")
	if !m.viInsert || m.input.Value() != "x" {
		t.Fatal("insert mode did not compose")
	}
	press(tea.KeyEscape, "")
	press('j', "j")
	if m.viInsert || m.input.Value() != "x" {
		t.Fatal("escape did not restore navigation")
	}
	m.input.Reset()
	press(':', ":")
	if !m.viInsert || m.input.Value() != "/" {
		t.Fatal("command entry failed")
	}
	press(tea.KeyEscape, "")
	press('/', "/")
	if m.mode != modeSearch {
		t.Fatal("search not opened")
	}
	m.closePrompt()
	if !m.input.Focused() {
		t.Fatal("closing search hid draft cursor")
	}
	m.history()
	if m.limit != 30 {
		t.Fatalf("history limit: %d", m.limit)
	}
}

func TestNormalKeyboardStillComposes(t *testing.T) {
	m := demoModel(t)
	updated, _ := m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if updated.(Model).input.Value() != "j" {
		t.Fatal("normal mode intercepted typing")
	}
}

func viModel(t *testing.T) Model {
	base := demoModel(t)
	settings := config.DefaultSettings()
	settings.KeyboardMode = "vi"
	return NewWithSettings(context.Background(), nil, base.db, true, settings)
}
func viKeys(m Model, keys ...string) Model {
	for _, key := range keys {
		if key == "esc" {
			updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			m = updated.(Model)
			continue
		}
		if len([]rune(key)) == 1 {
			updated, _ := m.Update(tea.KeyPressMsg{Code: []rune(key)[0], Text: key})
			m = updated.(Model)
		} else {
			m.updateVi(key)
		}
	}
	return m
}
func TestViSelectsVisibleMessages(t *testing.T) {
	m := viModel(t)
	m.messages = []store.Message{
		{ID: "above", Body: "Above"},
		{ID: "top", Body: "Top"},
		{ID: "middle", Body: "Middle\nSecond line"},
		{ID: "bottom", Body: "Bottom"},
		{ID: "below", Body: "Below"},
	}
	m.input.SetValue("draft")
	m.height = 19
	m.renderTimeline()
	top := m.spans["top"][0] + 1
	m.scroll = len(m.rendered) - m.timelineHeight() - top
	scroll := m.scroll
	for _, tc := range []struct{ key, id string }{{"H", "top"}, {"M", "middle"}, {"L", "bottom"}} {
		m = viKeys(m, tc.key)
		if m.selected != tc.id || m.scroll != scroll || m.input.Value() != "draft" {
			t.Fatalf("%s: selected %q, scroll %d, draft %q", tc.key, m.selected, m.scroll, m.input.Value())
		}
	}
	m = viKeys(m, "A", "H", "M", "L")
	if m.input.Value() != "draftHML" || m.selected != "bottom" {
		t.Fatalf("insert mode: selected %q, draft %q", m.selected, m.input.Value())
	}
}

func TestViScrollsChatWithUD(t *testing.T) {
	m := viModel(t)
	m.height = 20
	m.rendered = make([]string, 100)
	halfPage := max(1, m.timelineHeight()/2)

	m = viKeys(m, "2", "u")
	if m.scroll != 2*halfPage {
		t.Fatalf("2u scrolled %d lines, want %d", m.scroll, 2*halfPage)
	}
	m = viKeys(m, "d", "d")
	if m.scroll != 0 || m.viPending != "" {
		t.Fatalf("dd left scroll at %d with pending key %q", m.scroll, m.viPending)
	}

	m = viKeys(m, "i", "x", "esc", "x", "u")
	if m.input.Value() != "x" || m.scroll != 0 {
		t.Fatalf("undo after deleting draft: got draft %q and scroll %d", m.input.Value(), m.scroll)
	}
	m = viKeys(m, "A", "u", "d")
	if m.input.Value() != "xud" || m.scroll != 0 {
		t.Fatalf("insert mode: got draft %q and scroll %d", m.input.Value(), m.scroll)
	}
}

func TestViGReturnsToChatBottomBeforeSwitchingRooms(t *testing.T) {
	m := viModel(t)
	m.switchRoom(m.rooms[0].ID)
	room := m.current
	last := m.rooms[len(m.rooms)-1].ID
	if room == last {
		t.Fatal("need multiple rooms")
	}
	m.height = 20
	m.rendered = make([]string, 100)
	m = viKeys(m, "u")
	if m.scroll == 0 {
		t.Fatal("u did not scroll up")
	}
	m = viKeys(m, "G")
	if m.current != room || m.scroll != 0 {
		t.Fatalf("G: room %s, scroll %d", m.current, m.scroll)
	}
	m = viKeys(m, "G")
	if m.current != last {
		t.Fatal("G at bottom did not jump to last chat")
	}
	m.input.SetValue("draft")
	m.viSetPos(0)
	m = viKeys(m, "G")
	if m.viPos() != len("draft") || m.current != last {
		t.Fatal("G did not retain draft navigation")
	}
}

func TestViDraftNavigation(t *testing.T) {
	m := viModel(t)
	m.input.SetValue("first line\nsecond line\n漢字 third")
	m.viSetPos(3)
	room := m.current
	m = viKeys(m, "j")
	if m.input.Line() != 1 || m.viPos() != 14 || m.current != room {
		t.Fatalf("j: line %d pos %d room %s", m.input.Line(), m.viPos(), m.current)
	}
	m = viKeys(m, "k")
	if m.viPos() != 3 {
		t.Fatalf("k pos %d", m.viPos())
	}
	m = viKeys(m, "0", "w")
	if m.viPos() != 6 {
		t.Fatalf("word pos %d", m.viPos())
	}
	m = viKeys(m, "g", "g", "2", "j", "0")
	if m.input.Line() != 2 || m.viPos() != 23 {
		t.Fatalf("counted motion: %d", m.viPos())
	}
	m = viKeys(m, "l")
	if m.viPos() != 24 {
		t.Fatal("unicode motion")
	}
	if m.input.Value() != "first line\nsecond line\n漢字 third" {
		t.Fatal("motions changed draft")
	}
}
func TestViEditing(t *testing.T) {
	for _, tc := range []struct {
		keys   []string
		want   string
		insert bool
	}{
		{[]string{"d", "w"}, "two\nthree", false},
		{[]string{"d", "d"}, "three", false},
		{[]string{"c", "w"}, "two\nthree", true},
		{[]string{"2", "x"}, "e two\nthree", false},
		{[]string{"A"}, "one two\nthree", true},
		{[]string{"o"}, "one two\n\nthree", true},
		{[]string{"O"}, "\none two\nthree", true},
	} {
		t.Run(strings.Join(tc.keys, ""), func(t *testing.T) {
			m := viModel(t)
			m.input.SetValue("one two\nthree")
			m.viSetPos(0)
			m = viKeys(m, tc.keys...)
			if m.input.Value() != tc.want || m.viInsert != tc.insert {
				t.Fatalf("got %q insert %v", m.input.Value(), m.viInsert)
			}
		})
	}
	m := viModel(t)
	m.input.SetValue("one two")
	m.viSetPos(0)
	m = viKeys(m, "d", "w", "u")
	if m.input.Value() != "one two" {
		t.Fatal("undo failed")
	}
	m = viKeys(m, "ctrl+r")
	if m.input.Value() != "two" {
		t.Fatal("redo failed")
	}
	m = viKeys(m, "P")
	if m.input.Value() != "one two" {
		t.Fatal("register paste failed")
	}
}
func TestViRoomNavigationAndDrafts(t *testing.T) {
	m := viModel(t)
	first := m.current
	m = viKeys(m, "j")
	second := m.current
	if second == first {
		t.Fatal("j did not focus next chat")
	}
	m = viKeys(m, "k")
	if m.current != first {
		t.Fatal("k did not focus previous chat")
	}
	m = viKeys(m, "i", "a", "esc")
	m.nextRoom(1)
	m = viKeys(m, "u")
	if m.input.Value() != "" {
		t.Fatal("undo leaked between rooms")
	}
	m.nextRoom(-1)
	if m.input.Value() != "a" {
		t.Fatal("draft lost")
	}
	m = viKeys(m, ":")
	if m.input.Value() != "a" {
		t.Fatal("command entry destroyed draft")
	}
}

func TestViLineRegistersAndChange(t *testing.T) {
	m := viModel(t)
	m.input.SetValue("one\ntwo\nthree")
	m.viSetPos(0)
	m = viKeys(m, "y", "y", "p")
	if m.input.Value() != "one\none\ntwo\nthree" {
		t.Fatalf("line paste: %q", m.input.Value())
	}
	m = viKeys(m, "g", "g", "c", "c")
	if m.input.Value() != "\none\ntwo\nthree" || !m.viInsert {
		t.Fatalf("line change: %q", m.input.Value())
	}
	m = viKeys(m, "esc", "u")
	if m.input.Value() != "one\none\ntwo\nthree" {
		t.Fatal("undo line change")
	}
}

func TestViWrappedDraft(t *testing.T) {
	m := viModel(t)
	m.input.SetWidth(12)
	m.input.SetValue("a long draft that wraps over several display lines\nlast")
	m.viSetPos(2)
	before := m.viPos()
	room := m.current
	m = viKeys(m, "j")
	if m.viPos() <= before || m.current != room {
		t.Fatal("j did not move in wrapped draft")
	}
	m = viKeys(m, "k")
	if m.viPos() != before {
		t.Fatalf("wrapped k: %d", m.viPos())
	}
}

func TestViEnterStartsInsert(t *testing.T) {
	m := viModel(t)
	m.input.SetValue("draft")
	m.viSetPos(2)
	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	m = updated.(Model)
	if !m.viInsert || !m.input.Focused() || m.input.Value() != "draft" || m.viPos() != 2 {
		t.Fatal("Enter did not enter insert mode at the cursor")
	}
}

func TestViZZQuits(t *testing.T) {
	m := viModel(t)
	press := func(code rune, text string) tea.Cmd {
		updated, cmd := m.Update(tea.KeyPressMsg{Code: code, Text: text})
		m = updated.(Model)
		return cmd
	}
	if cmd := press('Z', "Z"); cmd != nil {
		t.Fatal("single Z quit")
	}
	cmd := press('Z', "Z")
	if cmd == nil {
		t.Fatal("ZZ did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatal("ZZ did not return QuitMsg")
	}
	m = viModel(t)
	press('Z', "Z")
	press(tea.KeyEscape, "")
	if cmd := press('Z', "Z"); cmd != nil {
		t.Fatal("Escape did not cancel pending Z")
	}
	m = viModel(t)
	press('i', "i")
	press('Z', "Z")
	press('Z', "Z")
	if m.input.Value() != "ZZ" {
		t.Fatal("ZZ intercepted insert mode typing")
	}
}

func TestViQuitConfirmation(t *testing.T) {
	for _, cancel := range []string{"n", "N", "esc"} {
		t.Run(cancel, func(t *testing.T) {
			m := viModel(t)
			m.input.SetValue("draft")
			m.viSetPos(2)
			m = viKeys(m, "q")
			if m.mode != modeQuit || !strings.Contains(m.modalView(), "(y/n)") {
				t.Fatal("q did not open exit confirmation")
			}
			m = viKeys(m, "x")
			if m.mode != modeQuit {
				t.Fatal("unrelated key dismissed confirmation")
			}
			m = viKeys(m, cancel)
			if m.mode != modeNone || m.viInsert || m.input.Value() != "draft" || m.viPos() != 2 || !m.input.Focused() {
				t.Fatal("cancel did not restore draft in normal mode")
			}
		})
	}
	for _, yes := range []string{"y", "Y"} {
		m := viKeys(viModel(t), "q")
		_, cmd := m.Update(tea.KeyPressMsg{Code: []rune(yes)[0], Text: yes})
		if cmd == nil {
			t.Fatal("confirmation did not quit")
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatal("confirmation did not return QuitMsg")
		}
	}
	m := viKeys(viModel(t), "q", "n")
	if m.input.Focused() {
		t.Fatal("cancel focused empty normal-mode draft")
	}
	m = viKeys(m, "i", "q")
	if m.mode != modeNone || m.input.Value() != "q" {
		t.Fatal("q intercepted insert mode typing")
	}
	normal := demoModel(t)
	updated, _ := normal.Update(tea.KeyPressMsg{Code: 'q', Text: "q"})
	if updated.(Model).mode != modeNone || updated.(Model).input.Value() != "q" {
		t.Fatal("q intercepted normal keyboard typing")
	}
}

func TestTabNextUnreadRoom(t *testing.T) {
	for _, mode := range []string{"normal", "vi", "vi-insert"} {
		t.Run(mode, func(t *testing.T) {
			m := demoModel(t)
			if mode != "normal" {
				m.settings.KeyboardMode = "vi"
				m.viInsert = mode == "vi-insert"
			}
			press := func() {
				updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
				m = updated.(Model)
			}
			studio, matrix, garden := "!studio:weft.local", "!matrix:weft.local", "!garden:weft.local"
			m.switchRoom(studio)
			m.input.SetValue("unfinished draft")
			press()
			if m.current != matrix || m.input.Value() != "" {
				t.Fatal("Tab did not open next unread chat")
			}
			press()
			if m.current != studio || m.input.Value() != "unfinished draft" {
				t.Fatal("Tab did not wrap past read chats or restore draft")
			}
			if err := m.db.RoomField(matrix, "unread", 0); err != nil {
				t.Fatal(err)
			}
			m.reload()
			press()
			if m.current != studio {
				t.Fatal("Tab should not change room when only current room is unread")
			}
			m.switchRoom(garden)
			press()
			if m.current != studio {
				t.Fatal("Tab should wrap from a read room to the first unread room")
			}
			if err := m.db.RoomField(studio, "unread", 0); err != nil {
				t.Fatal(err)
			}
			m.reload()
			rooms := m.rooms
			m.switchRoom(rooms[0].ID)
			for i := 1; i <= len(rooms); i++ {
				room := rooms[i%len(rooms)]
				press()
				if m.current != room.ID {
					t.Fatalf("Tab with all rooms read opened %q, want %q", m.current, room.ID)
				}
			}
			previous := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
			for i := len(rooms) - 1; i >= 0; i-- {
				updated, _ := m.Update(previous)
				m = updated.(Model)
				if m.current != rooms[i].ID {
					t.Fatalf("Shift+Tab with all rooms read opened %q, want %q", m.current, rooms[i].ID)
				}
			}
			unread := rooms[len(rooms)-2].ID
			if err := m.db.RoomField(unread, "unread", 1); err != nil {
				t.Fatal(err)
			}
			m.reload()
			updated, _ := m.Update(previous)
			if got := updated.(Model).current; got != unread {
				t.Fatalf("Shift+Tab opened %q, want unread room %q", got, unread)
			}
		})
	}
}

func TestTabPreservesCommandCompletion(t *testing.T) {
	for _, vi := range []bool{false, true} {
		m := demoModel(t)
		if vi {
			m.settings.KeyboardMode = "vi"
			m.viInsert = true
		}
		m.input.SetValue("/re")
		want := "/" + m.commandMatches()[0] + " "
		room := m.current
		updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		m = updated.(Model)
		if m.current != room || m.input.Value() != want {
			t.Fatal("Tab did not complete slash command")
		}
	}
}
