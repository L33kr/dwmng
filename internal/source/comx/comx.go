package comx

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const defaultBaseURL = "https://com-x.life"

var (
	anchorRE = regexp.MustCompile("(?is)<a\\b([^>]*)>(.*?)</a\\s*>")
	hrefRE = regexp.MustCompile("(?is)\\bhref\\s*=\\s*(?:\"([^\"]*)\"|'([^']*)'|([^\\s>]+))")
	tagsRE = regexp.MustCompile("(?s)<[^>]*>")
	spaceRE = regexp.MustCompile("\\s+")
	slugRE = regexp.MustCompile("^\\d+-[^/?#]+$")
	volumeTitleRE = regexp.MustCompile("(?i)^\\s*(?:том\\s+)?(\\d+)\\s*-\\s*(\\d+(?:\\.\\d+)?)")
)

type Client struct {
	http    *http.Client
	baseURL string
}

type pageData struct {
	NewsID int64    `json:"news_id"`
	Title  string   `json:"title"`
	Host   string   `json:"host"`
	Images []string `json:"images"`
}

type chapterData struct {
	ID     int64       `json:"id"`
	Posi   int64       `json:"posi"`
	Number interface{} `json:"number"`
	Volume interface{} `json:"volume"`
	Title  string      `json:"title"`
}

type titleData struct {
	NewsID   int64         `json:"news_id"`
	Title    string        `json:"title"`
	Chapters []chapterData `json:"chapters"`
}

func New() *Client { return NewAt(defaultBaseURL) }

func NewAt(base string) *Client {
	base = strings.TrimRight(base, "/")
	if base == "" { base = defaultBaseURL }
	return &Client{http: &http.Client{Timeout: 45 * time.Second}, baseURL: base}
}

