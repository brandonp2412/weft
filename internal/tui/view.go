package tui

import (
	"fmt"
	"image/color"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"weft/internal/store"
)

var (
	ink         = lipgloss.Color("#E9E2D5")
	muted       = lipgloss.Color("#A79E90")
	teal        = lipgloss.Color("#F0B76F")
	gold        = lipgloss.Color("#B8CDE5")
	red         = lipgloss.Color("#F4A3A0")
	bg          = lipgloss.Color("#191816")
	panel       = lipgloss.Color("#23211E")
	line        = lipgloss.Color("#403B34")
	codeBG      = lipgloss.Color("#302B25")
	quoteColor  = lipgloss.Color("#B8AD9D")
	bodyStyle   = lipgloss.NewStyle().Foreground(ink)
	dimStyle    = lipgloss.NewStyle().Foreground(muted)
	accentStyle = lipgloss.NewStyle().Foreground(teal)
	quoteStyle  = lipgloss.NewStyle().Foreground(quoteColor).Italic(true)
	codeStyle   = lipgloss.NewStyle().Foreground(teal).Background(codeBG)
	linkStyle   = lipgloss.NewStyle().Foreground(teal)
)

var (
	linkPattern     = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
	urlPattern      = regexp.MustCompile(`https?://[^\s<>()]+`)
	codePattern     = regexp.MustCompile("`([^`]+)`")
	strongPattern   = regexp.MustCompile(`\*\*([^*]+)\*\*|__([^_]+)__`)
	emphasisPattern = regexp.MustCompile(`\*([^*]+)\*|_([^_]+)_`)
	strikePattern   = regexp.MustCompile(`~~([^~]+)~~`)
	// protectedPattern finds spans whose contents must not be parsed for
	// emphasis: markdown links, bare URLs and inline code.
	protectedPattern = regexp.MustCompile(linkPattern.String() + "|" + urlPattern.String() + "|" + codePattern.String())
)

func clip(s string, width int) string { return ansi.Truncate(s, max(0, width), "…") }
func fit(s string, width int) string {
	s = clip(s, width)
	return s + strings.Repeat(" ", max(0, width-ansi.StringWidth(s)))
}
func (m Model) timeLayout() string {
	if m.settings.TimeFormat == "12h" {
		return "3:04 PM"
	}
	return "15:04"
}

type timelineTile struct {
	row  int
	tile sixelTile
}

func (m *Model) renderTimeline() {
	m.renderTimelineAt(time.Now())
}

