package source

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/L33kr/dwmng/internal/model"
	"github.com/L33kr/dwmng/internal/source/comx"
	"github.com/L33kr/dwmng/internal/source/desu"
	"github.com/L33kr/dwmng/internal/source/inkstory"
	"github.com/L33kr/dwmng/internal/source/mangalib"
	"github.com/L33kr/dwmng/internal/source/mangabuff"
	"github.com/L33kr/dwmng/internal/source/readmanga"
	"github.com/L33kr/dwmng/internal/source/remanga"
)

// SearchStatus records one source's outcome in a global search.
type SearchStatus struct {
	Source string
	Count  int
	Err    error
}

// AllSearchers returns the source instances that participate in global search.
// Each source uses its own HTTP client, so requests can run concurrently.
func AllSearchers() []Searcher {
	return []Searcher{
		mangalib.New(),
		comx.New(),
		inkstory.New(),
		readmanga.NewAt("https://3.readmanga.ru", "ReadManga"),
		readmanga.NewAt("https://1.seimanga.me", "SeiManga"),
		readmanga.NewAt("https://1.selfmanga.live", "SelfManga"),
		remanga.New(),
		mangabuff.New(),
		desu.New(),
	}
}

// SearchAll fans out the query to all provided sources concurrently.
// A timeout is applied per source; one unavailable website does not cancel other results.
func SearchAll(ctx context.Context, query string, searchers []Searcher, perSourceTimeout time.Duration) ([]model.Manga, []SearchStatus) {
	if perSourceTimeout <= 0 {
		perSourceTimeout = 20 * time.Second
	}
	type result struct {
		items []model.Manga
		status SearchStatus
	}
	results := make([]result, len(searchers))
	var wg sync.WaitGroup
	for i, searcher := range searchers {
		wg.Add(1)
		go func(index int, current Searcher) {
			defer wg.Done()
			searchCtx, cancel := context.WithTimeout(ctx, perSourceTimeout)
			defer cancel()
			items, err := current.Search(searchCtx, query)
			for j := range items {
				if items[j].Source == "" {
					items[j].Source = current.Name()
				}
			}
			results[index] = result{
				items: items,
				status: SearchStatus{Source: current.Name(), Count: len(items), Err: err},
			}
		}(i, searcher)
	}
	wg.Wait()

	var all []model.Manga
	statuses := make([]SearchStatus, 0, len(results))
	seen := map[string]bool{}
	for _, result := range results {
		statuses = append(statuses, result.status)
		for _, item := range result.items {
			key := strings.ToLower(strings.TrimSpace(item.Source + "|" + item.URL + "|" + item.Title))
			if key == "||" || seen[key] {
				continue
			}
			seen[key] = true
			all = append(all, item)
		}
	}
	return all, statuses
}

// FilterSearchers selects sources by their displayed name. "all" leaves the list unchanged.
func FilterSearchers(searchers []Searcher, wanted string) ([]Searcher, error) {
	wanted = strings.TrimSpace(wanted)
	if strings.EqualFold(wanted, "mintmanga") {
		wanted = "SeiManga"
	}
	switch strings.ToLower(wanted) {
	case "desu", "desu.me":
		wanted = "Desu.Uno"
	case "comx", "com-x.life":
		wanted = "Com-X"
	case "inkstory.net":
		wanted = "InkStory"
	}
	if wanted == "" || strings.EqualFold(wanted, "all") {
		return searchers, nil
	}
	var selected []Searcher
	for _, item := range searchers {
		if strings.EqualFold(item.Name(), wanted) {
			selected = append(selected, item)
		}
	}
	if len(selected) == 0 {
		names := make([]string, 0, len(searchers))
		for _, item := range searchers {
			names = append(names, item.Name())
		}
		return nil, fmt.Errorf("источник %q не найден; доступны: %s", wanted, strings.Join(names, ", "))
	}
	return selected, nil
}
