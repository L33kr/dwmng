package desu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const userAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

var (
	cardRE = regexp.MustCompile(`(?is)<li\b[^>]*class=["'][^"']*AniMangaSearchCard[^"']*["'][^>]*>(.*?)</li\s*>`)
	linkRE = regexp.MustCompile(`(?is)<a\b[^>]*class=["'][^"']*AniMangaSearchCard__link[^"']*["'][^>]*>`)
	titleRE = regexp.MustCompile(`(?is)<[^>]*class=["'][^"']*AniMangaSearchCard__title[^"']*["'][^>]*>(.*?)</[^>]+>`)
	subtitleRE = regexp.MustCompile(`(?is)<[^>]*class=["'][^"']*AniMangaSearchCard__subtitle[^"']*["'][^>]*>(.*?)</[^>]+>`)
	coverRE = regexp.MustCompile(`(?is)<img\b[^>]*class=["'][^"']*AniMangaSearchCard__cover[^"']*["'][^>]*>`)
	tagRE = regexp.MustCompile(`(?s)<[^>]*>`)
	attrRE = regexp.MustCompile(`(?is)([a-z_:][a-z0-9_:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

type Client struct {
	http *http.Client
	baseURL string
	apiURL string
}

type searchResponse struct { TemplateHTML string `json:"templateHtml"` }
type mangaResponse struct { Manga mangaDTO `json:"manga"` }
type mangaDTO struct {
	ID int64 `json:"id"`
	Name string `json:"name"`
	Russian string `json:"russian"`
	Description string `json:"description"`
	Cover coverDTO `json:"cover"`
	Authors []personDTO `json:"authors"`
}
type coverDTO struct { Preview string `json:"preview"` }
type personDTO struct { Name string `json:"name"` }
type chaptersResponse struct { Chapters []chapterDTO `json:"chapters"` }
type chapterDTO struct {
	ID int64 `json:"id"`
	Volume string `json:"volume"`
	Number string `json:"number"`
	Title string `json:"title"`
	PublishDate int64 `json:"publish_date"`
	ViewURL string `json:"view_url"`
}
type chapterResponse struct {
	Chapter struct {
		Pages []struct { URL string `json:"url"` } `json:"pages"`
	} `json:"chapter"`
}

func New() *Client { return NewAt("https://desu.uno") }

func NewAt(base string) *Client {
	base = strings.TrimRight(base, "/")
	return &Client{
		http: &http.Client{Timeout: 45 * time.Second},
		baseURL: base,
		apiURL: base + "/api/manga",
	}
}

func (c *Client) Name() string { return "Desu.Uno" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	form := url.Values{
		"q": {query},
		"type": {"manga"},
		"_xfToken": {""},
		"_xfRequestUri": {"/manga/"},
		"_xfNoRedirect": {"1"},
		"_xfResponseType": {"json"},
	}
	body, _, err := c.request(ctx, http.MethodPost, c.baseURL+"/manga/search/", strings.NewReader(form.Encode()), "/manga/", true)
	if err != nil { return nil, err }
	var response searchResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("Desu.Uno: неверный JSON поиска: %w", err)
	}

	results := make([]model.Manga, 0)
	seen := make(map[string]bool)
	for _, card := range cardRE.FindAllStringSubmatch(response.TemplateHTML, -1) {
		if len(card) < 2 { continue }
		link := linkRE.FindString(card[1])
		href := attribute(link, "href")
		id := idFromPath(href)
		if id == "" || seen[id] { continue }
		title := cleanText(firstSubmatch(titleRE, card[1]))
		original := cleanText(firstSubmatch(subtitleRE, card[1]))
		cover := attribute(coverRE.FindString(card[1]), "src")
		cover = strings.Replace(cover, "/covers/x120/", "/covers/preview/", 1)
		if title == "" { title = original }
		if title == "" { continue }
		seen[id] = true
		results = append(results, model.Manga{
			Slug: id, Title: title, OriginalTitle: original, Source: c.Name(),
			URL: c.baseURL + "/" + strings.TrimLeft(href, "/"), CoverURL: absolute(c.baseURL, cover),
		})
	}
	return results, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	id, err := extractID(rawURL)
	if err != nil { return model.Manga{}, nil, err }
	body, _, err := c.request(ctx, http.MethodGet, c.apiURL+"/"+url.PathEscape(id)+"/", nil, "/manga/", false)
	if err != nil { return model.Manga{}, nil, err }
	var response mangaResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return model.Manga{}, nil, fmt.Errorf("Desu.Uno: неверный ответ о тайтле: %w", err)
	}
	item := response.Manga
	if item.ID == 0 { return model.Manga{}, nil, fmt.Errorf("Desu.Uno: API не вернул данные тайтла %s", id) }

	chapterBody, _, err := c.request(ctx, http.MethodGet, c.apiURL+"/"+url.PathEscape(id)+"/chapters", nil, "/manga/", false)
	if err != nil { return model.Manga{}, nil, err }
	var list chaptersResponse
	if err := json.Unmarshal(chapterBody, &list); err != nil {
		return model.Manga{}, nil, fmt.Errorf("Desu.Uno: неверный список глав: %w", err)
	}
	title := strings.TrimSpace(item.Russian)
	if title == "" { title = strings.TrimSpace(item.Name) }
	manga := model.Manga{
		Slug: id, Title: title, OriginalTitle: item.Name, Description: item.Description,
		Source: c.Name(), URL: rawURL, CoverURL: absolute(c.baseURL, item.Cover.Preview),
	}
	for _, author := range item.Authors {
		if name := strings.TrimSpace(author.Name); name != "" { manga.Authors = append(manga.Authors, name) }
	}
	chapters := make([]model.Chapter, 0, len(list.Chapters))
	for _, ch := range list.Chapters {
		if ch.ID == 0 || strings.TrimSpace(ch.Number) == "" { continue }
		chapters = append(chapters, model.Chapter{
			ID: ch.ID, Volume: strings.TrimSpace(ch.Volume), Number: strings.TrimSpace(ch.Number),
			Name: strings.TrimSpace(ch.Title), URL: absolute(c.baseURL, ch.ViewURL),
		})
	}
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, manga model.Manga, chapter model.Chapter) ([]string, error) {
	if chapter.ID == 0 { return nil, fmt.Errorf("Desu.Uno: у главы %s отсутствует ID", chapter.Number) }
	endpoint := c.apiURL+"/"+url.PathEscape(manga.Slug)+"/chapters/"+strconv.FormatInt(chapter.ID, 10)
	body, _, err := c.request(ctx, http.MethodGet, endpoint, nil, chapter.URL, false)
	if err != nil { return nil, err }
	var response chapterResponse
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, fmt.Errorf("Desu.Uno: неверный ответ со страницами главы %s: %w", chapter.Number, err)
	}
	pages := make([]string, 0, len(response.Chapter.Pages))
	for _, page := range response.Chapter.Pages {
		if page.URL != "" { pages = append(pages, absolute(c.baseURL, page.URL)) }
	}
	if len(pages) == 0 { return nil, fmt.Errorf("Desu.Uno: API не вернул страницы главы %s", chapter.Number) }
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	if referer == "" { referer = c.baseURL+"/" }
	return c.request(ctx, http.MethodGet, rawURL, nil, referer, false)
}

func (c *Client) request(ctx context.Context, method, rawURL string, body io.Reader, referer string, ajax bool) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil { return nil, "", err }
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Referer", absolute(c.baseURL, referer))
	if ajax {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
		req.Header.Set("X-Requested-With", "XMLHttpRequest")
		req.Header.Set("X-Ajax-Referer", c.baseURL+"/manga/")
	}
	if cookie := strings.TrimSpace(os.Getenv("DWMNG_COOKIE")); cookie != "" {
		target, _ := url.Parse(rawURL)
		base, _ := url.Parse(c.baseURL)
		if target != nil && base != nil && strings.EqualFold(target.Hostname(), base.Hostname()) {
			req.Header.Set("Cookie", cookie)
		}
	}
	resp, err := c.http.Do(req)
	if err != nil { return nil, "", fmt.Errorf("Desu.Uno: запрос к %s: %w", req.URL.Host, err) }
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil { return nil, "", err }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("Desu.Uno: HTTP %d от %s", resp.StatusCode, resp.Request.URL.Host)
	}
	if len(data) == 0 { return nil, "", fmt.Errorf("Desu.Uno: пустой ответ от %s", resp.Request.URL.Host) }
	return data, resp.Header.Get("Content-Type"), nil
}

func extractID(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil { return "", err }
	host := strings.ToLower(u.Hostname())
	if host != "desu.uno" && !strings.HasSuffix(host, ".desu.uno") {
		return "", fmt.Errorf("Desu.Uno: неподдерживаемый домен %q", host)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 { return "", fmt.Errorf("Desu.Uno: ссылка должна вести на конкретный тайтл") }
	candidate := parts[len(parts)-1]
	if candidate == "manga" || candidate == "" { return "", fmt.Errorf("Desu.Uno: ссылка должна вести на конкретный тайтл") }
	if dot := strings.LastIndex(candidate, "."); dot >= 0 { candidate = candidate[dot+1:] }
	if candidate == "" { return "", fmt.Errorf("Desu.Uno: не удалось извлечь ID тайтла") }
	return candidate, nil
}

func idFromPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil { return "" }
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) == 0 { return "" }
	candidate := parts[len(parts)-1]
	if dot := strings.LastIndex(candidate, "."); dot >= 0 { candidate = candidate[dot+1:] }
	if candidate == "" { return "" }
	for _, r := range candidate { if r < '0' || r > '9' { return "" } }
	return candidate
}

func attribute(tag, name string) string {
	for _, match := range attrRE.FindAllStringSubmatch(tag, -1) {
		if len(match) < 5 || !strings.EqualFold(match[1], name) { continue }
		for _, candidate := range match[2:5] { if candidate != "" { return candidate } }
	}
	return ""
}

func firstSubmatch(re *regexp.Regexp, raw string) string {
	match := re.FindStringSubmatch(raw)
	if len(match) > 1 { return match[1] }
	return ""
}

func cleanText(raw string) string {
	raw = tagRE.ReplaceAllString(raw, " ")
	raw = strings.NewReplacer("&amp;", "&", "&quot;", "\"", "&#39;", "'", "&lt;", "<", "&gt;", ">").Replace(raw)
	return strings.Join(strings.Fields(raw), " ")
}

func absolute(base, raw string) string {
	if strings.TrimSpace(raw) == "" { return "" }
	u, err := url.Parse(raw)
	if err != nil { return raw }
	b, _ := url.Parse(base)
	return b.ResolveReference(u).String()
}
