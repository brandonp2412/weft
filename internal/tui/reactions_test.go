package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"weft/internal/store"
)

func TestHoverReactionNamesSenders(t *testing.T) {
	for _, width := range []int{100, 40} {
		m := demoModel(t)
		m.width = width
		m.messages = []store.Message{{ID: "m", RoomID: m.current, Sender: "@alex:weft.local", Body: "hi", Reactions: store.Reactions{
			{Key: "👍", Senders: []string{"@you:weft.local"}},
			{Key: "🧶", Senders: []string{"@alex:weft.local", "@sam:weft.local"}},
		}}}
		m.renderTimeline()
		start, _ := m.visibleTimeline()
		y := -1
		for row := range m.timelineReactions {
			y = timelineTop + row - start
		}
		x := m.sidebarWidth() + len(reactionIndent)
		hover := func(x, y int) string {
			updated, _ := m.Update(tea.MouseMotionMsg{X: x, Y: y})
			m = updated.(Model)
			return ansi.Strip(m.View().Content)
		}
		if got := hover(x, y); !strings.Contains(got, "👍 You") {
			t.Fatalf("width %d: first reaction not named:\n%s", width, got)
		}
		second := x + ansi.StringWidth("👍 1") + 2
		want := "🧶 " + m.reactorNames(m.messages[0].Reactions[1].Senders)
		if got := hover(second, y); !strings.Contains(got, want) || strings.Contains(got, "👍 You") {
			t.Fatalf("width %d: second reaction not named %q:\n%s", width, want, got)
		}
		if got := hover(second, y-1); strings.Contains(got, want) {
			t.Fatalf("width %d: names stayed after the pointer left:\n%s", width, got)
		}
	}
}
