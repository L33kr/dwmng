package desu

import "testing"

func TestExtractID(t *testing.T) {
	id, err := extractID("https://desu.uno/manga/12345")
	if err != nil || id != "12345" {
		t.Fatalf("extractID: %q, %v", id, err)
	}
}

func TestAbsolute(t *testing.T) {
	if got := absolute("https://desu.uno", "/uploads/a.jpg"); got != "https://desu.uno/uploads/a.jpg" {
		t.Fatalf("absolute = %q", got)
	}
}
