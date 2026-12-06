package tui

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"weft/internal/matrix"
)

const (
	attachListTop      = 4 // header, folder, rule, filter
	attachChromeRows   = 8 // every row that is not part of the file list
	attachPaneMinWidth = 72
)

type attachEntry struct {
	name     string
	dir      bool
	size     int64
	modified time.Time
}

// attachScreen is the state of the /attach file picker.
type attachScreen struct {
	room      string
	dir       string
	entries   []attachEntry
	readErr   string
	index     int
	offset    int
	filter    textinput.Model
	caption   textinput.Model
	chosen    string // path awaiting confirmation; empty while browsing
	sending   bool
	notice    string
	preview   *image.NRGBA
	previewed string // path the preview belongs to
	loading   bool
}

type attachResultMsg struct {
	result resultMsg
	screen *attachScreen
}

type attachPreviewMsg struct {
	screen *attachScreen
	path   string
	image  *image.NRGBA
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path[1:], "/"))
		}
	}
	return path
}

func shortenHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == string(filepath.Separator) {
		return path
	}
	if path == home {
		return "~"
	}
	if rest, ok := strings.CutPrefix(path, home+string(filepath.Separator)); ok {
		return "~/" + rest
	}
	return path
}

// openAttach shows the picker, starting at arg when given and otherwise in the
// folder used last.
func (m *Model) openAttach(arg string) tea.Cmd {
	if m.current == "" {
		m.fail(errors.New("Select a room first"))
		return nil
	}
	if m.room().Membership != "join" {
		m.fail(errors.New("Join the room before uploading"))
		return nil
	}
	dir := m.attachDir
	if dir == "" {
		var err error
		if dir, err = os.Getwd(); err != nil {
			dir = expandHome("~")
		}
	}
	file := ""
	if arg != "" {
		path, ok := droppedFile(arg)
		if !ok {
			path = expandHome(arg)
		}
		path, err := filepath.Abs(path)
		if err == nil {
			var info fs.FileInfo
			if info, err = os.Stat(path); err == nil {
				if info.IsDir() {
					dir = path
				} else {
					file = path
				}
			}
		}
		if err != nil {
			m.fail(err)
			return nil
		}
	}
	filter, caption := textinput.New(), textinput.New()
	filter.Prompt, filter.Placeholder = "  › ", "Type to filter, or enter a path"
	caption.Prompt, caption.Placeholder = "› ", "Optional message"
	filter.SetVirtualCursor(true)
	caption.SetVirtualCursor(true)
	filter.Focus()
	screen := &attachScreen{room: m.current, filter: filter, caption: caption}
	screen.open(dir)
	m.clipboardRequest++
	m.mode, m.attach = "attach", screen
	m.input.Blur()
	m.resizeAttach()
	if file != "" {
		m.chooseAttachment(file)
	}
	return textinput.Blink
}

func (m *Model) resizeAttach() {
	if m.attach == nil {
		return
	}
	m.attach.filter.SetWidth(max(8, m.attachListWidth()-6))
	m.attach.caption.SetWidth(max(8, m.width-15))
	m.scrollAttach()
}

// open lists a folder: directories first, then regular files.
func (s *attachScreen) open(dir string) {
	s.dir, s.readErr, s.index, s.offset = dir, "", 0, 0
	s.entries = nil
	s.filter.SetValue("")
	listing, err := os.ReadDir(dir)
	if err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		s.readErr = "Can’t open this folder: " + err.Error()
	}
	for _, item := range listing {
		// Stat follows symlinks and lets us skip sockets, pipes, and devices.
		info, err := os.Stat(filepath.Join(dir, item.Name()))
		if err != nil || (!info.IsDir() && !info.Mode().IsRegular()) {
			continue
		}
		s.entries = append(s.entries, attachEntry{item.Name(), info.IsDir(), info.Size(), info.ModTime()})
	}
	slices.SortStableFunc(s.entries, func(a, b attachEntry) int {
		if a.dir != b.dir {
			if a.dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.name), strings.ToLower(b.name))
	})
	s.selectFirst()
}

