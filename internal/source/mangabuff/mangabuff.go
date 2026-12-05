package mangabuff

import (
	"context"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

const baseURL = "https://mangabuff.ru"

type Client struct {
	http *http.Client
}

type node struct {
	tag string
	attrs map[string]string
	text string
	children []*node
}

var (
	attrRE = regexp.MustCompile(`(?is)([a-z_:][a-z0-9_:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	chapterNumberRE = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`)
	backgroundRE = regexp.MustCompile(`(?i)background-image:\s*url\(\s*['"]?([^'")]+)['"]?\s*\)`)
)

func New() *Client {
	return &Client{http: &http.Client{Timeout: 45 * time.Second}}
}

func (c *Client) Name() string { return "MangaBuff" }

func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	q := url.Values{}
	q.Set("query", query)
	q.Set("page", "1")
	data, _, err := c.get(ctx, baseURL+"/search?"+q.Encode(), "")
	if err != nil {
		return nil, err
	}
	doc := parse(string(data))
	var results []model.Manga
	seen := map[string]bool{}
	walk(doc, func(n *node) {
		if n.tag != "a" || !hasClass(n, "cards__item") {
			return
		}
		href := attr(n, "href")
		if href == "" || seen[href] {
			return
		}
		title := textOf(findClass(n, "cards__name"))
		if title == "" {
			title = attr(n, "title")
		}
		if title == "" {
			return
		}
		seen[href] = true
		results = append(results, model.Manga{
			Title: title, Source: c.Name(), URL: absolute(baseURL, href),
			CoverURL: cardImage(n),
		})
	})
	return results, nil
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	fullURL := absolute(baseURL, rawURL)
	body, _, err := c.get(ctx, fullURL, "")
	if err != nil {
		return model.Manga{}, nil, err
	}
	doc := parse(string(body))
	title := textOf(findClass(doc, "manga__name"))
	if title == "" {
		title = metaContent(doc, "og:title")
	}
	if title == "" {
		return model.Manga{}, nil, fmt.Errorf("MangaBuff: не удалось определить название тайтла")
	}
	manga := model.Manga{
		Title: title, Source: c.Name(), URL: fullURL,
		CoverURL: absolute(baseURL, metaContent(doc, "og:image")),
		Description: textOf(findClass(doc, "manga__description")),
	}
	var chapters []model.Chapter
	index := 0
	walk(doc, func(n *node) {
		if n.tag != "a" || !hasClass(n, "chapters__item") {
			return
		}
		href := attr(n, "href")
		if href == "" {
			return
		}
		chapterName := textOf(findClass(n, "chapters__name"))
		if chapterName == "" {
			chapterName = textOf(findClass(n, "chapters__value"))
		}
		if chapterName == "" {
			chapterName = fmt.Sprintf("Глава %d", index+1)
		}
		number := chapterNumberRE.FindString(chapterName)
		if number == "" {
			number = strconv.Itoa(index + 1)
		}
		chapterURL := absolute(baseURL, href)
		separator := "?"
		if strings.Contains(chapterURL, "?") {
			separator = "&"
		}
		chapterURL += separator + "style=list"
		chapters = append(chapters, model.Chapter{
			ID: int64(index + 1), Number: number, Name: chapterName, URL: chapterURL,
		})
		index++
	})
	if len(chapters) == 0 {
		return manga, nil, fmt.Errorf("MangaBuff: список глав не найден; возможно, сайт изменил разметку")
	}
	// The site may present chapters descending; sort by their numeric chapter index.
	sort.SliceStable(chapters, func(i, j int) bool {
		a, _ := strconv.ParseFloat(chapters[i].Number, 64)
		b, _ := strconv.ParseFloat(chapters[j].Number, 64)
		return a < b
	})
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, _ model.Manga, chapter model.Chapter) ([]string, error) {
	body, _, err := c.get(ctx, chapter.URL, "")
	if err != nil {
		return nil, err
	}
	doc := parse(string(body))
	type imagePage struct {
		index int
		url string
	}
	var imagePages []imagePage
	walk(doc, func(n *node) {
		if n.tag != "div" || !hasClass(n, "reader__item") {
			return
		}
		pageIndex, _ := strconv.Atoi(attr(n, "data-page"))
		img := findTag(n, "img")
		if img == nil {
			return
		}
		src := firstAttr(img, "src", "data-src", "data-original")
		if src != "" {
			imagePages = append(imagePages, imagePage{index: pageIndex, url: absolute(baseURL, src)})
		}
	})
	if len(imagePages) == 0 {
		return nil, fmt.Errorf("MangaBuff: страницы главы %s не найдены", chapter.Number)
	}
	sort.SliceStable(imagePages, func(i, j int) bool { return imagePages[i].index < imagePages[j].index })
	pages := make([]string, 0, len(imagePages))
	for _, page := range imagePages {
		pages = append(pages, page.url)
	}
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	return c.get(ctx, rawURL, referer)
}

