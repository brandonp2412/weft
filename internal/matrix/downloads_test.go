package matrix

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDownloadsDirFromXdgDirs(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config string // user-dirs.dirs content; empty means no file
		want   string // path relative to the fake home
	}{
		{"home prefixed", "XDG_DOWNLOAD_DIR=\"$HOME/downloads\"\n", "downloads"},
		{"escaped dollar", `XDG_DOWNLOAD_DIR="$HOME/x\$y"` + "\n", filepath.Join("x$y")},
		{"absolute path", "XDG_DOWNLOAD_DIR=\"/srv/dl\"\n", "/srv/dl"},
		{"missing file falls back", "", "Downloads"},
		{"unquoted line ignored", "XDG_DOWNLOAD_DIR=plain\n", "Downloads"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			configDir := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("XDG_CONFIG_HOME", configDir)
			if tc.config != "" {
				if err := os.WriteFile(filepath.Join(configDir, "user-dirs.dirs"), []byte(tc.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got, err := downloadsDir()
			if err != nil {
				t.Fatal(err)
			}
			want := tc.want
			if want != "/srv/dl" {
				want = filepath.Join(home, want)
			}
			if got != want {
				t.Fatalf("downloadsDir = %q, want %q", got, want)
			}
		})
	}
}

func TestDownloadsDirRelativeConfigHome(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "relative")
	if err := os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\"$HOME/inbox\"\n"), 0o644); err != nil {
		os.MkdirAll(filepath.Join(home, ".config"), 0o755)
		if err := os.WriteFile(filepath.Join(home, ".config", "user-dirs.dirs"), []byte("XDG_DOWNLOAD_DIR=\"$HOME/inbox\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err := downloadsDir()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "inbox"); got != want {
		t.Fatalf("downloadsDir = %q, want %q", got, want)
	}
}