func (m *Model) renderTimelineAt(now time.Time) {
	m.nextQueuedAt = time.Time{}
	m.rendered = nil
	m.timelineTiles = nil
	m.timelineImages = nil
	m.timelineCopy = nil
	m.timelineReactions = nil
	m.spans = map[string][2]int{}
	width := max(10, m.mainWidth()-6)
	date := ""
	for i, msg := range m.messages {
		start := len(m.rendered)
		t := time.UnixMilli(msg.TS)
		day := t.Format("Monday, 2 January 2006")
		grouped := i > 0 && continuesMessageGroup(msg, m.messages[i-1], day)
		if day != date {
			m.rendered = append(m.rendered, "", dimStyle.Render("  "+day+"  "+strings.Repeat("─", max(0, m.mainWidth()-ansi.StringWidth(day)-6))), "")
			date = day
		}
		name := oneLine(m.names[msg.Sender])
		if name == "" {
			name = oneLine(msg.Sender)
		}
		badge := ""
		if msg.Pending && msg.Error != "" {
			badge = "  retrying"
		} else if msg.Pending && m.settings.ShowSendingIndicators {
			deadline := t.Add(time.Duration(m.settings.QueuedIndicatorDelayMS) * time.Millisecond)
			if m.settings.QueuedIndicatorDelayMS == 0 || !now.Before(deadline) {
				badge = "  queued"
			} else if m.nextQueuedAt.IsZero() || deadline.Before(m.nextQueuedAt) {
				m.nextQueuedAt = deadline
			}
		}
		if msg.Edited {
			badge += "  edited"
		}
		style := accentStyle
		if msg.Sender == m.userID() {
			style = lipgloss.NewStyle().Foreground(gold)
		}
		selected := msg.ID == m.selected
		if selected {
			style = style.Bold(true)
		}
		if !grouped {
			prefix := "  "
			if selected {
				prefix = "▎ "
			}
			heading := style.Bold(true).Render(prefix+name) + dimStyle.Render("  "+t.Format(m.timeLayout()))
			badgeStyle := style
			if msg.Pending && msg.Error != "" {
				badgeStyle = lipgloss.NewStyle().Foreground(red)
			}
			m.rendered = append(m.rendered, clip(heading+badgeStyle.Render(badge), m.mainWidth()-2))
		}
		if msg.ReplyTo != "" {
			label := "reply to " + msg.ReplyTo
			for _, original := range m.messages {
				if original.ID == msg.ReplyTo {
					label = oneLine(original.Body)
					break
				}
			}
			m.rendered = append(m.rendered, accentStyle.Render("    ↳ ")+quoteStyle.Render(clip(label, width)))
		}
		text := msg.Body
		if msg.Kind == "m.emote" {
			text = "* " + name + " " + text
		}
		if msg.Kind == "m.notice" {
			text = noticeMarker + text
		}
		if msg.Redacted {
			text = "[message deleted]"
		}
		var body []string
		// For Matrix image events, body is the filename unless a separate
		// filename is present and differs from body (the caption).
		// Hide filenames even while the preview loads to keep layout stable.
		showImage := m.settings.ImagePreviews && !msg.Redacted && msg.Kind == "m.image"
		if !showImage || (msg.FileName != "" && msg.Body != msg.FileName) {
			body = renderMessageBody(text, m.mainWidth()-2)
		}
		bodyStart := len(m.rendered)
		clipped := len(body) > messagePreviewRows
		m.rendered = append(m.rendered, body[:min(len(body), messagePreviewRows)]...)
		// An image-only grouped message needs no empty text row. Its
		// first preview row can carry the selection marker in the margin.
		imageOnly := grouped && showImage && start == len(m.rendered) && badge == ""
		if grouped && !imageOnly {
			if start == len(m.rendered) {
				m.rendered = append(m.rendered, "  ")
			}
			if selected {
				m.rendered[start] = strings.Replace(m.rendered[start], "  ", style.Render("▎ "), 1)
			}
		}
		if grouped && badge != "" {
			badgeStyle := dimStyle
			if msg.Pending && msg.Error != "" {
				badgeStyle = lipgloss.NewStyle().Foreground(red)
			}
			last := len(m.rendered) - 1
			remaining := m.mainWidth() - ansi.StringWidth(m.rendered[last])
			if remaining >= ansi.StringWidth(badge) {
				m.rendered[last] += badgeStyle.Render(badge)
			} else if len(body) > 0 {
				// A full line has no room for a label. Use its existing indent
				// instead of reflowing the text or adding a delivery-only row.
				marker := ""
				if strings.Contains(badge, "retrying") {
					marker = "!"
				} else if strings.Contains(badge, "queued") {
					marker = "…"
				}
				if msg.Edited {
					marker += "*"
				}
				row := m.rendered[bodyStart]
				m.rendered[bodyStart] = ansi.Cut(row, 0, 2) + badgeStyle.Render(fit(marker, 2)) + ansi.Cut(row, 4, ansi.StringWidth(row))
			} else {
				m.rendered = append(m.rendered, badgeStyle.Render(clip("  "+badge, m.mainWidth()-2)))
			}
		}
		if clipped {
			if m.timelineCopy == nil {
				m.timelineCopy = make(map[int]string)
			}
			m.timelineCopy[len(m.rendered)] = msg.Body
			m.rendered = append(m.rendered, dimStyle.Render("    … ")+accentStyle.Bold(true).Render(copyMessageButton))
		}
		if showImage {
			lines, tile := m.timelinePreview(msg, width)
			if imageOnly && selected && len(lines) > 0 {
				lines[0] = strings.Replace(lines[0], "  ", style.Render("▎ "), 1)
			}
			if tile.image != nil {
				m.timelineTiles = append(m.timelineTiles, timelineTile{len(m.rendered), tile})
			}
			if thumb := m.previews[msg.ID]; thumb != nil {
				rows := len(lines)
				for rows > 0 && lines[rows-1] == "" {
					rows--
				}
				if rows > 0 {
					m.timelineImages = append(m.timelineImages, timelineImage{
						row: len(m.rendered), rows: rows, columns: ansi.StringWidth(lines[0]) - imageIndent, image: thumb, eventID: msg.ID,
					})
				}
			}
			m.rendered = append(m.rendered, lines...)
		}
		if len(msg.Reactions) > 0 {
			if m.timelineReactions == nil {
				m.timelineReactions = make(map[int]string)
			}
			m.timelineReactions[len(m.rendered)] = msg.ID
			m.rendered = append(m.rendered, m.reactionRow(msg, width+4))
		}
		if i+1 == len(m.messages) || !continuesMessageGroup(msg, m.messages[i+1], day) {
			m.rendered = append(m.rendered, "")
		}
		m.spans[msg.ID] = [2]int{start, len(m.rendered)}
	}
}