func (c *Client) get(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "dwmng/0.2 (+https://github.com/L33kr/dwmng)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,image/avif,image/webp,image/apng,*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en;q=0.8")
	if referer == "" {
		referer = baseURL + "/"
	}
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
		return nil, "", fmt.Errorf("MangaBuff: HTTP %d от %s", resp.StatusCode, resp.Request.URL.Host)
	}
	if len(body) == 0 {
		return nil, "", fmt.Errorf("MangaBuff: пустой ответ от %s", resp.Request.URL.Host)
	}
	contentType := resp.Header.Get("Content-Type")
	if mediaType, _, parseErr := mime.ParseMediaType(contentType); parseErr == nil {
		contentType = mediaType
	}
	return body, contentType, nil
}

func parse(raw string) *node {
	root := &node{tag: "root"}
	stack := []*node{root}
	for pos := 0; pos < len(raw); {
		if raw[pos] != '<' {
			next := strings.IndexByte(raw[pos:], '<')
			if next < 0 {
				next = len(raw) - pos
			}
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, &node{text: raw[pos : pos+next]})
			pos += next
			continue
		}
		if strings.HasPrefix(raw[pos:], "<!--") {
			end := strings.Index(raw[pos+4:], "-->")
			if end < 0 {
				break
			}
			pos += end + 7
			continue
		}
		end := tagEnd(raw, pos+1)
		if end < 0 {
			break
		}
		token := strings.TrimSpace(raw[pos+1 : end])
		pos = end + 1
		if token == "" || strings.HasPrefix(token, "!") || strings.HasPrefix(token, "?") {
			continue
		}
		if strings.HasPrefix(token, "/") {
			name := strings.ToLower(strings.Fields(strings.TrimSpace(token[1:]))[0])
			for i := len(stack)-1; i > 0; i-- {
				if stack[i].tag == name {
					stack = stack[:i]
					break
				}
			}
			continue
		}
		fields := strings.Fields(token)
		if len(fields) == 0 {
			continue
		}
		name := strings.ToLower(strings.TrimSuffix(fields[0], "/"))
		attrText := strings.TrimSpace(token[len(fields[0]):])
		item := &node{tag: name, attrs: parseAttrs(attrText)}
		stack[len(stack)-1].children = append(stack[len(stack)-1].children, item)
		if !strings.HasSuffix(token, "/") && !isVoid(name) {
			stack = append(stack, item)
		}
	}
	return root
}

func tagEnd(raw string, start int) int {
	var quote byte
	for i := start; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if ch == quote { quote = 0 }
			continue
		}
		if ch == '"' || ch == '\'' { quote = ch } else if ch == '>' { return i }
	}
	return -1
}

func parseAttrs(raw string) map[string]string {
	result := map[string]string{}
	for _, match := range attrRE.FindAllStringSubmatch(raw, -1) {
		value := match[2]
		if value == "" { value = match[3] }
		if value == "" { value = match[4] }
		result[strings.ToLower(match[1])] = strings.TrimSpace(htmlUnescape(value))
	}
	return result
}

func htmlUnescape(value string) string {
	replacer := strings.NewReplacer("&amp;", "&", "&quot;", "\"", "&#39;", "'", "&lt;", "<", "&gt;", ">")
	return replacer.Replace(value)
}

func isVoid(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func walk(root *node, fn func(*node)) {
	if root == nil { return }
	fn(root)
	for _, child := range root.children { walk(child, fn) }
}

func hasClass(n *node, class string) bool {
	for _, value := range strings.Fields(attr(n, "class")) {
		if value == class { return true }
	}
	return false
}

func findClass(root *node, class string) *node {
	var found *node
	walk(root, func(n *node) {
		if found == nil && hasClass(n, class) { found = n }
	})
	return found
}

func findTag(root *node, tag string) *node {
	var found *node
	walk(root, func(n *node) {
		if found == nil && n.tag == tag { found = n }
	})
	return found
}

func textOf(root *node) string {
	if root == nil { return "" }
	var b strings.Builder
	var collect func(*node)
	collect = func(n *node) {
		if n.text != "" {
			b.WriteString(n.text)
			b.WriteByte(' ')
		}
		for _, child := range n.children { collect(child) }
	}
	collect(root)
	return strings.Join(strings.Fields(b.String()), " ")
}

func attr(n *node, key string) string {
	if n == nil || n.attrs == nil { return "" }
	return n.attrs[strings.ToLower(key)]
}

func firstAttr(n *node, keys ...string) string {
	for _, key := range keys {
		if value := attr(n, key); value != "" { return value }
	}
	return ""
}

func cardImage(card *node) string {
	images := findClass(card, "cards__img")
	if images != nil {
		style := attr(images, "style")
		if match := backgroundRE.FindStringSubmatch(style); len(match) > 1 {
			return absolute(baseURL, match[1])
		}
	}
	img := findTag(card, "img")
	if img != nil {
		return absolute(baseURL, firstAttr(img, "src", "data-src", "data-original"))
	}
	return ""
}

func metaContent(root *node, property string) string {
	var result string
	walk(root, func(n *node) {
		if n.tag == "meta" && strings.EqualFold(attr(n, "property"), property) {
			result = attr(n, "content")
		}
	})
	return result
}

func absolute(base, raw string) string {
	if raw == "" { return "" }
	u, err := url.Parse(raw)
	if err != nil { return raw }
	b, _ := url.Parse(base)
	return b.ResolveReference(u).String()
}
