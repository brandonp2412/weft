package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// updateKeys routes a key press through the phases below. The first handler
// that claims the key wins; unclaimed keys fall through to the prompt and
// composer forwarding in update. A phase that declines a key may still have
// mutated the model (e.g. clearing a pending vi operator), so its model is
// carried forward even when it does not claim the key.
func (m Model) updateKeys(v tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := v.String()
	adopt := func(next tea.Model) {
		if nm, ok := next.(Model); ok {
			m = nm
		}
	}
	mdl, cmd, handled := m.updateGlobalKeys(key, v)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	mdl, cmd, handled = m.updateAttachmentKeys(key)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	// Command completion takes precedence over room navigation.
	matches := m.completions()
	mdl, cmd, handled = m.updateCompletionNav(key, matches)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	mdl, cmd, handled = m.updateViKeys(key, v)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	mdl, cmd, handled = m.updateCompletionSelect(key, matches)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	mdl, cmd, handled = m.updateChatKeys(key)
	if handled {
		return mdl, cmd, true
	}
	adopt(mdl)
	if m.settings.TypingNotifications && !m.demo && m.current != "" && time.Since(m.lastTyping) > 5*time.Second && len(v.Text) > 0 {
		m.lastTyping = time.Now()
		room := m.current
		go func() {
			ctx, cancel := context.WithTimeout(m.ctx, 3*time.Second)
			defer cancel()
			_, _ = m.backend.Client.UserTyping(ctx, idRoom(room), true, 7*time.Second)
		}()
	}
	return m, nil, false
}

func (m Model) updateGlobalKeys(key string, v tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if key == "ctrl+c" {
		return m, tea.Quit, true
	}
	if m.fullscreenImage != nil {
		if key == "esc" {
			m.fullscreenImage = nil
		}
		return m, nil, true
	}
	if key == "ctrl+v" {
		switch m.mode {
		case modeNone, modeAttach, modeRooms, modeSearch, modeRecover, modeRecoverPassphrase, modeSetupKeys:
			cmd := m.pasteClipboard()
			return m, cmd, true
		}
	}
	if m.mode != modeNone {
		mdl, cmd := m.updateModal(v)
		return mdl, cmd, true
	}
	return m, nil, false
}

func (m Model) updateAttachmentKeys(key string) (tea.Model, tea.Cmd, bool) {
	switch key {
	case "esc":
		m.clipboardRequest++
		if m.attachment != nil {
			m.attachment = nil
			m.attachmentPreview = nil
			m.status = "Attachment discarded"
			m.statusError = false
			return m, nil, true
		}
	case "enter":
		if attachment := m.attachment; attachment != nil {
			room := m.current
			draft := m.input.Value()
			caption := strings.TrimSpace(draft)
			cmd := m.run("Attachment queued", func(ctx context.Context) error {
				if attachment.path != "" {
					return m.backend.UploadWithCaption(ctx, room, attachment.path, caption)
				}
				return m.backend.UploadBytesWithCaption(ctx, room, attachment.name, attachment.mimeType, slices.Clone(attachment.data), caption)
			})
			if cmd == nil {
				return m, nil, true
			}
			return m, func() tea.Msg {
				return attachmentResultMsg{result: cmd().(resultMsg), attachment: attachment, draft: draft}
			}, true
		}
	}
	return m, nil, false
}

