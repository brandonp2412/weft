package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"weft/internal/store"
)

func selectionModel(t *testing.T) Model {
	t.Helper()
	m := demoModel(t)
	m.settings.ShowSidebar = false
	m.messages = []store.Message{
		{ID: "one", Body: "first line of text", Sender: "@someone:weft.local"},
		{ID: "two", Body: "second message here", Sender: "@someone:weft.local"},
	}
	m.renderTimeline()
	return m
}

// rowOf finds the screen row showing text in the timeline.
func rowOf(t *testing.T, m Model, text string) (int, int) {
	t.Helper()
	start, end := m.visibleTimeline()
	for row := start; row < end; row++ {
		plain := stripped(m.rendered[row])
		if i := strings.Index(plain, text); i >= 0 {
			return timelineTop + row - start, i
		}
	}
	t.Fatalf("%q not in the visible timeline", text)
	return 0, 0
}

func stripped(s string) string { return strings.TrimRight(ansi.Strip(s), " ") }

func TestDragSelectsAndCopiesLines(t *testing.T) {
	m := selectionModel(t)
	y1, x1 := rowOf(t, m, "first")
	y2, x2 := rowOf(t, m, "second")
	updated, _ := m.Update(tea.MouseClickMsg{X: x1, Y: y1, Button: tea.MouseLeft})
	updated, _ = updated.(Model).Update(tea.MouseMotionMsg{X: x2 + len("second") - 1, Y: y2, Button: tea.MouseLeft})
	m = updated.(Model)
	text := m.selectedText()
	if !strings.HasPrefix(text, "first line of text") || !strings.HasSuffix(text, "second") {
		t.Fatalf("unexpected selection %q", text)
	}
	if !strings.Contains(m.View().Content, "\x1b[") {
		t.Fatal("view did not render")
	}
	updated, cmd := m.Update(tea.MouseReleaseMsg{X: x2, Y: y2, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("release did not start a clipboard write")
	}
	m = updated.(Model)
	lines := strings.Count(text, "\n") + 1
	updated, cmd = m.Update(selectionCopiedMsg{lines: lines})
	m = updated.(Model)
	if cmd == nil || m.toast != copiedToast(lines) || !strings.Contains(m.View().Content, "Copied") {
		t.Fatalf("expected a toast, got %q", m.toast)
	}
	updated, _ = m.Update(toastExpiredMsg(m.toastID))
	m = updated.(Model)
	if m.toast != "" || m.selection != nil {
		t.Fatal("toast expiry did not clear the toast and highlight")
	}
}

func TestClickWithoutDragDoesNotCopy(t *testing.T) {
	m := selectionModel(t)
	y, x := rowOf(t, m, "first")
	updated, _ := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	updated, cmd := updated.(Model).Update(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	if cmd != nil || updated.(Model).selection != nil {
		t.Fatal("a plain click started a copy")
	}
}

func TestCopiedToastWording(t *testing.T) {
	if copiedToast(1) != "Copied 1 line to clipboard" || copiedToast(3) != "Copied 3 lines to clipboard" {
		t.Fatal("toast wording is wrong")
	}
}
