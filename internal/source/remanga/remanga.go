package remanga

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const (
	baseURL = "https://remanga.org"
	apiURL  = "https://api.remanga.org/api/v2"
	userAgent = "dwmng/0.2 (+https://github.com/L33kr/dwmng)"
)

type Client struct {
	http *http.Client
	token string
	mu sync.Mutex
	next time.Time
}

func New() *Client {
	return &Client{
		http: &http.Client{Timeout: 45 * time.Second},
		token: strings.TrimSpace(os.Getenv("REMANGA_TOKEN")),
	}
}

func (c *Client) Name() string { return "ReManga" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	q := url.Values{}
	q.Set("query", query)
	q.Set("count", "30")
	q.Set("field", "titles")
	q.Set("page", "1")
	data, err := c.getJSON(ctx, apiURL+"/search/?"+q.Encode(), "")
	if err != nil {
		return nil, err
	}
	items := listValue(data)
	results := make([]model.Manga, 0, len(items))
	for _, raw := range items {
		item := mapValue(raw)
		if len(item) == 0 {
			continue
		}
		slug := firstString(item, "dir", "slug", "id")
		if slug == "" {
			continue
		}
		title := firstString(item, "main_name", "secondary_name", "rus_name", "en_name", "name")
		if title == "" {
			continue
		}
		results = append(results, model.Manga{
			Slug: slug, Title: title, Source: c.Name(),
			URL: baseURL + "/manga/" + url.PathEscape(slug),
			CoverURL: coverURL(item),
		})
	}
	return results, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	slug, err := extractSlug(rawURL)
	if err != nil {
		return model.Manga{}, nil, err
	}
	data, err := c.getJSON(ctx, apiURL+"/titles/"+url.PathEscape(slug)+"/", "")
	if err != nil {
		return model.Manga{}, nil, err
	}
	titleData := objectPayload(data)
	if len(titleData) == 0 {
		return model.Manga{}, nil, fmt.Errorf("ReManga не вернул данные тайтла %q", slug)
	}
	title := firstString(titleData, "main_name", "rus_name", "secondary_name", "name")
	if title == "" {
		title = slug
	}
	manga := model.Manga{
		Slug: slug, Title: title, Source: c.Name(), URL: rawURL,
		OriginalTitle: firstString(titleData, "secondary_name", "en_name"),
		Description: stripHTML(firstString(titleData, "description")),
		CoverURL: coverURL(titleData),
	}
	if branches := sliceValue(titleData["branches"]); len(branches) > 0 {
		branchID := firstString(mapValue(branches[0]), "id")
		if branchID != "" {
			chapters, err := c.loadChapters(ctx, branchID)
			if err != nil {
				return manga, nil, err
			}
			return manga, chapters, nil
		}
	}
	return manga, nil, fmt.Errorf("у тайтла %q нет доступной ветки перевода", title)
}

func (c *Client) loadChapters(ctx context.Context, branchID string) ([]model.Chapter, error) {
	var chapters []model.Chapter
	for page := 1; page <= 10; page++ {
		q := url.Values{}
		q.Set("branch_id", branchID)
		q.Set("page", strconv.Itoa(page))
		q.Set("count", "500")
		q.Set("ordering", "-index")
		q.Set("user_data", "1")
		data, err := c.getJSON(ctx, apiURL+"/titles/chapters/?"+q.Encode(), "")
		if err != nil {
			if page == 1 {
				return nil, err
			}
			break
		}
		items := listValue(data)
		if len(items) == 0 {
			break
		}
		for _, raw := range items {
			item := mapValue(raw)
			if len(item) == 0 || boolValue(item["is_published"]) == false && hasKey(item, "is_published") {
				continue
			}
			// Paid chapters are omitted unless the API says they are currently free.
			if boolValue(item["is_paid"]) && !boolValue(item["is_bought"]) && !boolValue(item["is_free_today"]) {
				continue
			}
			id := firstString(item, "id")
			number := firstString(item, "chapter", "number")
			if id == "" || number == "" {
				continue
			}
			chapter := model.Chapter{
				ID: int64Value(item["id"]),
				Volume: firstString(item, "tome", "volume"),
				Number: number,
				Name: firstString(item, "name"),
				URL: apiURL + "/titles/chapters/" + id + "/",
			}
			chapters = append(chapters, chapter)
		}
		if next := firstString(data, "next"); next == "" || next == "null" {
			break
		}
	}
	// The catalog endpoint returns newest first; restore natural reading order.
	for left, right := 0, len(chapters)-1; left < right; left, right = left+1, right-1 {
		chapters[left], chapters[right] = chapters[right], chapters[left]
	}
	return chapters, nil
}