func continuesMessageGroup(msg, adjacent store.Message, day string) bool {
	return msg.Sender != "" && msg.Sender == adjacent.Sender &&
		day == time.UnixMilli(adjacent.TS).Format("Monday, 2 January 2006")
}

const (
	messagePreviewRows = 8
	copyMessageButton  = "[Copy to clipboard]"
	copyMessageColumn  = 6
	timelineTop        = 3
	// noticeMarker prefixes m.notice bodies so informational replies — e.g. a
	// bot answering from the seller's own Matrix account — never read as
	// something the seller typed.
	noticeMarker = "ℹ "
)

func renderMessageBody(text string, width int) []string {
	var rows []string
	inCode := false
	for line := range strings.SplitSeq(text, "\n") {
		if len(rows) > messagePreviewRows {
			break
		}
		raw := clean(line)
		trimmed := strings.TrimSpace(raw)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inCode = !inCode
			continue
		}
		if inCode {
			rows = appendWrapped(rows, codeStyle, "    "+raw, width)
			continue
		}
		quote := strings.HasPrefix(trimmed, ">")
		if quote {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, ">"))
			for _, row := range strings.Split(ansi.Wrap(formatInline(trimmed), max(1, width-6), "      "), "\n") {
				rows = append(rows, quoteStyle.Render("    │ "+row))
			}
			continue
		}
		const messageIndent = "    "
		text := bodyStyle.Render(formatInline(raw))
		for i, row := range strings.Split(ansi.Wrap(text, max(1, width-len(messageIndent)), ""), "\n") {
			indent := messageIndent
			if i > 0 {
				indent = messageIndent[:len(messageIndent)/2]
			}
			rows = append(rows, indent+row)
		}
	}
	return rows
}

func appendWrapped(rows []string, style lipgloss.Style, text string, width int) []string {
	return append(rows, wrapStyled(style.Render(text), width)...)
}

func wrapStyled(text string, width int) []string {
	return strings.Split(ansi.Wrap(text, max(1, width), "    "), "\n")
}

func formatInline(text string) string {
	var b strings.Builder
	last := 0
	for _, loc := range protectedPattern.FindAllStringIndex(text, -1) {
		match := text[loc[0]:loc[1]]
		trailing := ""
		if urlPattern.MatchString(match) && !strings.HasPrefix(match, "[") {
			trimmed := strings.TrimRight(match, ".,!?;:'\"")
			trailing, match = match[len(trimmed):], trimmed
		}
		b.WriteString(formatEmphasis(text[last:loc[0]]))
		switch {
		case strings.HasPrefix(match, "["):
			b.WriteString(linkStyle.Render(linkPattern.FindStringSubmatch(match)[1]))
		case strings.HasPrefix(match, "`"):
			b.WriteString(codeStyle.Render(match[1 : len(match)-1]))
		default:
			b.WriteString(linkStyle.Render(match))
		}
		b.WriteString(formatEmphasis(trailing))
		last = loc[1]
	}
	b.WriteString(formatEmphasis(text[last:]))
	return b.String()
}

// formatEmphasis styles bold, italic and strikethrough markers in plain text.
// Underscore markers only count at word boundaries, so snake_case stays as is.
func formatEmphasis(text string) string {
	text = replaceMarked(text, strongPattern, lipgloss.NewStyle().Foreground(ink).Bold(true))
	text = replaceMarked(text, emphasisPattern, lipgloss.NewStyle().Foreground(ink).Italic(true))
	return strikePattern.ReplaceAllStringFunc(text, func(match string) string {
		return lipgloss.NewStyle().Foreground(muted).Strikethrough(true).Render(strikePattern.FindStringSubmatch(match)[1])
	})
}

