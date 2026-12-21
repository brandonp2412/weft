package tui

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"maunium.net/go/mautrix"
	"weft/internal/matrix"
)

func attachFixture(t *testing.T) (Model, string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "photos"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"notes.txt": []byte("hi"), ".secret": nil, "photos/kitten.jpg": demoImage} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := demoModel(t)
	m.command("/attach " + dir)
	if m.mode != modeAttach || m.attach.dir != dir {
		t.Fatalf("picker did not open: mode %q, status %q", m.mode, m.status)
	}
	return m, dir
}

func press(m Model, keys ...tea.KeyPressMsg) Model {
	for _, key := range keys {
		updated, _ := m.Update(key)
		m = updated.(Model)
	}
	return m
}

func typeText(m Model, text string) Model {
	for _, ch := range text {
		m = press(m, tea.KeyPressMsg{Code: ch, Text: string(ch)})
	}
	return m
}

var (
	enterKey = tea.KeyPressMsg{Code: tea.KeyEnter}
	escKey   = tea.KeyPressMsg{Code: tea.KeyEscape}
	backKey  = tea.KeyPressMsg{Code: tea.KeyBackspace}
	downKey  = tea.KeyPressMsg{Code: tea.KeyDown}
)

func entryNames(m Model) string {
	var names []string
	for _, entry := range m.attach.visible() {
		names = append(names, entry.name)
	}
	return strings.Join(names, " ")
}

func TestAttachBrowseAndCaption(t *testing.T) {
	m, dir := attachFixture(t)
	if got := entryNames(m); got != ".. photos notes.txt" {
		t.Fatalf("listing: %q", got)
	}
	m = press(m, enterKey)
	if m.attach.dir != filepath.Join(dir, "photos") {
		t.Fatalf("folder not opened: %s", m.attach.dir)
	}
	m = press(m, backKey)
	if entry, _ := m.attach.selected(); m.attach.dir != dir || entry.name != "photos" {
		t.Fatalf("going up lost the position: %s %q", m.attach.dir, entry.name)
	}
	m = press(m, downKey, enterKey)
	if m.attach.chosen != filepath.Join(dir, "notes.txt") {
		t.Fatalf("file not chosen: %q", m.attach.chosen)
	}
	m = typeText(m, "see attached")
	if m.attach.caption.Value() != "see attached" {
		t.Fatalf("caption: %q", m.attach.caption.Value())
	}
	// The demo cannot upload, so the screen stays open and says why.
	m = press(m, enterKey)
	if m.mode != modeAttach || !strings.Contains(m.attach.notice, "Offline demo") {
		t.Fatalf("upload in demo: mode %q", m.mode)
	}
	m = press(m, escKey)
	if m.mode != modeAttach || m.attach.chosen != "" {
		t.Fatal("first Escape should return to browsing")
	}
	m = press(m, escKey)
	if m.mode != modeNone || m.attach != nil || m.attachDir != dir || !m.input.Focused() {
		t.Fatal("second Escape should close the picker and remember the folder")
	}
}

func TestAttachFilterPathsAndDrops(t *testing.T) {
	m, dir := attachFixture(t)
	m = typeText(m, ".sec")
	if got := entryNames(m); got != ".secret" {
		t.Fatalf("hidden files: %q", got)
	}
	m = press(m, backKey, backKey, backKey, backKey)
	m = typeText(m, "photos/kit")
	if m.attach.dir != filepath.Join(dir, "photos") || entryNames(m) != "kitten.jpg" {
		t.Fatalf("typed path: %s %q", m.attach.dir, entryNames(m))
	}
	updated, _ := m.Update(tea.PasteMsg{Content: "'" + filepath.Join(dir, "notes.txt") + "'"})
	m = updated.(Model)
	if m.attach.chosen != filepath.Join(dir, "notes.txt") || m.attach.dir != dir {
		t.Fatalf("drop: %q", m.attach.chosen)
	}
}

