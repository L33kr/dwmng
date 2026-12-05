package mangalib

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const (
	apiBase   = "https://api.cdnlibs.org/api"
	siteURL   = "https://mangalib.me/"
	siteID    = 1
	maxBody   = 64 << 20
	apiDelay  = 650 * time.Millisecond
	userAgent = "dwmng/0.1 (+https://github.com/L33kr/dwmng)"
)

type Client struct {
	http      *http.Client
	token     string
	mu        sync.Mutex
	nextAPIAt time.Time
	servers   []imageServer
	serversMu sync.Mutex
}

type envelope[T any] struct {
	Data T `json:"data"`
	Meta struct {
		HasNext bool `json:"has_next_page"`
	} `json:"meta"`
}

type imageServer struct {
	ID      string `json:"id"`
	URL     string `json:"url"`
	SiteIDs []int  `json:"site_ids"`
}

type apiManga struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	RusName string `json:"rus_name"`
	EngName string `json:"eng_name"`
	Slug    string `json:"slug_url"`
	Summary json.RawMessage `json:"summary"`
	Cover   struct {
		Default string `json:"default"`
	} `json:"cover"`
	Authors []struct {
		Name    string `json:"name"`
		RusName string `json:"rus_name"`
	} `json:"authors"`
}

type apiChapter struct {
	ID       int64  `json:"id"`
	Volume   string `json:"volume"`
	Number   string `json:"number"`
	Name     string `json:"name"`
	Branches []struct {
		ID       int64  `json:"id"`
		BranchID *int64 `json:"branch_id"`
	} `json:"branches"`
}

type apiPage struct {
	URL string `json:"url"`
}

type apiChapterPages struct {
	Pages []apiPage `json:"pages"`
}

type richNode struct {
	Type    string     `json:"type"`
	Text    string     `json:"text"`
	Content []richNode `json:"content"`
}

var slugPattern = regexp.MustCompile(`(?:^|/)([0-9]+--[A-Za-z0-9_-]+)(?:[/?#]|$)`)

func New() *Client {
	return &Client{
		http:  &http.Client{Timeout: 90 * time.Second},
		token: strings.TrimSpace(os.Getenv("MANGALIB_TOKEN")),
	}
}

func (c *Client) Name() string { return "MangaLib" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	q := url.Values{}
	q.Set("q", query)
	q.Add("site_id[]", strconv.Itoa(siteID))
	var result envelope[[]apiManga]
	if err := c.apiGet(ctx, "/manga", q, &result); err != nil {
		return nil, err
	}
	out := make([]model.Manga, 0, len(result.Data))
	for _, item := range result.Data {
		out = append(out, toManga(item))
	}
	return out, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	match := slugPattern.FindStringSubmatch(rawURL)
	if len(match) != 2 {
		return model.Manga{}, nil, fmt.Errorf("не удалось извлечь slug MangaLib из ссылки")
	}
	slug := match[1]
	q := url.Values{}
	for _, field := range []string{"summary", "authors", "artists", "genres", "otherNames"} {
		q.Add("fields[]", field)
	}
	var mangaResp envelope[apiManga]
	if err := c.apiGet(ctx, "/manga/"+url.PathEscape(slug), q, &mangaResp); err != nil {
		return model.Manga{}, nil, err
	}
	manga := toManga(mangaResp.Data)
	if manga.Title == "" {
		return model.Manga{}, nil, fmt.Errorf("MangaLib API не вернул название тайтла")
	}
	manga.Slug, manga.URL = slug, rawURL

	var chapterResp envelope[[]apiChapter]
	if err := c.apiGet(ctx, "/manga/"+url.PathEscape(slug)+"/chapters", nil, &chapterResp); err != nil {
		return model.Manga{}, nil, err
	}
	chapters := make([]model.Chapter, 0, len(chapterResp.Data))
	for _, ch := range chapterResp.Data {
		item := model.Chapter{ID: ch.ID, Volume: ch.Volume, Number: ch.Number, Name: ch.Name}
		if len(ch.Branches) > 0 && ch.Branches[0].BranchID != nil {
			item.BranchID = *ch.Branches[0].BranchID
		}
		chapters = append(chapters, item)
	}
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, manga model.Manga, chapter model.Chapter) ([]string, error) {
	q := url.Values{}
	q.Set("volume", chapter.Volume)
	q.Set("number", chapter.Number)
	if chapter.BranchID > 0 {
		q.Set("branch_id", strconv.FormatInt(chapter.BranchID, 10))
	}
	var response envelope[apiChapterPages]
	if err := c.apiGet(ctx, "/manga/"+url.PathEscape(manga.Slug)+"/chapter", q, &response); err != nil {
		return nil, err
	}
	pages := make([]string, 0, len(response.Data.Pages))
	for _, page := range response.Data.Pages {
		if page.URL != "" {
			pages = append(pages, page.URL)
		}
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("глава %s не содержит доступных страниц (она может быть удалена, платная или требовать авторизации)", chapter.Number)
	}
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, _ string) ([]byte, string, error) {
	if strings.HasPrefix(rawURL, "//") {
		rawURL = "https:" + rawURL
	}
	if parsed, err := url.Parse(rawURL); err == nil && parsed.IsAbs() {
		return c.fetchImageURL(ctx, rawURL)
	}
	servers, err := c.imageServers(ctx)
	if err != nil {
		return nil, "", err
	}
	var lastErr error
	for _, server := range servers {
		full := strings.TrimRight(server, "/") + "/" + strings.TrimLeft(rawURL, "/")
		data, contentType, err := c.fetchImageURL(ctx, full)
		if err == nil {
			return data, contentType, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, "", ctx.Err()
		}
	}
	return nil, "", fmt.Errorf("все CDN-серверы MangaLib вернули ошибку: %w", lastErr)
}

