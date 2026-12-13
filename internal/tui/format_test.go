package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestFormatInlineKeepsURLsIntact(t *testing.T) {
	url := "https://www.example.co.nz/products/table?backup_gclid=abc&utm_content=paid_search-x&gad_source=1"
	got := formatInline("try this " + url)
	if plain := ansi.Strip(got); plain != "try this "+url {
		t.Fatalf("URL text changed: %q", plain)
	}
	if want := linkStyle.Render(url); !strings.Contains(got, want) {
		t.Fatalf("URL not rendered as one link span: %q", got)
	}
}

func TestFormatInlineTrimsTrailingPunctuationFromURL(t *testing.T) {
	got := formatInline("see https://example.com/a.")
	if want := linkStyle.Render("https://example.com/a") + "."; !strings.HasSuffix(got, want) {
		t.Fatalf("got %q, want suffix %q", got, want)
	}
}

func TestFormatInlineSnakeCaseIsNotItalic(t *testing.T) {
	text := "set some_long_name and other_one"
	if got := formatInline(text); got != text {
		t.Fatalf("snake_case was styled: %q", got)
	}
}

func TestFormatInlineEmphasisStillWorks(t *testing.T) {
	for _, text := range []string{"an _italic_ word", "a *starred* word", "a __bold__ word", "a **bold** word"} {
		if got := formatInline(text); got == text {
			t.Errorf("%q was not styled", text)
		}
	}
}

func TestFormatInlineCodeIsNotEmphasised(t *testing.T) {
	got := formatInline("run `a_b_c *x*`")
	if want := codeStyle.Render("a_b_c *x*"); !strings.Contains(got, want) {
		t.Fatalf("code span changed: %q", got)
	}
}