func TestAttachArgumentsAndResults(t *testing.T) {
	_, dir := attachFixture(t)
	m := demoModel(t)
	m.command("/attach " + filepath.Join(dir, "notes.txt"))
	if m.mode != modeAttach || m.attach.chosen == "" {
		t.Fatal("file argument should go straight to the caption")
	}
	screen := m.attach
	updated, _ := m.Update(attachResultMsg{screen: screen, result: resultMsg{err: errors.New("server says no")}})
	m = updated.(Model)
	if m.mode != modeAttach || m.attach.notice != "server says no" {
		t.Fatal("failed upload should keep the picker open with the error")
	}
	updated, _ = m.Update(attachResultMsg{screen: screen, result: resultMsg{text: "Attachment queued"}})
	m = updated.(Model)
	if m.mode != modeNone || m.status != "Attachment queued" {
		t.Fatalf("successful upload: mode %q status %q", m.mode, m.status)
	}
	m.command("/attach " + filepath.Join(dir, "missing"))
	if m.mode != modeNone || !m.statusError {
		t.Fatal("missing path should report an error")
	}
}

func TestAttachLayoutPreviewAndMouse(t *testing.T) {
	for _, size := range [][2]int{{36, 14}, {80, 24}, {160, 45}} {
		m, dir := attachFixture(t)
		m.settings.ImagePreviews = true
		updated, _ := m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m = updated.(Model)
		// Click the folder, then click the image twice to choose it.
		updated, _ = m.Update(tea.MouseClickMsg{X: 4, Y: attachListTop + 1, Button: tea.MouseLeft})
		m = updated.(Model)
		if m.attach.dir != filepath.Join(dir, "photos") {
			t.Fatalf("%v: click did not open the folder", size)
		}
		m.attach.previewed, m.attach.loading = "", false
		if cmd := m.nextAttachPreview(); cmd != nil {
			updated, _ = m.Update(cmd())
			m = updated.(Model)
		}
		if wide := size[0] >= attachPaneMinWidth; wide != (m.attach.preview != nil) {
			t.Fatalf("%v: preview loaded = %v", size, m.attach.preview != nil)
		}
		updated, _ = m.Update(tea.MouseClickMsg{X: 4, Y: attachListTop + 1, Button: tea.MouseLeft})
		m = updated.(Model)
		if m.attach.chosen == "" {
			t.Fatalf("%v: second click did not choose the file", size)
		}
		rows := strings.Split(m.View().Content, "\n")
		if len(rows) != size[1] {
			t.Fatalf("%v: height %d", size, len(rows))
		}
		for _, row := range rows {
			if ansi.StringWidth(row) > size[0] {
				t.Fatalf("%v: row too wide: %q", size, ansi.Strip(row))
			}
		}
	}
}

func TestAttachUploadsWithCaption(t *testing.T) {
	_, dir := attachFixture(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"content_uri":"mxc://test/file"}`))
	}))
	defer server.Close()
	client, err := mautrix.NewClient(server.URL, "@you:weft.local", "test-token")
	if err != nil {
		t.Fatal(err)
	}
	m := demoModel(t)
	m.demo = false
	m.backend = &matrix.Backend{Client: client, Store: m.db}
	m.switchRoom("!studio:weft.local")
	m.command("/attach " + filepath.Join(dir, "notes.txt"))
	m = typeText(m, "the notes")
	updated, cmd := m.Update(enterKey)
	m = updated.(Model)
	if cmd == nil || !m.attach.sending {
		t.Fatal("Enter did not start the upload")
	}
	updated, _ = m.Update(cmd())
	m = updated.(Model)
	pending, err := m.db.Pending()
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].Content.Body != "the notes" || pending[0].Content.FileName != "notes.txt" {
		t.Fatalf("queued: %+v (status %q)", pending, m.status)
	}
	if m.mode != modeNone {
		t.Fatal("successful upload should close the picker")
	}
}
