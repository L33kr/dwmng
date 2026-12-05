package inkstory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const (
	apiBaseURL  = "https://api.inkstory.net/v2"
	siteBaseURL = "https://inkstory.net"
	defaultKey  = "UySkp0BzPhwlvP2V"
	maxResponse = 64 << 20
)

var secretKeyRE = regexp.MustCompile("\"secret-key\",\"([^\"]+)\"")

type Client struct { http *http.Client }

type book struct {
	ID          string            `json:"id"`
	Slug        string            `json:"slug"`
	Name        bookName          `json:"name"`
	Poster      string            `json:"poster"`
	Description string            `json:"description"`
	Relations   []bookRelation    `json:"relations"`
	AltNames    []bookAltName     `json:"altNames"`
}
type bookName struct {
	RU string `json:"ru"`
	EN string `json:"en"`
	Original string `json:"original"`
}
type bookRelation struct {
	Type string `json:"type"`
	Publisher relationPublisher `json:"publisher"`
}
type relationPublisher struct { Name string `json:"name"` }
type bookAltName struct { Name string `json:"name"` }
type chapter struct {
	ID string `json:"id"`
	BranchID string `json:"branchId"`
	Volume interface{} `json:"volume"`
	Number interface{} `json:"number"`
	Name string `json:"name"`
	Title string `json:"title"`
	CreatedAt string `json:"createdAt"`
}
type branch struct {
	ID string `json:"id"`
	Publishers []relationPublisher `json:"publishers"`
}
type chapterDetails struct {
	ID string `json:"id"`
	Pages []chapterPage `json:"pages"`
}
type chapterPage struct {
	Index *int `json:"index"`
	Image string `json:"image"`
}

