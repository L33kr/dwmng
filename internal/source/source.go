package source

import (
	"context"

	"github.com/L33kr/dwmng/internal/model"
)

type Provider interface {
	Name() string
	Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error)
	Pages(ctx context.Context, manga model.Manga, chapter model.Chapter) ([]string, error)
	FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error)
}

type Searcher interface {
	Name() string
	Search(ctx context.Context, query string) ([]model.Manga, error)
}