// visible applies the filter. Hidden files appear once the filter starts with a dot.
func (s *attachScreen) visible() []attachEntry {
	query := strings.ToLower(s.filter.Value())
	var entries []attachEntry
	if query == "" && filepath.Dir(s.dir) != s.dir {
		entries = append(entries, attachEntry{name: "..", dir: true})
	}
	for _, entry := range s.entries {
		if strings.HasPrefix(entry.name, ".") && !strings.HasPrefix(query, ".") {
			continue
		}
		if strings.Contains(strings.ToLower(entry.name), query) {
			entries = append(entries, entry)
		}
	}
	return entries
}

// selectFirst skips the parent row so that Enter acts on the folder's contents.
func (s *attachScreen) selectFirst() {
	s.index, s.offset = 0, 0
	if entries := s.visible(); len(entries) > 1 && entries[0].name == ".." {
		s.index = 1
	}
}

func (s *attachScreen) selected() (attachEntry, bool) {
	entries := s.visible()
	if s.index < 0 || s.index >= len(entries) {
		return attachEntry{}, false
	}
	return entries[s.index], true
}

// target is the file the preview pane describes.
func (s *attachScreen) target() string {
	if s.chosen != "" {
		return s.chosen
	}
	if entry, ok := s.selected(); ok && !entry.dir {
		return filepath.Join(s.dir, entry.name)
	}
	return ""
}

func (s *attachScreen) parent() {
	child := filepath.Base(s.dir)
	s.open(filepath.Dir(s.dir))
	s.selectName(child)
}

func (s *attachScreen) selectName(name string) {
	for i, entry := range s.visible() {
		if entry.name == name {
			s.index = i
		}
	}
}

// followPath moves to the folder part of a typed path, keeping the rest as the filter.
func (s *attachScreen) followPath() {
	value := s.filter.Value()
	if value == "~" {
		value = "~/"
	}
	cut := strings.LastIndex(value, "/")
	if cut < 0 {
		return
	}
	dir := expandHome(value[:cut+1])
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(s.dir, dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return
	}
	s.open(filepath.Clean(dir))
	s.filter.SetValue(value[cut+1:])
	s.filter.CursorEnd()
	s.selectFirst()
}

// chooseAttachment moves a file on to the caption step.
func (m *Model) chooseAttachment(path string) {
	s := m.attach
	info, err := os.Stat(path)
	switch {
	case err != nil:
		s.notice = err.Error()
		return
	case !info.Mode().IsRegular():
		s.notice = "Attachments must be regular files"
		return
	case info.Size() > matrix.MaxAttachment:
		s.notice = "That file is over the 64 MiB limit"
		return
	}
	if dir := filepath.Dir(path); dir != s.dir {
		s.open(dir)
	}
	s.filter.SetValue("")
	s.selectName(filepath.Base(path))
	s.chosen, s.notice = path, ""
	s.filter.Blur()
	s.caption.Focus()
	m.scrollAttach()
}

func (m *Model) activateAttachEntry() {
	s := m.attach
	entry, ok := s.selected()
	switch {
	case !ok:
	case entry.name == "..":
		s.parent()
	case entry.dir:
		s.open(filepath.Join(s.dir, entry.name))
	default:
		m.chooseAttachment(filepath.Join(s.dir, entry.name))
	}
	m.scrollAttach()
}

func (m *Model) sendAttachment() tea.Cmd {
	s := m.attach
	if s.sending {
		return nil
	}
	room, path, caption := s.room, s.chosen, strings.TrimSpace(s.caption.Value())
	cmd := m.run("Attachment queued", func(ctx context.Context) error {
		return m.backend.UploadWithCaption(ctx, room, path, caption)
	})
	if cmd == nil {
		s.notice = m.status
		return nil
	}
	m.attachDir = s.dir
	s.sending, s.notice = true, ""
	return func() tea.Msg {
		return attachResultMsg{result: cmd().(resultMsg), screen: s}
	}
}