func (c *Client) Pages(ctx context.Context, _ model.Manga, chapter model.Chapter) ([]string, error) {
	if chapter.URL == "" {
		return nil, fmt.Errorf("у главы %s отсутствует API URL", chapter.Number)
	}
	data, err := c.getJSON(ctx, chapter.URL, baseURL+"/")
	if err != nil {
		return nil, err
	}
	payload := objectPayload(data)
	rawPages := sliceValue(payload["pages"])
	var pages []string
	for _, raw := range rawPages {
		if nested, ok := raw.([]any); ok {
			for _, nestedPage := range nested {
				if link := firstString(mapValue(nestedPage), "link", "url"); link != "" {
					pages = append(pages, absoluteURL(baseURL, link))
				}
			}
			continue
		}
		if link := firstString(mapValue(raw), "link", "url"); link != "" {
			pages = append(pages, absoluteURL(baseURL, link))
		}
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("ReManga не вернул страницы главы %s", chapter.Number)
	}
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	return c.request(ctx, rawURL, referer, false)
}

func (c *Client) getJSON(ctx context.Context, rawURL, referer string) (map[string]any, error) {
	body, _, err := c.request(ctx, rawURL, referer, true)
	if err != nil {
		return nil, err
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("ReManga: неверный JSON: %w", err)
	}
	return parsed, nil
}

func (c *Client) request(ctx context.Context, rawURL, referer string, api bool) ([]byte, string, error) {
	if referer == "" {
		referer = baseURL + "/"
	}
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if api {
			if err := c.wait(ctx); err != nil {
				return nil, "", err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json,image/avif,image/webp,image/apng,*/*")
		req.Header.Set("Accept-Language", "ru,en;q=0.8")
		req.Header.Set("Referer", referer)
		if api && c.token != "" {
			req.Header.Set("Authorization", "Bearer "+c.token)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
			resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
			} else if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return body, resp.Header.Get("Content-Type"), nil
			} else {
				lastErr = fmt.Errorf("HTTP %d от %s", resp.StatusCode, resp.Request.URL.Host)
				if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
					return nil, "", fmt.Errorf("%w; ReManga может требовать авторизацию или проверку браузером", lastErr)
				}
				if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
					return nil, "", lastErr
				}
			}
		}
		if attempt < 3 {
			delay := time.Duration(1<<attempt) * time.Second
			select {
			case <-ctx.Done():
				return nil, "", ctx.Err()
			case <-time.After(delay):
			}
		}
	}
	return nil, "", fmt.Errorf("ReManga: запрос не удался: %w", lastErr)
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	delay := time.Until(c.next)
	if delay < 0 {
		delay = 0
	}
	c.next = now.Add(delay + 350*time.Millisecond)
	c.mu.Unlock()
	if delay <= 0 {
		return nil
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func listValue(data map[string]any) []any {
	if results, ok := data["results"]; ok {
		return sliceValue(results)
	}
	if content, ok := data["content"]; ok {
		if nested := mapValue(content); len(nested) > 0 {
			if results, ok := nested["results"]; ok {
				return sliceValue(results)
			}
			if results, ok := nested["content"]; ok {
				return sliceValue(results)
			}
		}
		return sliceValue(content)
	}
	return nil
}

func objectPayload(data map[string]any) map[string]any {
	if item := mapValue(data["content"]); len(item) > 0 {
		return item
	}
	if item := mapValue(data["results"]); len(item) > 0 {
		return item
	}
	return data
}

func coverURL(item map[string]any) string {
	for _, key := range []string{"cover", "img", "image"} {
		cover := mapValue(item[key])
		if len(cover) > 0 {
			if value := firstString(cover, "mid", "high", "default", "thumbnail", "low", "original", "preview"); value != "" {
				return absoluteURL(baseURL, value)
			}
		}
	}
	return ""
}

func firstString(item map[string]any, keys ...string) string {
	for _, key := range keys {
		value := item[key]
		switch v := value.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		case float64:
			return strconv.FormatInt(int64(v), 10)
		case json.Number:
			return v.String()
		}
	}
	return ""
}

func boolValue(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case float64:
		return v != 0
	case string:
		return v == "true" || v == "1"
	default:
		return false
	}
}

func hasKey(item map[string]any, key string) bool {
	_, ok := item[key]
	return ok
}

func int64Value(value any) int64 {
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

func mapValue(value any) map[string]any {
	if result, ok := value.(map[string]any); ok {
		return result
	}
	return nil
}

func sliceValue(value any) []any {
	if result, ok := value.([]any); ok {
		return result
	}
	return nil
}

func extractSlug(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", err
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 || parts[len(parts)-1] == "" {
		return "", fmt.Errorf("не удалось извлечь идентификатор ReManga из ссылки")
	}
	slug := parts[len(parts)-1]
	if slug == "manga" || slug == "title" || slug == "titles" {
		return "", fmt.Errorf("ссылка ReManga должна вести на конкретный тайтл")
	}
	return slug, nil
}

func absoluteURL(base, raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	b, _ := url.Parse(base)
	return b.ResolveReference(u).String()
}

func stripHTML(raw string) string {
	value := strings.ReplaceAll(raw, "<br>", "\n")
	value = strings.ReplaceAll(value, "<br/>", "\n")
	value = strings.ReplaceAll(value, "</p>", "\n")
	var b strings.Builder
	inTag := false
	for _, r := range value {
		if r == '<' {
			inTag = true
			continue
		}
		if r == '>' {
			inTag = false
			continue
		}
		if !inTag {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

var _ = errors.Is
