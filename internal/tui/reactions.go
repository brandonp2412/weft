package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"

	"weft/internal/store"
)

const reactionIndent = "    "

// reactionHover is the reaction under the mouse pointer.
type reactionHover struct{ eventID, key string }

func (m Model) reactionRow(msg store.Message, width int) string {
	labels := make([]string, len(msg.Reactions))
	who := ""
	for i, r := range msg.Reactions {
		labels[i] = oneLine(r.Label())
		if m.hover == (reactionHover{msg.ID, r.Key}) {
			who = oneLine(r.Key) + " " + m.reactorNames(r.Senders)
		}
	}
	row := reactionIndent + strings.Join(labels, "  ")
	if who == "" {
		return accentStyle.Render(clip(row, width))
	}
	// Names go after the chips so those stay put under the pointer. A row too
	// narrow for both shows only the names.
	if ansi.StringWidth(row)+3+ansi.StringWidth(who) <= width {
		return accentStyle.Render(row) + dimStyle.Render(" · ") + bodyStyle.Render(who)
	}
	return bodyStyle.Render(clip(reactionIndent+who, width))
}

func (m Model) reactorNames(senders []string) string {
	names := make([]string, len(senders))
	for i, sender := range senders {
		if sender == m.userID() {
			names[i] = "You"
		} else {
			names[i] = oneLine(m.db.MemberName(m.current, sender))
		}
	}
	return strings.Join(names, ", ")
}

// reactionAt finds the reaction chip drawn at a screen position.
func (m Model) reactionAt(x, y int) reactionHover {
	if m.mode != modeNone || m.fullscreenImage != nil || m.width < 36 || m.height < 14 {
		return reactionHover{}
	}
	start, end := m.visibleTimeline()
	row := start + y - timelineTop
	id, ok := m.timelineReactions[row]
	if !ok || row < start || row >= end {
		return reactionHover{}
	}
	column := x - m.sidebarWidth() - len(reactionIndent)
	for _, msg := range m.messages {
		if msg.ID != id {
			continue
		}
		left := 0
		for _, r := range msg.Reactions {
			right := left + ansi.StringWidth(oneLine(r.Label()))
			if column >= left && column < right {
				return reactionHover{id, r.Key}
			}
			left = right + 2
		}
	}
	return reactionHover{}
}

func (m *Model) hoverAt(x, y int) {
	if hover := m.reactionAt(x, y); hover != m.hover {
		m.hover = hover
		m.renderTimeline()
	}
}
