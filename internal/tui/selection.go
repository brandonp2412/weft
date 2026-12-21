package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// textSelection is a mouse selection over the timeline. Points are rows of
// m.rendered and cell columns of the main area, so scrolling keeps the
// highlight on the same text.
type textSelection struct {
	anchor, head [2]int // row, column
	dragging     bool   // the left button is still down
	moved        bool   // the pointer left the cell it was pressed on
}

// ordered returns the selection's first and last points in reading order.
func (s textSelection) ordered() ([2]int, [2]int) {
	a, b := s.anchor, s.head
	if b[0] < a[0] || (b[0] == a[0] && b[1] < a[1]) {
		a, b = b, a
	}
	return a, b
}

// span returns the cell columns [from, to) selected on a rendered row.
func (s textSelection) span(row, width int) (int, int, bool) {
	a, b := s.ordered()
	if row < a[0] || row > b[0] {
		return 0, 0, false
	}
	from, to := 0, width
	if row == a[0] {
		from = a[1]
	}
	if row == b[0] {
		to = b[1] + 1
	}
	from, to = max(0, min(from, width)), max(0, min(to, width))
	return from, to, to > from
}

// timelinePoint maps a screen cell to a rendered row and column, clamped to
// the visible timeline. ok is false when the cell is outside the timeline.
func (m Model) timelinePoint(x, y int, clamp bool) ([2]int, bool) {
	start, end := m.visibleTimeline()
	column, row := x-m.sidebarWidth(), start+y-timelineTop
	inside := column >= 0 && column < m.mainWidth() && row >= start && row < end
	if !inside && !clamp {
		return [2]int{}, false
	}
	if end <= start {
		return [2]int{}, false
	}
	return [2]int{min(max(row, start), end-1), min(max(column, 0), m.mainWidth()-1)}, true
}

// selectedText returns the selection as plain text, one line per row.
func (m Model) selectedText() string {
	if m.selection == nil {
		return ""
	}
	a, b := m.selection.ordered()
	w := m.mainWidth()
	var lines []string
	for row := a[0]; row <= b[0] && row < len(m.rendered); row++ {
		from, to, ok := m.selection.span(row, w)
		if !ok {
			lines = append(lines, "")
			continue
		}
		lines = append(lines, strings.TrimRight(ansi.Strip(ansi.Cut(m.rendered[row], from, to)), " "))
	}
	return strings.Join(lines, "\n")
}

var selectionStyle = lipgloss.NewStyle().Foreground(bg).Background(teal)

// highlightSelection paints the selected cells of a fitted timeline row.
func (m Model) highlightSelection(line string, row, width int) string {
	if m.selection == nil || !m.selection.moved {
		return line
	}
	from, to, ok := m.selection.span(row, width)
	if !ok {
		return line
	}
	return ansi.Cut(line, 0, from) + selectionStyle.Render(ansi.Strip(ansi.Cut(line, from, to))) + ansi.Cut(line, to, width)
}

// pressSelection starts a selection when the left button goes down in the
// timeline. A press elsewhere drops any old selection.
func (m *Model) pressSelection(x, y int) {
	m.selection = nil
	if point, ok := m.timelinePoint(x, y, false); ok {
		m.selection = &textSelection{anchor: point, head: point, dragging: true}
	}
}

// dragSelection extends the selection while the left button is held.
func (m *Model) dragSelection(x, y int) bool {
	if m.selection == nil || !m.selection.dragging {
		return false
	}
	if point, ok := m.timelinePoint(x, y, true); ok && point != m.selection.head {
		m.selection.head = point
		m.selection.moved = true
	}
	return true
}

// releaseSelection ends a drag and copies what it covered.
func (m *Model) releaseSelection() tea.Cmd {
	if m.selection == nil || !m.selection.dragging {
		return nil
	}
	m.selection.dragging = false
	if !m.selection.moved {
		m.selection = nil
		return nil
	}
	text := m.selectedText()
	if strings.TrimSpace(text) == "" {
		m.selection = nil
		return nil
	}
	lines := strings.Count(text, "\n") + 1
	return copySelection(m.ctx, text, lines)
}

type selectionCopiedMsg struct {
	lines int
	err   error
}

func copySelection(ctx context.Context, text string, lines int) tea.Cmd {
	write := copyMessage(ctx, text)
	return func() tea.Msg {
		result := write().(copyMessageResult)
		if result.err != nil {
			return selectionCopiedMsg{err: fmt.Errorf("could not copy selection: %w", result.err)}
		}
		return selectionCopiedMsg{lines: lines}
	}
}

type toastExpiredMsg uint64

const toastDuration = 2 * time.Second

// showToast puts a short note over the bottom right of the timeline.
func (m *Model) showToast(text string) tea.Cmd {
	m.toastID++
	m.toast = text
	id := m.toastID
	return tea.Tick(toastDuration, func(time.Time) tea.Msg { return toastExpiredMsg(id) })
}

func copiedToast(lines int) string {
	if lines == 1 {
		return "Copied 1 line to clipboard"
	}
	return fmt.Sprintf("Copied %d lines to clipboard", lines)
}

var toastStyle = lipgloss.NewStyle().Foreground(bg).Background(teal).Bold(true)

// overlayToast draws the toast onto the end of a fitted row.
func overlayToast(line, toast string, width int) string {
	label := toastStyle.Render(" ✓ " + toast + " ")
	labelWidth := ansi.StringWidth(label)
	left := width - labelWidth - 2
	if left < 0 {
		return line
	}
	return ansi.Cut(line, 0, left) + label + ansi.Cut(line, left+labelWidth, width)
}