func (c *Client) Name() string { return "Com-X" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	q := url.Values{}
	q.Set("do", "search")
	q.Set("subaction", "search")
	q.Set("story", query)

	// Try the common public search route first, then fall back to the root search handlers.
	candidates := []struct {
		method string
		url string
		body io.Reader
		contentType string
	}{
		{method: http.MethodGet, url: c.baseURL + "/search/" + url.PathEscape(query)},
		{method: http.MethodGet, url: c.baseURL + "/search/" + url.PathEscape(query) + "/"},
		{method: http.MethodGet, url: c.baseURL + "/?" + q.Encode()},
		{method: http.MethodPost, url: c.baseURL + "/", body: strings.NewReader(q.Encode()), contentType: "application/x-www-form-urlencoded"},
	}
	var lastErr error
	for _, candidate := range candidates {
		body, _, err := c.request(ctx, candidate.method, candidate.url, candidate.body, c.baseURL + "/", candidate.contentType)
		if err != nil {
			lastErr = err
			continue
		}
		if isChallenge(string(body)) {
			return nil, fmt.Errorf("Com-X: сайт вернул браузерную проверку; dwmng не обходит CAPTCHA и антибот-защиту")
		}
		results := c.parseSearchResults(body)
		if len(results) > 0 {
			return results, nil
		}
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, nil
}

func (c *Client) parseSearchResults(body []byte) []model.Manga {
	results := make([]model.Manga, 0)
	seen := make(map[string]bool)
	for _, match := range anchorRE.FindAllSubmatch(body, -1) {
		hrefMatch := hrefRE.FindSubmatch(match[1])
		if len(hrefMatch) == 0 {
			continue
		}
		href := firstGroup(hrefMatch[1:])
		slug, canonical, ok := c.parseTitleURL(href)
		if !ok || seen[slug] {
			continue
		}
		title := cleanText(string(match[2]))
		if title == "" {
			continue
		}
		seen[slug] = true
		results = append(results, model.Manga{Slug: slug, Title: title, Source: c.Name(), URL: canonical})
	}
	return results
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	slug, canonical, ok := c.parseTitleURL(rawURL)
	if !ok {
		return model.Manga{}, nil, fmt.Errorf("Com-X: ссылка должна вести на страницу тайтла вида /12345-title.html")
	}
	body, _, err := c.request(ctx, http.MethodGet, canonical, nil, c.baseURL+"/", "")
	if err != nil { return model.Manga{}, nil, err }
	rawData, err := extractData(body)
	if err != nil {
		if isChallenge(string(body)) {
			return model.Manga{}, nil, fmt.Errorf("Com-X: сайт вернул браузерную проверку; dwmng не обходит CAPTCHA и антибот-защиту")
		}
		return model.Manga{}, nil, err
	}
	var data titleData
	if err := json.Unmarshal(rawData, &data); err != nil {
		return model.Manga{}, nil, fmt.Errorf("Com-X: не удалось разобрать список глав: %w", err)
	}
	if data.NewsID == 0 { return model.Manga{}, nil, fmt.Errorf("Com-X: в данных тайтла отсутствует news_id") }
	title := strings.TrimSpace(data.Title)
	if title == "" { title = slug }
	manga := model.Manga{Slug: slug, Title: title, Source: c.Name(), URL: canonical}

	chapters := make([]model.Chapter, 0, len(data.Chapters))
	for _, item := range data.Chapters {
		if item.ID == 0 { continue }
		number := numberString(item.Number)
		volume := integerString(item.Volume)
		parsedVolume, parsedNumber := parseVolumeAndNumber(item.Title)
		if volume == "" { volume = parsedVolume }
		if number == "" { number = parsedNumber }
		if number == "" { number = strconv.FormatInt(item.Posi, 10) }
		chapters = append(chapters, model.Chapter{
			ID: item.ID, Volume: volume, Number: number, Name: strings.TrimSpace(item.Title),
			URL: fmt.Sprintf("%s/reader/%d/%d", c.baseURL, data.NewsID, item.ID),
		})
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		if cmp := compareNumber(chapters[i].Volume, chapters[j].Volume); cmp != 0 { return cmp < 0 }
		return compareNumber(chapters[i].Number, chapters[j].Number) < 0
	})
	if len(chapters) == 0 { return manga, nil, fmt.Errorf("Com-X: на странице тайтла не найдено глав") }
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, _ model.Manga, chapter model.Chapter) ([]string, error) {
	if chapter.ID == 0 { return nil, fmt.Errorf("Com-X: у главы %s отсутствует ID", chapter.Number) }
	body, _, err := c.request(ctx, http.MethodGet, chapter.URL, nil, c.baseURL+"/", "")
	if err != nil { return nil, err }
	rawData, err := extractData(body)
	if err != nil {
		if isChallenge(string(body)) { return nil, fmt.Errorf("Com-X: сайт вернул браузерную проверку на странице главы") }
		return nil, err
	}
	var data pageData
	if err := json.Unmarshal(rawData, &data); err != nil {
		return nil, fmt.Errorf("Com-X: не удалось разобрать страницы главы %s: %w", chapter.Number, err)
	}
	if len(data.Images) == 0 { return nil, fmt.Errorf("Com-X: глава %s не содержит изображений", chapter.Number) }
	host := strings.TrimSpace(data.Host)
	if host == "" { host = "img.com-x.life" }
	if !strings.Contains(host, "://") { host = "https://" + strings.TrimPrefix(host, "//") }
	pages := make([]string, 0, len(data.Images))
	for _, image := range data.Images {
		image = strings.TrimSpace(image)
		if image == "" { continue }
		if strings.HasPrefix(image, "//") {
			image = "https:" + image
		} else if !strings.HasPrefix(image, "http://") && !strings.HasPrefix(image, "https://") {
			image = strings.TrimRight(host, "/") + "/comix/" + strings.TrimLeft(image, "/")
		}
		pages = append(pages, image)
	}
	if len(pages) == 0 { return nil, fmt.Errorf("Com-X: не удалось получить URL страниц главы %s", chapter.Number) }
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	if referer == "" { referer = c.baseURL + "/" }
	return c.request(ctx, http.MethodGet, rawURL, nil, referer, "")
}