func (m Model) updateCompletionNav(key string, matches []completion) (tea.Model, tea.Cmd, bool) {
	if key == "shift+tab" || (key == "tab" && (len(matches) == 0 || (m.settings.KeyboardMode == "vi" && !m.viInsert))) {
		delta := 1
		if key == "shift+tab" {
			delta = -1
		}
		if m.tabRoom(delta) {
			return m, m.autoRead(), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m Model) updateViKeys(key string, v tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.settings.KeyboardMode == "vi" {
		if key == "esc" && m.viInsert {
			m.viInsert = false
			m.viPending = ""
			m.viCount = 0
			if m.input.Value() == "" {
				m.input.Blur()
			} else {
				m.input.Focus()
				m.viMove("h", 1)
			}
			return m, nil, true
		}
		if !m.viInsert {
			if cmd, handled := m.updateVi(key); handled {
				return m, cmd, true
			}
			if len(v.Text) > 0 || key == "enter" || key == "tab" {
				return m, nil, true
			}
		}
	}
	return m, nil, false
}

func (m Model) updateCompletionSelect(key string, matches []completion) (tea.Model, tea.Cmd, bool) {
	if len(matches) > 0 {
		switch key {
		case "up", "down":
			delta := 1
			if key == "up" {
				delta = -1
			}
			m.completionIndex = (m.completionIndex + delta + len(matches)) % len(matches)
			return m, nil, true
		case "tab", "enter":
			if key == "enter" && strings.HasPrefix(m.input.Value(), "/download ") {
				break
			}
			m.input.SetValue(matches[m.completionIndex%len(matches)].value)
			m.input.CursorEnd()
			m.completionIndex = 0
			return m, nil, true
		case "esc":
			m.completionDismissed = m.input.Value()
			return m, nil, true
		}
	}
	return m, nil, false
}

func (m Model) updateChatKeys(key string) (tea.Model, tea.Cmd, bool) {
	switch key {
	case "ctrl+q":
		return m, tea.Quit, true
	case "ctrl+k":
		m.openPrompt(modeRooms)
		return m, textinput.Blink, true
	case "alt+up", "ctrl+p":
		m.nextRoom(-1)
		return m, m.autoRead(), true
	case "alt+down", "ctrl+n":
		m.nextRoom(1)
		return m, m.autoRead(), true
	case "ctrl+up":
		m.selectMessage(-1)
		return m, nil, true
	case "ctrl+down":
		m.selectMessage(1)
		return m, nil, true
	case "pgup":
		m.scroll += max(1, m.timelineHeight()-2)
		m.clampScroll()
		if m.scroll >= max(0, len(m.rendered)-m.timelineHeight()-5) {
			cmd := m.history()
			return m, cmd, true
		}
		return m, nil, true
	case "pgdown":
		m.scroll -= max(1, m.timelineHeight()-2)
		m.clampScroll()
		return m, nil, true
	case "ctrl+end":
		m.scroll = 0
		m.selected = ""
		m.renderTimeline()
		return m, nil, true
	case "esc":
		m.reply = ""
		m.edit = ""
		m.selected = ""
		if m.thread != "" {
			m.thread = ""
			m.reload()
		} else {
			m.renderTimeline()
		}
		return m, nil, true
	case "f1":
		m.clipboardRequest++
		m.mode = modeHelp
		m.input.Blur()
		return m, nil, true
	case "alt+enter", "shift+enter":
		m.input.InsertRune('\n')
		return m, nil, true
	case "enter":
		line := strings.TrimSpace(m.input.Value())
		if line == "" {
			return m, nil, true
		}
		// Some terminals deliver drops as ordinary key events instead of
		// bracketed paste. Recognize their paths when the user presses Enter.
		if path, ok := droppedFile(line); ok && m.edit == "" {
			if !m.busy {
				m.input.Reset()
			}
			room := m.current
			return m, m.run("Attachment queued", func(ctx context.Context) error { return m.backend.Upload(ctx, room, path) }), true
		}
		m.input.Reset()
		if strings.HasPrefix(line, "/") && !strings.HasPrefix(line, "//") {
			cmd := m.command(line)
			return m, cmd, true
		}
		if strings.HasPrefix(line, "//") {
			line = line[1:]
		}
		if m.demo {
			m.status = "Offline demo: sign in to send real messages"
			return m, nil, true
		}
		if e := m.backend.Text(m.current, line, false, m.reply, m.thread, m.edit); e != nil {
			m.fail(e)
			m.input.SetValue(line)
		} else {
			m.reply = ""
			m.edit = ""
			m.scroll = 0
			m.reload()
		}
		return m, nil, true
	}
	return m, nil, false
}