func (m *Model) closeAttach() {
	if m.attach != nil {
		m.attachDir = m.attach.dir
	}
	m.closePrompt()
}

func (m *Model) moveAttach(delta int) {
	s := m.attach
	s.index = max(0, min(s.index+delta, len(s.visible())-1))
	s.notice = ""
	m.scrollAttach()
}

func (m *Model) scrollAttach() {
	s, rows := m.attach, m.attachListHeight()
	s.offset = min(s.offset, s.index)
	s.offset = max(s.offset, s.index-rows+1)
	s.offset = max(0, min(s.offset, len(s.visible())-rows))
}

func (m Model) updateAttach(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := m.attach
	if s.chosen != "" {
		switch key.String() {
		case "esc":
			if s.sending {
				// The upload carries on; its result lands in the status bar.
				m.closeAttach()
				m.status, m.statusError = "Uploading…", false
				return m, nil
			}
			s.chosen, s.notice = "", ""
			s.caption.Blur()
			s.filter.Focus()
			return m, nil
		case "enter":
			cmd := m.sendAttachment()
			return m, cmd
		}
		if s.sending {
			return m, nil
		}
		var cmd tea.Cmd
		s.caption, cmd = s.caption.Update(key)
		return m, cmd
	}
	switch key.String() {
	case "esc":
		m.closeAttach()
	case "up", "ctrl+p", "shift+tab":
		m.moveAttach(-1)
	case "down", "ctrl+n":
		m.moveAttach(1)
	case "pgup":
		m.moveAttach(-m.attachListHeight())
	case "pgdown":
		m.moveAttach(m.attachListHeight())
	case "enter", "tab":
		m.activateAttachEntry()
	case "left", "backspace":
		if s.filter.Value() == "" {
			s.parent()
			m.scrollAttach()
			return m, nil
		}
		return m.typeAttachFilter(key)
	case "right":
		if entry, ok := s.selected(); ok && entry.dir && s.filter.Value() == "" {
			m.activateAttachEntry()
			return m, nil
		}
		return m.typeAttachFilter(key)
	default:
		return m.typeAttachFilter(key)
	}
	return m, nil
}

func (m Model) typeAttachFilter(msg tea.Msg) (tea.Model, tea.Cmd) {
	s := m.attach
	before := s.filter.Value()
	var cmd tea.Cmd
	s.filter, cmd = s.filter.Update(msg)
	if s.filter.Value() != before {
		s.notice = ""
		s.selectFirst()
		s.followPath()
		m.scrollAttach()
	}
	return m, cmd
}

// pasteAttach accepts a dropped or pasted file in place of browsing to it.
func (m Model) pasteAttach(paste tea.PasteMsg) (tea.Model, tea.Cmd) {
	s := m.attach
	if s.sending {
		return m, nil
	}
	if s.chosen != "" {
		var cmd tea.Cmd
		s.caption, cmd = s.caption.Update(paste)
		return m, cmd
	}
	if path, ok := droppedFile(paste.Content); ok {
		if path, err := filepath.Abs(path); err == nil {
			m.chooseAttachment(path)
		}
		return m, nil
	}
	return m.typeAttachFilter(paste)
}

func (m Model) clickAttach(x, y int) (tea.Model, tea.Cmd) {
	s := m.attach
	row := y - attachListTop
	if s.sending || x < 0 || x >= m.attachListWidth() || row < 0 || row >= m.attachListHeight() {
		return m, nil
	}
	index := s.offset + row
	entries := s.visible()
	if index >= len(entries) {
		return m, nil
	}
	if s.chosen != "" {
		s.chosen = ""
		s.caption.Blur()
		s.filter.Focus()
	}
	s.notice = ""
	// Folders open on one click; files select first and choose on the second.
	again := s.index == index
	s.index = index
	if entries[index].dir || again {
		m.activateAttachEntry()
	}
	return m, nil
}

