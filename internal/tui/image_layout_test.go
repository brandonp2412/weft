package tui

import (
	"image"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"maunium.net/go/mautrix/event"
	"weft/internal/store"
)

func TestTimelinePreviewKeepsMessagePositions(t *testing.T) {
	for _, sixel := range []bool{false, true} {
		for _, tc := range []struct {
			name string
			info *event.FileInfo
		}{
			{"landscape", &event.FileInfo{Width: 1920, Height: 1080}},
			{"portrait", &event.FileInfo{Width: 1080, Height: 1920}},
			{"wide", &event.FileInfo{Width: 4000, Height: 200}},
			{"tiny", &event.FileInfo{Width: 8, Height: 8}},
			{"thumbnail", &event.FileInfo{ThumbnailInfo: &event.FileInfo{Width: 320, Height: 180}}},
			{"missing", nil},
			{"invalid", &event.FileInfo{Width: -1, Height: 200}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m := demoModel(t)
				m.settings.ImagePreviews = true
				m.width, m.height = 120, 40
				m.sixelSupported, m.cellWidth, m.cellHeight = sixel, 8, 16
				m.messages = []store.Message{
					{ID: "$before", Body: "before"},
					{ID: "$image", Body: "image", Kind: "m.image", ImageInfo: tc.info, Pending: true},
					{ID: "$after", Body: "after"},
				}
				m.renderTimeline()
				expected := m.spans
				reserved := expected["$image"][1] - expected["$image"][0]
				if reserved <= 2 {
					t.Fatal("no space reserved for image")
				}
				m.messages[1].Pending = false
				for _, thumb := range []*image.NRGBA{nil, image.NewNRGBA(image.Rect(0, 0, 320, 180)), image.NewNRGBA(image.Rect(0, 0, 40, 100))} {
					m.previews["$image"] = thumb
					m.renderTimeline()
					if !reflect.DeepEqual(m.spans, expected) {
						t.Fatalf("sixel=%v: positions changed from %v to %v", sixel, expected, m.spans)
					}
					if sixel && thumb != nil && len(m.timelineTiles) != 1 {
						t.Fatal("loaded sixel preview not rendered")
					}
				}
				delete(m.previews, "$image")
				m.renderTimeline()
				if !reflect.DeepEqual(m.spans, expected) {
					t.Fatal("cache eviction changed message positions")
				}
			})
		}
	}
}

func TestTimelinePreviewReadsStoredMetadata(t *testing.T) {
	m := demoModel(t)
	raw := []byte(`{"type":"m.room.message","content":{"msgtype":"m.image","filename":"image.jpg","info":{"w":1920,"h":1080}}}`)
	if err := m.db.SaveMessage(store.Message{ID: "$dimensions", RoomID: m.current, Kind: "m.image", Raw: raw}, false); err != nil {
		t.Fatal(err)
	}
	msg, err := m.db.Message("$dimensions")
	if err != nil || msg.ImageInfo == nil || msg.ImageInfo.Width != 1920 || msg.ImageInfo.Height != 1080 || msg.FileName != "image.jpg" {
		t.Fatalf("metadata missing: %v, %v", msg.ImageInfo, err)
	}
}

func TestImagePlaceholderCentered(t *testing.T) {
	m := demoModel(t)
	for _, sixel := range []bool{false, true} {
		m.sixelSupported, m.cellWidth, m.cellHeight = sixel, 8, 16
		lines, _ := m.timelinePreview(store.Message{ID: "$loading", Kind: "m.image", ImageInfo: &event.FileInfo{Width: 640, Height: 480}}, 60)
		for i, line := range lines {
			plain := strings.TrimPrefix(ansi.Strip(line), "    ")
			label := "Loading image…"
			if i == (len(lines)-1)/2 {
				left := len(plain) - len(strings.TrimLeft(plain, " "))
				right := len(plain) - len(strings.TrimRight(plain, " "))
				if strings.TrimSpace(plain) != label || right-left < 0 || right-left > 1 {
					t.Fatalf("not centered: %q", plain)
				}
			} else if strings.TrimSpace(plain) != "" {
				t.Fatalf("unexpected label on row %d", i)
			}
		}
	}
}

