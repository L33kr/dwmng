package remanga

import "testing"

func TestListValueSupportsResultsAndContent(t *testing.T) {
	for name, payload := range map[string]map[string]any{
		"results": {"results": []any{map[string]any{"id": 1}}},
		"content": {"content": []any{map[string]any{"id": 2}}},
		"nested": {"content": map[string]any{"results": []any{map[string]any{"id": 3}}}},
	} {
		if got := len(listValue(payload)); got != 1 {
			t.Fatalf("%s: got %d items", name, got)
		}
	}
}

func TestAbsoluteURL(t *testing.T) {
	if got := absoluteURL(baseURL, "//cdn.example/page.jpg"); got != "https://cdn.example/page.jpg" {
		t.Fatalf("absoluteURL = %q", got)
	}
}