// nextAttachPreview decodes one image at a time, so holding an arrow key stays cheap.
func (m *Model) nextAttachPreview() tea.Cmd {
	s := m.attach
	if m.mode != "attach" || s == nil || s.loading || m.attachListWidth() == m.width {
		return nil
	}
	path := s.target()
	if path == s.previewed {
		return nil
	}
	s.preview, s.previewed = nil, path
	if !strings.HasPrefix(mime.TypeByExtension(filepath.Ext(path)), "image/") {
		return nil
	}
	s.loading = true
	return func() tea.Msg {
		return attachPreviewMsg{screen: s, path: path, image: decodePreviewFile(path)}
	}
}

func (m Model) attachListWidth() int {
	if !m.settings.ImagePreviews && m.width < 100 || m.width < attachPaneMinWidth {
		return m.width
	}
	return m.width - min(52, m.width*2/5)
}

func (m Model) attachListHeight() int { return max(1, m.height-attachChromeRows) }

func humanSize(size int64) string {
	switch {
	case size < 1<<10:
		return fmt.Sprintf("%d B", size)
	case size < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(size)/(1<<10))
	case size < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(size)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(size)/(1<<30))
}

func attachKind(name string) string {
	kind := mime.TypeByExtension(filepath.Ext(name))
	kind, _, _ = strings.Cut(kind, ";")
	major, _, _ := strings.Cut(kind, "/")
	label := strings.ToUpper(strings.TrimPrefix(filepath.Ext(name), "."))
	switch major {
	case "image", "audio", "video":
		return strings.TrimSpace(label + " " + major)
	}
	if label == "" {
		return "File"
	}
	return label + " file"
}

func (m Model) attachList(width int) []string {
	s := m.attach
	entries := s.visible()
	rows := make([]string, 0, m.attachListHeight())
	for i := s.offset; i < min(len(entries), s.offset+m.attachListHeight()); i++ {
		entry := entries[i]
		marker, name, meta := "  ", oneLine(entry.name), ""
		style := bodyStyle
		if entry.dir {
			name += "/"
			style = lipgloss.NewStyle().Foreground(gold)
		} else if width >= 56 {
			meta = fmt.Sprintf("%10s  %-6s", humanSize(entry.size), entry.modified.Format("2 Jan"))
			if entry.modified.Year() != time.Now().Year() {
				meta = fmt.Sprintf("%10s  %-6s", humanSize(entry.size), entry.modified.Format("2006"))
			}
		} else if width >= 36 {
			meta = fmt.Sprintf("%10s", humanSize(entry.size))
		}
		if i == s.index {
			marker = "› "
			if s.chosen != "" {
				marker = "● "
			}
			style = accentStyle.Bold(true).Background(line)
		}
		nameWidth := max(1, width-6-ansi.StringWidth(meta))
		text := style.Render("  " + marker + fit(name, nameWidth))
		metaStyle := dimStyle
		if i == s.index {
			metaStyle = metaStyle.Background(line)
		}
		rows = append(rows, text+metaStyle.Render(meta+"  "))
	}
	switch {
	case s.readErr != "":
		rows = append(rows, lipgloss.NewStyle().Foreground(red).Render(clip("    "+oneLine(s.readErr), width)))
	case s.filter.Value() != "" && len(entries) == 0:
		rows = append(rows, dimStyle.Render(clip("    No matching files", width)))
	case len(s.entries) == 0:
		rows = append(rows, dimStyle.Render(clip("    This folder is empty", width)))
	}
	return rows
}

