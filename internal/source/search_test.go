package source

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

type fakeSearcher struct {
	name string
	items []model.Manga
	err error
}

func (f fakeSearcher) Name() string { return f.name }
func (f fakeSearcher) Search(context.Context, string) ([]model.Manga, error) {
	return f.items, f.err
}

func TestSearchAllAggregatesPartialResults(t *testing.T) {
	searchers := []Searcher{
		fakeSearcher{name: "First", items: []model.Manga{{Title: "Тайтл", URL: "https://first.example/manga/1"}}},
		fakeSearcher{name: "Offline", err: errors.New("offline")},
		fakeSearcher{name: "Second", items: []model.Manga{{Title: "Тайтл", URL: "https://second.example/manga/1"}}},
	}
	results, statuses := SearchAll(context.Background(), "тайтл", searchers, time.Second)
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].Source != "First" || results[1].Source != "Second" {
		t.Fatalf("source names were not attached: %#v", results)
	}
	if len(statuses) != 3 || statuses[1].Err == nil {
		t.Fatalf("expected one source error in status list: %#v", statuses)
	}
}

func TestFilterSearchersAliases(t *testing.T) {
	searchers := []Searcher{
		fakeSearcher{name: "SeiManga"},
		fakeSearcher{name: "Desu.Uno"},
	}
	selected, err := FilterSearchers(searchers, "mintmanga")
	if err != nil || len(selected) != 1 || selected[0].Name() != "SeiManga" {
		t.Fatalf("mintmanga alias did not resolve: %#v, %v", selected, err)
	}
	selected, err = FilterSearchers(searchers, "desu")
	if err != nil || len(selected) != 1 || selected[0].Name() != "Desu.Uno" {
		t.Fatalf("desu alias did not resolve: %#v, %v", selected, err)
	}
}