func replaceMarked(text string, pattern *regexp.Regexp, style lipgloss.Style) string {
	var b strings.Builder
	last := 0
	for _, loc := range pattern.FindAllStringSubmatchIndex(text, -1) {
		if text[loc[0]] == '_' && (isWordByteBefore(text, loc[0]) || isWordByteAt(text, loc[1])) {
			continue
		}
		content := ""
		for i := 2; i+1 < len(loc); i += 2 {
			if loc[i] >= 0 {
				content = text[loc[i]:loc[i+1]]
				break
			}
		}
		b.WriteString(text[last:loc[0]])
		b.WriteString(style.Render(content))
		last = loc[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func isWordByteBefore(text string, i int) bool { return i > 0 && isWordByte(text[i-1]) }
func isWordByteAt(text string, i int) bool     { return i < len(text) && isWordByte(text[i]) }
func isWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}
func (m Model) sidebar() string {
	w := m.sidebarWidth()
	if w == 0 {
		return ""
	}
	var rows []string
	rows = append(rows, accentStyle.Bold(true).Render("  W E F T"), dimStyle.Render(clip("  Matrix", w-2)), "", dimStyle.Render(fit("  CONVERSATIONS", w-1)))
	start, end := m.sidebarRoomRange()
	for _, r := range m.rooms[start:end] {
		suffix := ""
		if r.Membership == "invite" {
			suffix = " +"
		}
		if r.Pinned {
			suffix += " 📌"
		}
		if r.Unread > 0 {
			suffix += fmt.Sprintf(" %d", r.Unread)
		}
		s := lipgloss.NewStyle().Foreground(ink)
		var background color.Color
		if r.ID == m.current {
			s = s.Foreground(teal).Background(line).Bold(true)
			background = line
		} else if r.Unread > 0 {
			s = s.Foreground(ink).Bold(true)
		}
		// One space, the avatar, then the title and its markers.
		body := w - 2 - 1 - avatarColumns
		text := fit(" "+oneLine(r.Title()), body-ansi.StringWidth(suffix)) + suffix
		rows = append(rows, s.Render(" ")+m.avatarCell(r, background)+s.Render(fit(text, body)))
	}
	for len(rows) < m.height-2 {
		rows = append(rows, "")
	}
	rows = append(rows, dimStyle.Render(clip("  "+oneLine(m.userID()), w-2)), dimStyle.Render("  Ctrl+K  Find room"))
	return lipgloss.NewStyle().Width(w - 1).Height(m.height).BorderRight(true).BorderStyle(lipgloss.NormalBorder()).BorderForeground(line).Render(strings.Join(rows, "\n"))
}

// unreadElsewhere is the small-screen count of unread messages outside the open
// room, or empty when the sidebar already shows them or there are none.
func (m Model) unreadElsewhere() string {
	if m.sidebarWidth() != 0 {
		return ""
	}
	total := 0
	for _, r := range m.rooms {
		if r.ID != m.current {
			total += r.Unread
		}
	}
	if total == 0 {
		return ""
	}
	return fmt.Sprintf(" ● %d ", total)
}
func (m Model) mainView() (string, []sixelPlacement) {
	w := m.mainWidth()
	r := m.room()
	title := oneLine(r.Title())
	if title == "" {
		title = "Your conversations"
	}
	badge := ""
	if r.Membership == "invite" {
		badge = "  invitation · /join to accept"
	}
	// On small screens the open room's picture sits left of both heading rows.
	avatar, images := m.headerAvatar()
	indent, textWidth := [2]string{}, w
	if avatar != nil {
		indent = [2]string{" " + avatar[0], " " + avatar[1]}
		textWidth = w - headerAvatarColumns - 1
	}
	// With no sidebar, the top right says what is waiting in other rooms.
	unread, titleWidth := m.unreadElsewhere(), textWidth
	if unread != "" {
		titleWidth -= ansi.StringWidth(unread)
	}
	header := lipgloss.NewStyle().Foreground(ink).Bold(true).Render(clip("  "+title, titleWidth-2)) + dimStyle.Render(clip(badge, max(0, titleWidth-ansi.StringWidth(title)-4)))
	topic := oneLine(r.Topic)
	if m.thread != "" {
		topic = "Thread · Esc returns to the room"
	}
	if topic == "" {
		topic = r.ID
	}
	rows := []string{indent[0] + fit(header, titleWidth) + accentStyle.Bold(true).Render(unread), indent[1] + dimStyle.Render(fit("  "+clip(topic, textWidth-4), textWidth)), lipgloss.NewStyle().Foreground(line).Render(strings.Repeat("─", w))}
	height := m.timelineHeight()
	start, end := m.visibleTimeline()
	timeline := m.rendered[start:end]
	for _, positioned := range m.timelineTiles {
		top := max(start, positioned.row)
		bottom := min(end, positioned.row+positioned.tile.rows())
		if bottom > top {
			images = append(images, sixelPlacement{
				tile: positioned.tile, x: m.sidebarWidth() + imageIndent, y: timelineTop + top - start,
				firstRow: top - positioned.row, rows: bottom - top,
			})
		}
	}
	if len(m.messages) == 0 {
		welcome := []string{"", "  A little space to talk.", "", "  Your messages will appear here.", "  Ctrl+K switches rooms. /join joins a room.", "  /create name starts an encrypted room.", "", "  Press F1 for the keyboard guide."}
		if r.Membership == "invite" {
			welcome = []string{"", "  You’ve been invited.", "", "  Type /join to accept this invitation.", "  Type /leave confirm to decline."}
		}
		for _, l := range welcome {
			if len(timeline) < height {
				timeline = append(timeline, dimStyle.Render(clip(l, w)))
			}
		}
	}
	for i, l := range timeline {
		rows = append(rows, m.highlightSelection(fit(l, w), start+i, w))
	}
	for len(rows) < height+timelineTop {
		rows = append(rows, strings.Repeat(" ", w))
	}
	if m.toast != "" {
		bottom := timelineTop + height - 1
		rows[bottom] = overlayToast(rows[bottom], m.toast, w)
	}
	rows = append(rows, m.completionRows()...)
	contextLine := ""
	if m.reply != "" {
		contextLine = "Replying · Esc to cancel"
	}
	if m.edit != "" {
		contextLine = "Editing message · Esc to cancel"
	}
	if m.scroll > 0 {
		contextLine = fmt.Sprintf("↑ History · %d lines above latest · Ctrl+End to return", m.scroll)
	}
	if m.historyBusy {
		contextLine = "Loading earlier messages…"
	}
	if contextLine == "" && !m.demo {
		if users := m.backend.Typing(m.current); len(users) > 0 {
			contextLine = strings.Join(users, ", ") + " typing…"
		}
	}
	if contextLine == "" {
		contextLine = "Message · Enter send · Alt+Enter newline"
		if m.settings.KeyboardMode == "vi" && !m.viInsert {
			contextLine = "Message · i to compose"
		}
	}
	rows = append(rows, dimStyle.Render(fit("  "+clip(contextLine, w-4), w)), lipgloss.NewStyle().Foreground(line).Render(strings.Repeat("─", w)))
	rows = append(rows, strings.Split(m.input.View(), "\n")...)
	if tile := m.composerTile(); tile.image != nil {
		images = append(images, sixelPlacement{tile: tile, x: m.sidebarWidth() + imageIndent, y: len(rows), rows: tile.rows()})
		rows = append(rows, tile.blankLines()...)
	} else {
		for _, row := range m.composerPreview() {
			rows = append(rows, fit(row, w))
		}
	}
	statusStyle := dimStyle
	if m.statusError {
		statusStyle = lipgloss.NewStyle().Foreground(red)
	}
	status := m.status
	if m.attachment != nil {
		attachment := "Image ready · Enter uploads · Esc discards"
		if m.attachment.path != "" {
			attachment = "File ready · Enter uploads · Esc discards"
		}
		if status == "" {
			status = attachment
		} else {
			status += " · " + attachment
		}
	}
	if m.settings.KeyboardMode == "vi" {
		label := "VI NORMAL"
		if m.viInsert {
			label = "VI INSERT"
		}
		status = label + " · " + status
	}
	rows = append(rows, statusStyle.Render(fit("  "+clip(oneLine(status), w-4), w)))
	connection := m.connection
	if m.busy {
		connection = "Working… · " + connection
	}
	footer := accentStyle.Render("  ● ") + dimStyle.Render(clip(oneLine(connection), w-6))
	if w-ansi.StringWidth(footer) >= 11 {
		footer = fit(footer, w-11) + dimStyle.Render("F1  Help  ")
	}
	rows = append(rows, fit(footer, w))
	return lipgloss.NewStyle().Width(w).Height(m.height).Render(strings.Join(rows, "\n")), images
}
func (m Model) View() tea.View {
	var content string
	var images []sixelPlacement
	if m.fullscreenImage != nil && m.width > 0 && m.height > 1 {
		content, images = m.fullscreenImageView()
	} else if m.width < 36 || m.height < 14 {
		content = "weft\nResize the terminal to at least 36 × 14.\nCtrl+C exits."
	} else if m.mode == modeAttach {
		content, images = m.attachView()
	} else if m.mode != modeNone {
		content = m.modalView()
	} else {
		var main string
		main, images = m.mainView()
		images = append(m.sidebarAvatars(), images...)
		content = lipgloss.JoinHorizontal(lipgloss.Top, m.sidebar(), main)
	}
	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "weft"
	if m.graphics != nil {
		v.WindowTitle = m.graphics.frameTitle(content, images)
	}
	v.BackgroundColor = bg
	v.ForegroundColor = ink
	v.MouseMode = tea.MouseModeAllMotion // hovering a reaction names who sent it
	v.ReportFocus = true
	return v
}
func (m Model) modalView() string {
	width := min(100, max(28, m.width-8))
	height := max(1, m.height-12)
	title := ""
	lines := []string{}
	footer := "Esc returns to chat"
	switch m.mode {
	case modeQuit:
		title = "Exit weft?"
		lines = []string{"Are you sure you want to exit? (y/n)"}
		footer = "y exit · n/Esc cancel"
	case modeRooms:
		title = "Switch conversation"
		lines = append(lines, m.prompt.View(), "")
		rooms := m.filteredRooms()
		index := min(m.promptIndex, max(0, len(rooms)-1))
		start := max(0, index-height+4)
		for i := start; i < min(len(rooms), start+height-3); i++ {
			r := rooms[i]
			label := oneLine(r.Title())
			if r.Pinned {
				label = "📌 " + label
			}
			text := clip("  "+label+"  "+r.ID, width-6)
			if i == index {
				text = accentStyle.Bold(true).Render("› " + strings.TrimSpace(text))
			}
			lines = append(lines, text)
		}
		if len(rooms) == 0 {
			lines = append(lines, "  No matching conversations")
		}
		footer = "Tab/↑/↓ choose · Enter switch · Esc cancel"
	case modeSetupKeys:
		title = "Set up encryption for a new account"
		lines = []string{"Creates cross-signing and an encrypted server key backup.", "Existing encryption identities will never be replaced.", "", "Enter your account password to authorize setup:", m.prompt.View(), "", "A recovery key will appear once. Save it securely."}
		footer = "Enter set up · Esc cancel"
	case modeRecover, modeRecoverPassphrase:
		title = "Restore encryption keys"
		lines = []string{"Unlock existing secret storage to verify this device", "and restore messages from your server key backup.", "", m.prompt.View(), "", "Your secret is hidden and is never saved to disk."}
		footer = "Enter restore · Esc cancel"
	case modeSearch:
		title = "Search this conversation"
		lines = []string{"Search locally cached message text.", "", m.prompt.View()}
		footer = "Enter search · Esc cancel"
	case modeSearchResults:
		title = fmt.Sprintf("Search · %d results", len(m.search))
		index := min(m.promptIndex, max(0, len(m.search)-1))
		start := max(0, index-height/2+1)
		for i := start; i < min(len(m.search), start+height/2); i++ {
			msg := m.search[i]
			prefix := "  "
			if i == index {
				prefix = "› "
			}
			lines = append(lines, accentStyle.Render(clip(prefix+oneLine(msg.Sender)+" · "+time.UnixMilli(msg.TS).Format("Jan 2 "+m.timeLayout()), width-6)), clip("  "+oneLine(msg.Body), width-6))
		}
		if len(m.search) == 0 {
			lines = []string{"No matches in cached history. Load older messages with PgUp."}
		}
		footer = "Tab/↑/↓ choose · Enter jump · Esc cancel"
	case modeVerification:
		title = "Verify this device"
		if m.verification != nil {
			v := m.verification
			switch v.Stage {
			case "requested":
				lines = []string{"Verification requested by " + oneLine(v.User), "Device: " + oneLine(v.Device), "", "Press a to accept, or n to reject."}
			case "sas":
				lines = []string{"Compare these symbols or numbers with the other device.", "", v.SAS, "", "Press y ONLY if they match, or n if they differ."}
			default:
				lines = []string{"Waiting for the other device…"}
			}
		}
		footer = "a accept · y symbols match · n reject · Esc hide"
	case modeDetails:
		title = "Details"
		lines = strings.Split(clean(m.details), "\n")
	case modeHelp:
		title = "weft · keyboard & commands"
		text := helpText
		if m.settings.KeyboardMode == "vi" {
			text = "Vi: empty draft j/k chats · gg/G first/last chat\nH/M/L select message at top/middle/bottom of view\nDraft: h/j/k/l move · w/b/e words · 0/^/$ line · gg/G draft ends\nEnter/i/a/I/A insert · q exit (y/n) · ZZ quit · o/O open line · Esc normal · counts: 3j, 2dd\nd/c/y + motion · dd/cc/yy line · D/C to end · x delete\np/P paste · u undo · Ctrl+R redo · : command (empty draft) · / search\n\n" + text
		}
		lines = strings.Split(text, "\n")
		footer = "Enter or Esc returns to chat"
	}
	var wrapped []string
	for _, l := range lines {
		wrapped = append(wrapped, strings.Split(ansi.Wrap(l, width-6, ""), "\n")...)
	}
	// Details/help use a compact full-screen sheet. Long results remain scrollable.
	offset := max(0, m.promptIndex)
	if m.mode == modeDetails || m.mode == modeHelp {
		offset = min(offset, max(0, len(wrapped)-height))
		wrapped = wrapped[offset:]
	}
	if len(wrapped) > height {
		wrapped = wrapped[:height]
	}
	if m.mode == modeRooms {
		// Keep the input and footer stationary as filtering changes the result count.
		for len(wrapped) < height {
			wrapped = append(wrapped, "")
		}
	}
	box := lipgloss.NewStyle().Width(width).Padding(1, 2).Border(lipgloss.RoundedBorder()).BorderForeground(teal).Foreground(ink).Render(accentStyle.Bold(true).Render(title) + "\n\n" + strings.Join(wrapped, "\n") + "\n\n" + dimStyle.Render(clip(footer, width-6)))
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, box)
}

const helpText = `Enter send · Alt+Enter newline · Ctrl+K room picker
/ command suggestions · ↑/↓ choose · Tab/Enter complete · Esc dismiss
Tab/Shift+Tab next/previous unread room or next/previous room when all are read
Alt+↑/↓ or Ctrl+P/N switch rooms
Ctrl+↑/↓ select message
PgUp/PgDown scroll · Ctrl+End latest · Ctrl+C quit
Esc cancel reply/edit or return from a thread

Messages: Ctrl+↑/↓ to select, then use selected or $eventID
/reply selected [text]    /edit selected [text]    /me action
/thread selected [text]   /back             /react selected emoji
/redact selected [reason]                  /read
/readall mark all chats read
/attach [path]                      browse and upload with a caption
/upload /path/to/file                /download selected [/save/path]
/image /path/to/image or mxc://server/media [caption]
/embed selected [caption]           Reuse an existing image
/search [query]    /history          /retry
/discard selected (cancel a queued send)    //text sends /text

Rooms
/pin /unpin                         Matrix favourite
/join #alias:server or !roomID        /leave confirm
/create room name (encrypted)        /dm @user:server
/invite @user:server                 /members
/topic new topic                    /name new name

Encryption
/verify [@user:server]  request verification on another device
/accept /confirm /cancel             /devices /whoami
/setup-keys           set up encryption on a fresh account
/recover              unlock with a recovery key (hidden)
/recover-passphrase   unlock with a recovery passphrase
/retry                retry decryption and queued sends

Search covers cached history. PgUp loads earlier messages.
Attachments up to 64 MiB; encrypted in encrypted rooms.
↑/↓ scroll this guide.`
