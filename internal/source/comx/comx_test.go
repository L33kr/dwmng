package comx

import (
	"encoding/json"
	"testing"
)

func TestExtractDataHandlesBracesInsideStrings(t *testing.T) {
	page := []byte("<script>window.__DATA__ = {\"title\":\"A {B}\",\"chapters\":[]};</script>")
	raw, err := extractData(page)
	if err != nil { t.Fatal(err) }
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil { t.Fatal(err) }
	if got["title"] != "A {B}" { t.Fatalf("unexpected title: %#v", got["title"]) }
}

func TestParseVolumeAndNumber(t *testing.T) {
	volume, number := parseVolumeAndNumber("2 - 128 - Название главы")
	if volume != "2" || number != "128" { t.Fatalf("got volume=%q number=%q", volume, number) }
	if volume, number := parseVolumeAndNumber("Глава без тома"); volume != "" || number != "" {
		t.Fatalf("unexpected fallback: %q %q", volume, number)
	}
}

func TestTitleURL(t *testing.T) {
	client := New()
	slug, link, ok := client.parseTitleURL("https://com-x.life/15548-kak-vyzhit-v-akademii.html#chapters")
	if !ok || slug != "15548-kak-vyzhit-v-akademii" || link != "https://com-x.life/15548-kak-vyzhit-v-akademii.html" {
		t.Fatalf("unexpected parse: %q %q %v", slug, link, ok)
	}
}

func TestSearchResultsParser(t *testing.T) {
	client := New()
	html := []byte("<div><a href=\"/12345-test-title.html\">Test Title</a></div>")
	got := client.parseSearchResults(html)
	if len(got) != 1 || got[0].Slug != "12345-test-title" || got[0].Title != "Test Title" {
		t.Fatalf("unexpected search results: %#v", got)
	}
}
