package source

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/L33kr/dwmng/internal/source/mangalib"
	"github.com/L33kr/dwmng/internal/source/readmanga"
)

func ForURL(rawURL string) (Provider, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("ожидалась ссылка на тайтл, получено: %q", rawURL)
	}
	host := strings.ToLower(u.Hostname())

	switch {
	case strings.Contains(host, "mangalib."):
		return mangalib.New(), nil
	case strings.Contains(host, "readmanga"), strings.Contains(host, "mintmanga"), strings.Contains(host, "selfmanga"):
		return readmanga.New(), nil
	default:
		return nil, fmt.Errorf("источник %q пока не поддерживается; доступны MangaLib, ReadManga, MintManga и SelfManga", host)
	}
}
