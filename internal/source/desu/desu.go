package desu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const userAgent = "dwmng/0.2 (+https://github.com/L33kr/dwmng)"

type Client struct {
	http *http.Client
	baseURL string
	apiURL string
}

func New() *Client {
	return NewAt("https://desu.uno")
}

func NewAt(base string) *Client {
	base = strings.TrimRight(base, "/")
	return &Client{
		http: &http.Client{Timeout: 45 * time.Second},
		baseURL: base,
		apiURL: base + "/manga/api",
	}
}

func (c *Client) Name() string { return "Desu.Uno" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	q := url.Values{}
	q.Set("limit", "20")
	q.Set("page", "1")
	q.Set("order", "popular")
	if strings.TrimSpace(query) != "" {
		q.Set("search", query)
	}
	data, err := c.getJSON(ctx, c.apiURL+"/?"+q.Encode())
	if err != nil {
		return nil, err
	}
	items := asSlice(data["response"])
	results := make([]model.Manga, 0, len(items))
	for _, raw := range items {
		item := asMap(raw)
		id := stringValue(item["id"])
		title := first(item, "russian", "name")
		if id == "" || title == "" {
			continue
		}
		results = append(results, model.Manga{
			Slug: id,
			Title: title,
			OriginalTitle: stringValue(item["name"]),
			Source: c.Name(),
			URL: c.baseURL + "/manga/" + url.PathEscape(id),
			CoverURL: imageValue(item["image"]),
		})
	}
	return results, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	id, err := extractID(rawURL)
	if err != nil {
		return model.Manga{}, nil, err
	}
	data, err := c.getJSON(ctx, c.apiURL+"/"+url.PathEscape(id))
	if err != nil {
		return model.Manga{}, nil, err
	}
	item := asMap(data["response"])
	if len(item) == 0 {
		return model.Manga{}, nil, fmt.Errorf("Desu API не вернул данные тайтла %s", id)
	}
	title := first(item, "russian", "name")
	manga := model.Manga{
		Slug: id,
		Title: title,
		OriginalTitle: stringValue(item["name"]),
		Description: stringValue(item["description"]),
		Source: c.Name(),
		URL: rawURL,
		CoverURL: imageValue(item["image"]),
	}
	chapterData := asMap(item["chapters"])
	chapterItems := asSlice(chapterData["list"])
	chapters := make([]model.Chapter, 0, len(chapterItems))
	for _, raw := range chapterItems {
		ch := asMap(raw)
		chID := stringValue(ch["id"])
		number := stringValue(ch["ch"])
		if chID == "" || number == "" {
			continue
		}
		chapters = append(chapters, model.Chapter{
			ID: int64(numberValue(ch["id"])),
			Volume: stringValue(ch["vol"]),
			Number: number,
			Name: stringValue(ch["title"]),
		})
	}
	// The catalog commonly presents newest chapters first.
	for left, right := 0, len(chapters)-1; left < right; left, right = left+1, right-1 {
		chapters[left], chapters[right] = chapters[right], chapters[left]
	}
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, manga model.Manga, chapter model.Chapter) ([]string, error) {
	if chapter.ID == 0 {
		return nil, fmt.Errorf("у главы %s отсутствует ID Desu", chapter.Number)
	}
	endpoint := c.apiURL + "/" + url.PathEscape(manga.Slug) + "/chapter/" + strconv.FormatInt(chapter.ID, 10)
	data, err := c.getJSON(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	payload := asMap(data["response"])
	pages := asMap(payload["pages"])
	items := asSlice(pages["list"])
	out := make([]string, 0, len(items))
	for _, raw := range items {
		page := asMap(raw)
		img := stringValue(page["img"])
		if img != "" {
			out = append(out, absolute(c.baseURL, img))
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("Desu API не вернул страницы главы %s", chapter.Number)
	}
	return out, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	if referer == "" {
		referer = c.baseURL + "/"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Referer", referer)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return nil, "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Desu CDN: HTTP %d", resp.StatusCode)
	}
	return body, resp.Header.Get("Content-Type"), nil
}

func (c *Client) getJSON(ctx context.Context, rawURL string) (map[string]any, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", c.baseURL+"/")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Desu API: HTTP %d (возможно, сайт недоступен или требует браузерной проверки)", resp.StatusCode)
	}
	var data map[string]any
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, fmt.Errorf("Desu API: неверный JSON: %w", err)
	}
	return data, nil
}

func extractID(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" || parts[len(parts)-1] == "manga" {
		return "", fmt.Errorf("ссылка должна вести на конкретный тайтл Desu")
	}
	return parts[len(parts)-1], nil
}

func imageValue(value any) string {
	item := asMap(value)
	if raw := first(item, "original", "preview", "url"); raw != "" {
		return absolute("https://desu.uno", raw)
	}
	return ""
}

func first(item map[string]any, keys ...string) string {
	for _, key := range keys {
		if v := stringValue(item[key]); v != "" {
			return v
		}
	}
	return ""
}

func stringValue(value any) string {
	switch v := value.(type) {
	case string:
		return strings.TrimSpace(v)
	case float64:
		return strconv.FormatInt(int64(v), 10)
	case json.Number:
		return v.String()
	default:
		return ""
	}
}

func numberValue(value any) int64 {
	switch v := value.(type) {
	case float64:
		return int64(v)
	case string:
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	default:
		return 0
	}
}

func asMap(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	return nil
}

func asSlice(value any) []any {
	if result, ok := value.([]any); ok {
		return result
	}
	return nil
}

func absolute(base, raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	b, _ := url.Parse(base)
	return b.ResolveReference(u).String()
}
