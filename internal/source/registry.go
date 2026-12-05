package source

import (
	"fmt"
	"net/url"
	"strings"

	"github.com/L33kr/dwmng/internal/source/comx"
	"github.com/L33kr/dwmng/internal/source/desu"
	"github.com/L33kr/dwmng/internal/source/inkstory"
	"github.com/L33kr/dwmng/internal/source/mangalib"
	"github.com/L33kr/dwmng/internal/source/mangabuff"
	"github.com/L33kr/dwmng/internal/source/readmanga"
	"github.com/L33kr/dwmng/internal/source/remanga"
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
	case strings.Contains(host, "remanga."):
		return remanga.New(), nil
	case strings.Contains(host, "mangabuff."):
		return mangabuff.New(), nil
	case host == "com-x.life" || strings.HasSuffix(host, ".com-x.life"):
		return comx.NewAt(u.Scheme + "://" + u.Host), nil
	case host == "inkstory.net" || strings.HasSuffix(host, ".inkstory.net") || host == "manga.ovh":
		return inkstory.New(), nil
	case strings.Contains(host, "desu."):
		return desu.NewAt(u.Scheme + "://" + u.Host), nil
	case strings.Contains(host, "readmanga"),
		strings.Contains(host, "mintmanga"),
		strings.Contains(host, "seimanga"),
		strings.Contains(host, "selfmanga"),
		strings.Contains(host, "usagi.one"):
		label := groupLabel(host)
		return readmanga.NewAt(u.Scheme + "://" + u.Host, label), nil
	default:
		return nil, fmt.Errorf("источник %q пока не поддерживается; запусти dwmng sources для списка", host)
	}
}

func groupLabel(host string) string {
	switch {
	case strings.Contains(host, "mintmanga"), strings.Contains(host, "seimanga"):
		return "SeiManga"
	case strings.Contains(host, "selfmanga"):
		return "SelfManga"
	default:
		return "ReadManga"
	}
}
