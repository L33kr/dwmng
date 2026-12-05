package ui

import (
	"strings"
	"testing"
)

func TestPaintCanBeDisabled(t *testing.T) {
	previous := enabled
	defer func() { enabled = previous }()
	enabled = false
	if got := Success("готово"); got != "готово" {
		t.Fatalf("disabled style changed text: %q", got)
	}
}

func TestSourceUsesDistinctColors(t *testing.T) {
	previous := enabled
	defer func() { enabled = previous }()
	enabled = true
	names := []string{"MangaLib", "ReadManga", "SeiManga", "SelfManga", "ReManga", "MangaBuff", "Desu.Me"}
	styles := make(map[string]bool, len(names))
	for _, name := range names {
		got := Source(name)
		if !strings.Contains(got, "\x1b[") {
			t.Fatalf("source %q has no ANSI style: %q", name, got)
		}
		if styles[got] {
			t.Fatalf("source %q reused another source color", name)
		}
		styles[got] = true
	}
}

func TestURLIsUnderlinedWhenEnabled(t *testing.T) {
	previous := enabled
	defer func() { enabled = previous }()
	enabled = true
	got := URL("https://example.org")
	if !strings.Contains(got, "\x1b[4;") {
		t.Fatalf("URL is not underlined: %q", got)
	}
}