func New() *Client { return &Client{http: &http.Client{Timeout: 45 * time.Second}} }
func (c *Client) Name() string { return "InkStory" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	params := url.Values{}
	params.Set("search", query)
	params.Set("ignoreUserScopedContentStatus", "true")
	params.Set("serviceName", "inkstory")
	data, err := c.getJSON(ctx, apiBaseURL+"/books?"+params.Encode(), nil)
	if err != nil { return nil, err }
	items, ok := data.([]interface{})
	if !ok { return nil, fmt.Errorf("InkStory: API вернул неожиданный формат списка тайтлов") }
	results := make([]model.Manga, 0, len(items))
	for _, raw := range items {
		var item book
		if decodeValue(raw, &item) != nil || item.Slug == "" { continue }
		title := preferredTitle(item)
		if title == "" { title = item.Slug }
		results = append(results, model.Manga{
			Slug: item.Slug, Title: title, OriginalTitle: item.Name.Original,
			Description: item.Description, Source: c.Name(), URL: titleURL(item.Slug), CoverURL: item.Poster,
		})
	}
	return results, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	slug, err := extractSlug(rawURL)
	if err != nil { return model.Manga{}, nil, err }
	bookData, err := c.getJSON(ctx, apiBaseURL+"/books/"+url.PathEscape(slug), map[string]string{"x-service-name": "inkstory"})
	if err != nil { return model.Manga{}, nil, err }
	var item book
	if err := decodeValue(bookData, &item); err != nil {
		return model.Manga{}, nil, fmt.Errorf("InkStory: неверный ответ о тайтле: %w", err)
	}
	if item.ID == "" { return model.Manga{}, nil, fmt.Errorf("InkStory: API не вернул ID тайтла") }

	branchMap := make(map[string]string)
	branchData, branchErr := c.getJSON(ctx, apiBaseURL+"/branches?bookId="+url.QueryEscape(item.ID), nil)
	if branchErr == nil {
		if branches, ok := branchData.([]interface{}); ok {
			for _, raw := range branches {
				var b branch
				if decodeValue(raw, &b) != nil || b.ID == "" { continue }
				names := make([]string, 0, len(b.Publishers))
				for _, publisher := range b.Publishers {
					if name := strings.TrimSpace(publisher.Name); name != "" { names = append(names, name) }
				}
				branchMap[b.ID] = strings.Join(names, ", ")
			}
		}
	}

	chapterData, err := c.getJSON(ctx, apiBaseURL+"/chapters?bookId="+url.QueryEscape(item.ID), nil)
	if err != nil { return model.Manga{}, nil, err }
	rawChapters, ok := chapterData.([]interface{})
	if !ok { return model.Manga{}, nil, fmt.Errorf("InkStory: API вернул неожиданный формат списка глав") }

	title := preferredTitle(item)
	if title == "" { title = slug }
	manga := model.Manga{
		Slug: item.Slug, Title: title, OriginalTitle: item.Name.Original,
		Description: item.Description, Source: c.Name(), URL: titleURL(item.Slug), CoverURL: item.Poster,
	}
	chapters := make([]model.Chapter, 0, len(rawChapters))
	for _, raw := range rawChapters {
		var ch chapter
		if decodeValue(raw, &ch) != nil || ch.ID == "" { continue }
		number := numberString(ch.Number)
		if number == "" { continue }
		name := strings.TrimSpace(ch.Name)
		if name == "" { name = strings.TrimSpace(ch.Title) }
		if name == "" { name = strings.TrimSpace(branchMap[ch.BranchID]) }
		chapters = append(chapters, model.Chapter{
			ExternalID: ch.ID, Volume: integerVolume(ch.Volume), Number: number,
			Name: name, Branch: branchMap[ch.BranchID], URL: siteBaseURL + "/chapter/" + ch.ID,
		})
	}
	sort.SliceStable(chapters, func(i, j int) bool {
		if cmp := compareNumber(chapters[i].Volume, chapters[j].Volume); cmp != 0 { return cmp < 0 }
		if cmp := compareNumber(chapters[i].Number, chapters[j].Number); cmp != 0 { return cmp < 0 }
		return chapters[i].Branch < chapters[j].Branch
	})
	if len(chapters) == 0 { return manga, nil, fmt.Errorf("InkStory: не удалось получить список глав") }
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, _ model.Manga, ch model.Chapter) ([]string, error) {
	chapterID := strings.TrimSpace(ch.ExternalID)
	if chapterID == "" { chapterID = path.Base(strings.TrimRight(ch.URL, "/")) }
	if chapterID == "" || chapterID == "." || chapterID == "/" {
		return nil, fmt.Errorf("InkStory: у главы %s отсутствует UUID", ch.Number)
	}
	data, err := c.getJSON(ctx, apiBaseURL+"/chapters/"+url.PathEscape(chapterID), nil)
	if err != nil { return nil, err }
	var detail chapterDetails
	if err := decodeValue(data, &detail); err != nil {
		return nil, fmt.Errorf("InkStory: неверный ответ со страницами главы %s: %w", ch.Number, err)
	}
	sort.SliceStable(detail.Pages, func(i, j int) bool {
		left, right := int(^uint(0)>>1), int(^uint(0)>>1)
		if detail.Pages[i].Index != nil { left = *detail.Pages[i].Index }
		if detail.Pages[j].Index != nil { right = *detail.Pages[j].Index }
		return left < right
	})
	encoded := false
	for _, page := range detail.Pages {
		if _, isEncoded := normalizeImageURL(page.Image); isEncoded { encoded = true; break }
	}
	key := defaultKey
	if encoded {
		if fetched := c.fetchSecretKey(ctx, chapterID); fetched != "" { key = fetched }
	}
	pages := make([]string, 0, len(detail.Pages))
	for _, page := range detail.Pages {
		if strings.TrimSpace(page.Image) == "" { continue }
		imageURL, isEncoded := normalizeImageURL(page.Image)
		if isEncoded {
			u, err := url.Parse(imageURL)
			if err != nil { continue }
			q := u.Query()
			q.Set("__dwmng_chapter", chapterID)
			q.Set("__dwmng_key", key)
			u.RawQuery = q.Encode()
			imageURL = u.String()
		}
		pages = append(pages, imageURL)
	}
	if len(pages) == 0 { return nil, fmt.Errorf("InkStory: у главы %s нет страниц", ch.Number) }
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	u, err := url.Parse(rawURL)
	if err != nil { return nil, "", err }
	q := u.Query()
	chapterID, key := q.Get("__dwmng_chapter"), q.Get("__dwmng_key")
	if chapterID != "" {
		q.Del("__dwmng_chapter")
		q.Del("__dwmng_key")
		u.RawQuery = q.Encode()
	}
	if referer == "" { referer = siteBaseURL + "/" }
	body, contentType, err := c.getBytes(ctx, http.MethodGet, u.String(), nil, referer, nil)
	if err != nil { return nil, "", err }
	if chapterID == "" { return body, contentType, nil }
	if key == "" { key = defaultKey }
	decoded := xorBytes(body, []byte(key))
	if looksLikeImage(decoded) { return decoded, http.DetectContentType(decoded), nil }
	if refreshed := c.fetchSecretKey(ctx, chapterID); refreshed != "" && refreshed != key {
		decoded = xorBytes(body, []byte(refreshed))
		if looksLikeImage(decoded) { return decoded, http.DetectContentType(decoded), nil }
	}
	return nil, "", fmt.Errorf("InkStory: не удалось расшифровать изображение главы %s", chapterID)
}

func (c *Client) getJSON(ctx context.Context, rawURL string, headers map[string]string) (interface{}, error) {
	body, _, err := c.getBytes(ctx, http.MethodGet, rawURL, nil, siteBaseURL+"/", headers)
	if err != nil { return nil, err }
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.UseNumber()
	var data interface{}
	if err := decoder.Decode(&data); err != nil { return nil, fmt.Errorf("InkStory: неверный JSON: %w", err) }
	return data, nil
}

