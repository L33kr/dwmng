package desu

import (
	"encoding/json"
	"testing"
)

func TestExtractID(t *testing.T) {
	for _, raw := range []string{"https://desu.uno/manga/12345", "https://desu.uno/manga/name.12345/"} {
		id, err := extractID(raw)
		if err != nil || id != "12345" { t.Fatalf("extractID(%q): %q, %v", raw, id, err) }
	}
}

func TestSearchCardParsing(t *testing.T) {
	html := "<li class=\"memberListItem AniMangaSearchCard\"><a class=\"AniMangaSearchCard__link\" href=\"manga/berserk.6423/\"><span class=\"AniMangaSearchCard__title\">Берсерк</span><span class=\"AniMangaSearchCard__subtitle\">Berserk</span><img class=\"AniMangaSearchCard__cover\" src=\"https://desu.uno/covers/x120/6423.jpg\"></a></li>"
	card := cardRE.FindStringSubmatch(html)
	if len(card) != 2 { t.Fatal("card was not found") }
	link := linkRE.FindString(card[1])
	if got := idFromPath(attribute(link, "href")); got != "6423" { t.Fatalf("wrong id: %q", got) }
	if got := cleanText(firstSubmatch(titleRE, card[1])); got != "Берсерк" { t.Fatalf("wrong title: %q", got) }
}

func TestUnmarshalNewAPIWrappers(t *testing.T) {
	raw := []byte("{\"manga\":{\"id\":12,\"name\":\"Berserk\",\"russian\":\"Берсерк\",\"cover\":{\"preview\":\"/covers/12.jpg\"}}}")
	var got mangaResponse
	if err := json.Unmarshal(raw, &got); err != nil { t.Fatal(err) }
	if got.Manga.ID != 12 || got.Manga.Russian != "Берсерк" { t.Fatalf("unexpected manga: %#v", got.Manga) }
}

func TestAbsolute(t *testing.T) {
	if got := absolute("https://desu.uno", "/uploads/a.jpg"); got != "https://desu.uno/uploads/a.jpg" {
		t.Fatalf("absolute = %q", got)
	}
}