func (c *Client) request(ctx context.Context, method, rawURL string, body io.Reader, referer, contentType string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil { return nil, "", err }
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/124.0 Safari/537.36 dwmng")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,image/avif,image/webp,image/apng,*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	req.Header.Set("Referer", referer)
	if contentType != "" { req.Header.Set("Content-Type", contentType) }
	if cookie := strings.TrimSpace(os.Getenv("DWMNG_COOKIE")); cookie != "" {
		target, _ := url.Parse(rawURL)
		base, _ := url.Parse(c.baseURL)
		if target != nil && base != nil && strings.EqualFold(target.Hostname(), base.Hostname()) {
			req.Header.Set("Cookie", cookie)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil { return nil, "", fmt.Errorf("Com-X: запрос к %s: %w", req.URL.Host, err) }
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil { return nil, "", err }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Com-X: HTTP %d от %s (возможно, сайт требует доступ через браузер)", resp.StatusCode, resp.Request.URL.Host)
	}
	if len(data) == 0 { return nil, "", fmt.Errorf("Com-X: пустой ответ от %s", resp.Request.URL.Host) }
	return data, resp.Header.Get("Content-Type"), nil
}

func (c *Client) parseTitleURL(raw string) (slug, canonical string, ok bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil { return "", "", false }
	if u.IsAbs() {
		host := strings.ToLower(u.Hostname())
		if host != "com-x.life" && !strings.HasSuffix(host, ".com-x.life") { return "", "", false }
	}
	name := strings.TrimSuffix(path.Base(u.Path), ".html")
	if !slugRE.MatchString(name) { return "", "", false }
	return name, c.baseURL + "/" + name + ".html", true
}

func extractData(page []byte) (json.RawMessage, error) {
	src := string(page)
	marker := strings.Index(src, "__DATA__")
	if marker < 0 { return nil, fmt.Errorf("Com-X: на странице не найден window.__DATA__") }
	start := strings.Index(src[marker:], "{")
	if start < 0 { return nil, fmt.Errorf("Com-X: найден __DATA__, но JSON-объект отсутствует") }
	start += marker
	end := balancedObjectEnd(src, start)
	if end < 0 { return nil, fmt.Errorf("Com-X: JSON в window.__DATA__ оборван") }
	return json.RawMessage(src[start:end]), nil
}

func balancedObjectEnd(src string, start int) int {
	depth, inString, escaped := 0, false, false
	for i := start; i < len(src); i++ {
		ch := src[i]
		if inString {
			switch {
			case escaped: escaped = false
			case ch == '\\': escaped = true
			case ch == '"': inString = false
			}
			continue
		}
		switch ch {
		case '"': inString = true
		case '{': depth++
		case '}':
			depth--
			if depth == 0 { return i + 1 }
		}
	}
	return -1
}

func cleanText(value string) string {
	value = tagsRE.ReplaceAllString(value, " ")
	value = html.UnescapeString(value)
	return strings.TrimSpace(spaceRE.ReplaceAllString(value, " "))
}

func firstGroup(groups [][]byte) string {
	for _, group := range groups {
		if len(group) > 0 { return string(group) }
	}
	return ""
}

func numberString(value interface{}) string {
	switch v := value.(type) {
	case json.Number: return v.String()
	case string: return strings.TrimSpace(v)
	case float64: return strconv.FormatFloat(v, 'f', -1, 64)
	default: return ""
	}
}

func integerString(value interface{}) string {
	raw := numberString(value)
	if raw == "" { return "" }
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil { return "" }
	return strconv.FormatInt(int64(f), 10)
}

func parseVolumeAndNumber(title string) (string, string) {
	match := volumeTitleRE.FindStringSubmatch(strings.TrimSpace(title))
	if len(match) < 3 { return "", "" }
	return match[1], match[2]
}

func compareNumber(a, b string) int {
	af, ae := strconv.ParseFloat(strings.TrimSpace(a), 64)
	bf, be := strconv.ParseFloat(strings.TrimSpace(b), 64)
	if ae == nil && be == nil {
		if af < bf { return -1 }
		if af > bf { return 1 }
		return 0
	}
	return strings.Compare(strings.ToLower(a), strings.ToLower(b))
}

func isChallenge(page string) bool {
	lower := strings.ToLower(page)
	return strings.Contains(lower, "targeturl") || strings.Contains(lower, "just a moment") ||
		strings.Contains(lower, "cf-chl-") || (strings.Contains(lower, "/_v") && !strings.Contains(page, "__DATA__"))
}