func TestClickImageFullscreen(t *testing.T) {
	for _, sixel := range []bool{false, true} {
		m := demoModel(t)
		m.settings.ImagePreviews = true
		m.width, m.height = 120, 40
		m.sixelSupported, m.cellWidth, m.cellHeight = sixel, 8, 16
		m.messages = []store.Message{{ID: "$image", Body: "image", Kind: "m.image"}}
		thumb := image.NewNRGBA(image.Rect(0, 0, 320, 50))
		m.previews["$image"] = thumb
		m.renderTimeline()

		start, _ := m.visibleTimeline()
		click := tea.MouseClickMsg{
			X: m.sidebarWidth() + imageIndent, Y: timelineTop + m.timelineImages[0].row - start, Button: tea.MouseLeft,
		}
		updated, _ := m.Update(click)
		viewer := updated.(Model)
		if viewer.fullscreenImage != thumb {
			t.Fatalf("sixel=%v: image click did not open the viewer", sixel)
		}
		content, placements := viewer.fullscreenImageView()
		if (len(placements) == 1) != sixel || strings.Count(content, "\n") != m.height-1 {
			t.Fatalf("sixel=%v: unexpected fullscreen layout", sixel)
		}
		for _, closeEvent := range []tea.Msg{click, tea.KeyPressMsg{Code: tea.KeyEscape}} {
			updated, _ = viewer.Update(closeEvent)
			if updated.(Model).fullscreenImage != nil {
				t.Fatalf("sixel=%v: %T did not close the viewer", sixel, closeEvent)
			}
		}
	}
}

func TestImageTimelineHidesFilenamesButKeepsCaptions(t *testing.T) {
	for _, tc := range []struct {
		name, body, filename, kind   string
		previews, redacted, wantBody bool
	}{
		{"legacy image", "image.jpg", "", "m.image", true, false, false},
		{"explicit filename", "image.jpg", "image.jpg", "m.image", true, false, false},
		{"caption", "Look at the kitten", "image.jpg", "m.image", true, false, true},
		{"file", "image.jpg", "image.jpg", "m.file", true, false, true},
		{"previews disabled", "image.jpg", "", "m.image", false, false, true},
		{"redacted", "image.jpg", "", "m.image", true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := demoModel(t)
			m.settings.ImagePreviews = tc.previews
			m.width, m.height = 120, 40
			m.messages = []store.Message{{ID: "$image", Kind: tc.kind, Body: tc.body, FileName: tc.filename, Redacted: tc.redacted}}
			for _, thumb := range []*image.NRGBA{nil, image.NewNRGBA(image.Rect(0, 0, 120, 60))} {
				m.previews["$image"] = thumb
				m.renderTimeline()
				text := ansi.Strip(strings.Join(m.rendered, "\n"))
				if strings.Contains(text, tc.body) != tc.wantBody {
					t.Fatalf("unexpected filename/caption visibility: %q", text)
				}
				if tc.redacted && !strings.Contains(text, "[message deleted]") {
					t.Fatal("missing redaction label")
				}
				if tc.previews && !tc.redacted && tc.kind == "m.image" && thumb != nil && len(m.timelineImages) != 1 {
					t.Fatal("missing image preview")
				}
			}
		})
	}
}

func TestImageTimelineHasNoBlankRowAbovePreview(t *testing.T) {
	for _, sixel := range []bool{false, true} {
		for _, grouped := range []bool{false, true} {
			for _, caption := range []string{"", "Caption"} {
				m := demoModel(t)
				m.settings.ImagePreviews = true
				m.width, m.height = 120, 40
				m.sixelSupported, m.cellWidth, m.cellHeight = sixel, 8, 16
				sender := "@sam:weft.local"
				if grouped {
					m.messages = []store.Message{{ID: "$before", Sender: sender, Body: "Previous text"}}
				} else {
					m.messages = nil
				}
				msg := store.Message{ID: "$image", Sender: sender, Kind: "m.image", Body: "photo.jpg", FileName: "photo.jpg"}
				if caption != "" {
					msg.Body = caption
				}
				m.messages = append(m.messages, msg)
				m.previews["$image"] = image.NewNRGBA(image.Rect(0, 0, 120, 60))
				for _, selected := range []string{"", "$image"} {
					m.selected = selected
					m.renderTimeline()
					row := m.timelineImages[0].row
					if row == 0 || strings.TrimSpace(ansi.Strip(m.rendered[row-1])) == "" {
						t.Fatalf("unexpected gap: sixel=%v grouped=%v caption=%q selected=%q", sixel, grouped, caption, selected)
					}
					if grouped && caption == "" && row != m.spans["$image"][0] {
						t.Fatal("grouped image reserved an extra text row")
					}
					if grouped && caption == "" && selected != "" && !strings.HasPrefix(ansi.Strip(m.rendered[row]), "▎ ") {
						t.Fatal("missing selection marker")
					}
				}
			}
		}
	}
}