// attachPane describes the highlighted file in a column of the given height.
func (m Model) attachPane(width, height, x, y int) ([]string, []sixelPlacement) {
	s := m.attach
	path := s.target()
	if path == "" {
		return []string{"", dimStyle.Render("  Select a file to preview it")}, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return []string{"", dimStyle.Render(clip("  File is no longer available", width))}, nil
	}
	rows := []string{""}
	var images []sixelPlacement
	imageRows, imageWidth := min(14, height-6), width-imageIndent-2
	if s.preview != nil && s.previewed == path && imageRows > 0 {
		if tile := m.imageTile(s.preview, imageWidth, imageRows); tile.image != nil {
			images = append(images, sixelPlacement{tile: tile, x: x + 2, y: y + len(rows), rows: tile.rows()})
			rows = append(rows, tile.blankLines()...)
		} else {
			for _, row := range previewLines(s.preview, imageWidth, imageRows) {
				// Align the picture with the details below it.
				rows = append(rows, "  "+row[imageIndent:])
			}
		}
		rows = append(rows, "")
	}
	rows = append(rows,
		bodyStyle.Bold(true).Render(clip("  "+oneLine(filepath.Base(path)), width-1)),
		dimStyle.Render(clip("  "+oneLine(attachKind(path))+" · "+humanSize(info.Size()), width-1)),
		dimStyle.Render(clip("  Modified "+info.ModTime().Format("2 Jan 2006 "+m.timeLayout()), width-1)),
	)
	if info.Size() > matrix.MaxAttachment {
		rows = append(rows, lipgloss.NewStyle().Foreground(red).Render(clip("  Over the 64 MiB limit", width-1)))
	}
	return rows, images
}

func (m Model) attachView() (string, []sixelPlacement) {
	s := m.attach
	w, listWidth, listHeight := m.width, m.attachListWidth(), m.attachListHeight()
	title := "  Attach a file"
	room := s.room
	privacy := ""
	for _, r := range m.rooms {
		if r.ID == s.room {
			room = r.Title()
			if r.Encrypted {
				privacy = " · Encrypted"
			}
		}
	}
	destination := clip("to "+oneLine(room), max(0, w-ansi.StringWidth(title)-ansi.StringWidth(privacy)-4))
	gap := max(1, w-ansi.StringWidth(title)-ansi.StringWidth(destination)-ansi.StringWidth(privacy)-2)
	header := accentStyle.Bold(true).Render(title) + strings.Repeat(" ", gap) + bodyStyle.Render(destination) + dimStyle.Render(privacy)
	folder := oneLine(shortenHome(s.dir))
	if over := ansi.StringWidth(folder) - (w - 4); over > 0 {
		folder = ansi.TruncateLeft(folder, over+1, "…")
	}
	rule := lipgloss.NewStyle().Foreground(line).Render(strings.Repeat("─", w))
	rows := []string{fit(header, w), dimStyle.Render(fit("  "+folder, w)), rule}

	body := append([]string{s.filter.View()}, m.attachList(listWidth)...)
	var pane []string
	var images []sixelPlacement
	if listWidth < w {
		pane, images = m.attachPane(w-listWidth-1, listHeight+1, listWidth+1, len(rows))
	}
	divider := lipgloss.NewStyle().Foreground(line).Render("│")
	for i := range listHeight + 1 {
		row := ""
		if i < len(body) {
			row = body[i]
		}
		row = fit(row, listWidth)
		if listWidth < w {
			detail := ""
			if i < len(pane) {
				detail = pane[i]
			}
			row += divider + fit(detail, w-listWidth-1)
		}
		rows = append(rows, row)
	}

	caption := dimStyle.Render("  Caption  Choose a file first")
	status, statusStyle := "", dimStyle
	footer := "↑/↓ choose · Enter open · ← up · Esc cancel"
	if s.chosen != "" {
		caption = accentStyle.Bold(true).Render("  Caption  ") + s.caption.View()
		status = "Ready to send " + oneLine(filepath.Base(s.chosen))
		footer = "Enter upload · Esc choose another file"
	}
	if s.sending {
		status = "Uploading " + oneLine(filepath.Base(s.chosen)) + "…"
		footer = "Esc returns to chat while the upload continues"
	}
	if s.notice != "" {
		status, statusStyle = s.notice, lipgloss.NewStyle().Foreground(red)
	}
	rows = append(rows, rule, fit(caption, w),
		statusStyle.Render(fit("  "+clip(oneLine(status), w-4), w)),
		dimStyle.Render(fit("  "+clip(footer, w-4), w)))
	return lipgloss.NewStyle().Width(w).Height(m.height).Background(bg).Render(strings.Join(rows, "\n")), images
}
