//go:build unix

package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestLockIsSingleInstance(t *testing.T) {
	dir := t.TempDir()
	unlock, err := lock(dir)
	if err != nil {
		t.Fatalf("first lock: %v", err)
	}
	if _, err := lock(dir); err == nil || !strings.Contains(err.Error(), "another weft process") {
		t.Fatalf("second lock error = %v, want another-process report", err)
	}
	unlock()
	unlock2, err := lock(dir)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	unlock2()
}

func TestLockMissingDir(t *testing.T) {
	if _, err := lock(filepath.Join(t.TempDir(), "nope")); err == nil {
		t.Fatal("lock in missing directory succeeded")
	}
}
