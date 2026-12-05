package inkstory

import "testing"

func TestVolumeComesFromChapterMetadata(t *testing.T) {
	if got := integerVolume("2"); got != "2" { t.Fatalf("got %q", got) }
	if got := integerVolume("3.7"); got != "3" { t.Fatalf("got %q", got) }
	if got := integerVolume(nil); got != "" { t.Fatalf("null volume should stay empty, got %q", got) }
}

func TestChapterNumberKeepsFraction(t *testing.T) {
	if got := numberString("12.5"); got != "12.5" { t.Fatalf("got %q", got) }
}

func TestNormalizeImageURLDeobfuscatesAndAddsQuality(t *testing.T) {
	raw := "https://static.inkstory.net/chapters/07b260c3-f45f-sa34-aadd-1d0156c49c8a.jpeg"
	got, encoded := normalizeImageURL(raw)
	if !encoded { t.Fatal("expected encrypted image marker") }
	if got == raw { t.Fatal("expected normalized image URL") }
}