func (c *Client) getBytes(ctx context.Context, method, rawURL string, body io.Reader, referer string, headers map[string]string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, method, rawURL, body)
	if err != nil { return nil, "", err }
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/124.0 Safari/537.36 dwmng")
	req.Header.Set("Accept", "application/json,text/plain,image/avif,image/webp,*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	req.Header.Set("Referer", referer)
	req.Header.Set("Origin", siteBaseURL)
	for key, value := range headers { req.Header.Set(key, value) }
	resp, err := c.http.Do(req)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) {
			return nil, "", fmt.Errorf("InkStory: DNS не находит api.inkstory.net; API-узел источника сейчас недоступен")
		}
		return nil, "", fmt.Errorf("InkStory: запрос к %s: %w", req.URL.Host, err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil { return nil, "", err }
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("InkStory: HTTP %d от %s", resp.StatusCode, resp.Request.URL.Host)
	}
	if len(data) == 0 { return nil, "", fmt.Errorf("InkStory: пустой ответ от %s", resp.Request.URL.Host) }
	return data, resp.Header.Get("Content-Type"), nil
}

func (c *Client) fetchSecretKey(ctx context.Context, chapterID string) string {
	body, _, err := c.getBytes(ctx, http.MethodGet, siteBaseURL+"/chapter/"+url.PathEscape(chapterID), nil, siteBaseURL+"/", nil)
	if err != nil { return defaultKey }
	match := secretKeyRE.FindSubmatch(body)
	if len(match) < 2 { return defaultKey }
	return string(match[1])
}

func extractSlug(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil { return "", err }
	host := strings.ToLower(u.Hostname())
	if host != "inkstory.net" && !strings.HasSuffix(host, ".inkstory.net") && host != "manga.ovh" {
		return "", fmt.Errorf("InkStory: неподдерживаемый домен %q", host)
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+1 < len(parts); i++ {
		if parts[i] == "content" && parts[i+1] != "" { return parts[i+1], nil }
	}
	if len(parts) == 2 && parts[0] == "book" && parts[1] != "" { return parts[1], nil }
	return "", fmt.Errorf("InkStory: ссылка должна вести на страницу тайтла /content/<slug>/chapters")
}

func preferredTitle(item book) string {
	switch {
	case item.Name.RU != "": return item.Name.RU
	case item.Name.EN != "": return item.Name.EN
	case item.Name.Original != "": return item.Name.Original
	case len(item.AltNames) > 0: return item.AltNames[0].Name
	default: return item.Slug
	}
}

func titleURL(slug string) string {
	return siteBaseURL + "/content/" + url.PathEscape(slug) + "/chapters"
}

func decodeValue(raw interface{}, target interface{}) error {
	data, err := json.Marshal(raw)
	if err != nil { return err }
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(target)
}

func numberString(value interface{}) string {
	switch v := value.(type) {
	case json.Number: return v.String()
	case string: return strings.TrimSpace(v)
	case float64: return strconv.FormatFloat(v, 'f', -1, 64)
	default: return ""
	}
}

func integerVolume(value interface{}) string {
	raw := numberString(value)
	if raw == "" { return "" }
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil { return "" }
	return strconv.FormatInt(int64(f), 10)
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

// normalizeImageURL returns an image URL and whether its body must be XOR-decoded.
func normalizeImageURL(raw string) (string, bool) {
	u, err := url.Parse(raw)
	if err != nil { return raw, false }
	if !u.IsAbs() {
		root, _ := url.Parse(siteBaseURL)
		u = root.ResolveReference(u)
	}
	filename := path.Base(u.Path)
	ext := path.Ext(filename)
	base := strings.TrimSuffix(filename, ext)
	if len(base) != 36 { return u.String(), false }
	mode := base[14]
	if mode != 's' && mode != 'x' { return u.String(), false }
	if mode == 's' {
		base = base[:14] + "x" + base[15:]
		u.Path = path.Join(path.Dir(u.Path), base+ext)
	}
	q := u.Query()
	if q.Get("width") == "" { q.Set("width", "1600") }
	if q.Get("type") == "" { q.Set("type", "webp") }
	if q.Get("quality") == "" { q.Set("quality", "75") }
	u.RawQuery = q.Encode()
	return u.String(), true
}

func xorBytes(data, key []byte) []byte {
	if len(key) == 0 { return append([]byte(nil), data...) }
	out := make([]byte, len(data))
	for i := range data { out[i] = data[i] ^ key[i%len(key)] }
	return out
}

func looksLikeImage(data []byte) bool {
	if len(data) < 12 { return false }
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff { return true }
	if len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}) { return true }
	if len(data) >= 6 && (string(data[:6]) == "GIF87a" || string(data[:6]) == "GIF89a") { return true }
	return string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}