func (c *Client) imageServers(ctx context.Context) ([]string, error) {
	c.serversMu.Lock()
	defer c.serversMu.Unlock()
	if len(c.servers) > 0 {
		return c.servers, nil
	}
	q := url.Values{}
	q.Add("fields[]", "imageServers")
	var response envelope[struct {
		ImageServers []imageServer `json:"imageServers"`
	}]
	if err := c.apiGet(ctx, "/constants", q, &response); err != nil {
		return nil, err
	}
	priority := []string{"main", "secondary", "download", "compress"}
	seen := map[string]bool{}
	for _, name := range priority {
		for _, server := range response.Data.ImageServers {
			if server.ID != name || strings.TrimSpace(server.URL) == "" || seen[server.URL] {
				continue
			}
			for _, id := range server.SiteIDs {
				if id == siteID {
					c.servers = append(c.servers, strings.TrimRight(server.URL, "/"))
					seen[server.URL] = true
					break
				}
			}
		}
	}
	if len(c.servers) == 0 {
		return nil, errors.New("MangaLib API не вернул список CDN-серверов изображений")
	}
	return c.servers, nil
}

func (c *Client) apiGet(ctx context.Context, endpoint string, query url.Values, target any) error {
	u := apiBase + endpoint
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	data, _, err := c.request(ctx, u, true, "")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return fmt.Errorf("не удалось разобрать ответ MangaLib API: %w", err)
	}
	return nil
}

func (c *Client) fetchImageURL(ctx context.Context, rawURL string) ([]byte, string, error) {
	return c.request(ctx, rawURL, false, siteURL)
}

func (c *Client) request(ctx context.Context, rawURL string, isAPI bool, referer string) ([]byte, string, error) {
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		if isAPI {
			if err := c.waitAPI(ctx); err != nil {
				return nil, "", err
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return nil, "", err
		}
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Referer", siteURL)
		if referer != "" {
			req.Header.Set("Referer", referer)
		}
		if isAPI {
			req.Header.Set("Accept", "application/json")
			req.Header.Set("Site-Id", strconv.Itoa(siteID))
			if c.token != "" {
				req.Header.Set("Authorization", "Bearer "+c.token)
			}
		}
		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = err
		} else {
			body, readErr := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
			resp.Body.Close()
			if readErr != nil {
				lastErr = readErr
			} else if len(body) > maxBody {
				lastErr = errors.New("ответ превышает лимит 64 MiB")
			} else if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return body, resp.Header.Get("Content-Type"), nil
			} else {
				lastErr = fmt.Errorf("HTTP %d от %s", resp.StatusCode, resp.Request.URL.Host)
				if resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode < 500 {
					if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusUnauthorized {
						return nil, "", fmt.Errorf("%w; проверьте доступность главы и авторизацию на сайте", lastErr)
					}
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
	return nil, "", fmt.Errorf("запрос не удался после повторов: %w", lastErr)
}

func (c *Client) waitAPI(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	wait := time.Until(c.nextAPIAt)
	if wait < 0 {
		wait = 0
	}
	c.nextAPIAt = now.Add(wait + apiDelay)
	c.mu.Unlock()
	if wait <= 0 {
		return nil
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func toManga(item apiManga) model.Manga {
	title := item.RusName
	if title == "" {
		title = item.Name
	}
	if title == "" {
		title = item.EngName
	}
	var authors []string
	for _, author := range item.Authors {
		name := author.RusName
		if name == "" {
			name = author.Name
		}
		if name != "" {
			authors = append(authors, name)
		}
	}
	return model.Manga{
		Slug: item.Slug, Title: title, OriginalTitle: item.Name, Description: richText(item.Summary),
		Authors: authors, CoverURL: item.Cover.Default, Source: "MangaLib",
		URL: siteURL + "ru/manga/" + item.Slug,
	}
}

func richText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return strings.TrimSpace(plain)
	}
	var node richNode
	if json.Unmarshal(raw, &node) != nil {
		return ""
	}
	var b strings.Builder
	var render func(richNode)
	render = func(n richNode) {
		if n.Type == "text" {
			b.WriteString(n.Text)
			return
		}
		if n.Type == "hardBreak" {
			b.WriteByte('\n')
			return
		}
		for _, child := range n.Content {
			render(child)
		}
		if n.Type == "paragraph" || n.Type == "heading" {
			b.WriteByte('\n')
		}
	}
	render(node)
	return strings.TrimSpace(b.String())
}

func ContentExtension(contentType, rawURL string) string {
	if mediaType, _, err := mime.ParseMediaType(contentType); err == nil {
		switch mediaType {
		case "image/jpeg":
			return ".jpg"
		case "image/png":
			return ".png"
		case "image/webp":
			return ".webp"
		case "image/gif":
			return ".gif"
		case "image/avif":
			return ".avif"
		}
	}
	ext := strings.ToLower(path.Ext(rawURL))
	if len(ext) > 8 || ext == "" {
		return ".img"
	}
	return ext
}
