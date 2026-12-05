package readmanga

import (
	"strings"
	"testing"
)

func TestParseHTMLAndReadmangaChapters(t *testing.T) {
	raw := "<!doctype html><html><body>" +
		"<div class=\"media-name__main\">Моё название</div>" +
		"<div class=\"original-name\">Original title</div>" +
		"<div class=\"chapters\"><a class=\"chapter-link\" href=\"/title/v01/c02\"><span>Глава 2</span></a>" +
		"<a href=\"/title/v01/c01\" class=\"chapter-link\">Глава 1</a></div>" +
		"</body></html>"
	doc := parseHTML(raw)
	if got := findTextByClass(doc, "media-name__main"); got != "Моё название" {
		t.Fatalf("title = %q", got)
	}
	var anchors int
	walk(doc, func(n *htmlNode) {
		if n.tag == "a" && hasClass(n, "chapter-link") {
			anchors++
		}
	})
	if anchors != 2 {
		t.Fatalf("got %d chapter anchors, want 2", anchors)
	}
	if !strings.Contains(nodeText(doc), "Original title") {
		t.Fatal("document text did not include original title")
	}
}

func TestJSString(t *testing.T) {
	if got := jsString("\"/images/a\\/b.jpg\""); got != "/images/a/b.jpg" {
		t.Fatalf("jsString returned %q", got)
	}
}

func TestParseReaderPageURLsCurrentReaderInit(t *testing.T) {
	raw := `<script>readerInit([['https://cdn.example/','','/pages/001.jpg',100,200],['https://cdn.example/','','/pages/002.jpg',100,200]], true);</script>`
	got := parseReaderPageURLs(raw, "https://3.readmanga.ru/manga/title/v1/c1")
	if len(got) != 2 {
		t.Fatalf("got %d pages, want 2: %#v", len(got), got)
	}
	if got[0] != "https://cdn.example/pages/001.jpg" || got[1] != "https://cdn.example/pages/002.jpg" {
		t.Fatalf("unexpected page URLs: %#v", got)
	}
}
