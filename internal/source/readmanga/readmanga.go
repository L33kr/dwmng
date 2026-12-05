package readmanga

import (
	"context"
	"fmt"
	"html"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

type Client struct {
	http        *http.Client
	cookie      string
	baseURL     string
	sourceLabel string
	mu          sync.Mutex
	nextAt      time.Time
}

type htmlNode struct {
	tag      string
	attrs    map[string]string
	text     string
	children []*htmlNode
}

var (
	volumePattern  = regexp.MustCompile(`(?i)(?:^|[/_-])v(?:ol(?:ume)?)?[-_ ]?([0-9]+(?:\.[0-9]+)?)`)
	chapterPattern = regexp.MustCompile(`(?i)(?:^|[/_-])c(?:h(?:apter)?)?[-_ ]?([0-9]+(?:\.[0-9]+)?)`)
	readerPattern  = regexp.MustCompile(`(?s)rm_h\.readerDoInit\(\s*\[\[(.+?)\]\]\s*,\s*(?:false|true)\s*,\s*(\[.+?\])\s*\)\s*;`)
	readerEntryPattern = regexp.MustCompile(`\[\s*['"]([^'"]*)['"]\s*,\s*['"]([^'"]*)['"]\s*,\s*['"]([^'"]*)['"]`)
	attributePattern = regexp.MustCompile(`(?is)([a-z_:][a-z0-9_:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
)

func New() *Client {
	return NewAt("", "")
}

func NewAt(base, name string) *Client {
	return &Client{
		http:        &http.Client{Timeout: 75 * time.Second},
		cookie:      strings.TrimSpace(os.Getenv("DWMNG_COOKIE")),
		baseURL:     strings.TrimRight(base, "/"),
		sourceLabel: name,
	}
}

func (c *Client) Name() string {
	if c.sourceLabel != "" {
		return c.sourceLabel
	}
	return "ReadManga"
}

func (c *Client) Resolve(ctx context.Context, rawURL string) (model.Manga, []model.Chapter, error) {
	base, err := url.Parse(rawURL)
	if err != nil || base.Host == "" {
		return model.Manga{}, nil, fmt.Errorf("неверная ссылка на тайтл")
	}
	body, _, err := c.get(ctx, rawURL, "")
	if err != nil {
		return model.Manga{}, nil, err
	}
	doc := parseHTML(string(body))
	title := findTextByClass(doc, "cr-hero-names__main")
	if title == "" {
		title = findTextByClass(doc, "media-name__main")
	}
	if title == "" {
		title = findTextByClass(doc, "name")
	}
	original := findTextByClass(doc, "original-name")
	if original == "" {
		original = findTextByClass(doc, "eng-name")
	}
	if title == "" {
		title = original
	}
	if title == "" {
		title = strings.Trim(base.Path[strings.LastIndex(base.Path, "/")+1:], "-_")
	}

	label := c.sourceLabel
	if label == "" {
		label = sourceName(base.Host)
	}
	manga := model.Manga{
		Title: title, OriginalTitle: original, Source: label,
		URL: rawURL, Slug: strings.Trim(base.Path, "/"),
	}
	var chapters []model.Chapter
	index := 0
	walk(doc, func(n *htmlNode) {
		if n.tag != "a" || !hasClass(n, "chapter-link") {
			return
		}
		href := attr(n, "href")
		if href == "" {
			return
		}
		ref, parseErr := url.Parse(href)
		if parseErr != nil {
			return
		}
		chapterURL := base.ResolveReference(ref).String()
		separator := "?"
		if strings.Contains(chapterURL, "?") {
			separator = "&"
		}
		chapterURL += separator + "mtr=true"
		text := strings.Join(strings.Fields(nodeText(n)), " ")
		volume := ""
		number := fmt.Sprintf("%d", index+1)
		if m := volumePattern.FindStringSubmatch(ref.Path); len(m) == 2 {
			volume = m[1]
		}
		if m := chapterPattern.FindStringSubmatch(ref.Path); len(m) == 2 {
			number = m[1]
		} else if m := regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?`).FindString(text); m != "" {
			number = m
		}
		chapters = append(chapters, model.Chapter{
			ID: int64(index + 1), Volume: volume, Number: number, Name: text, URL: chapterURL,
		})
		index++
	})
	if len(chapters) == 0 {
		return manga, nil, fmt.Errorf("на странице не найден список глав: возможно, сайт изменил разметку или запрос заблокирован; CAPTCHA и защиту сайта программа не обходит")
	}
	// The three sites usually return newest chapters first.
	for left, right := 0, len(chapters)-1; left < right; left, right = left+1, right-1 {
		chapters[left], chapters[right] = chapters[right], chapters[left]
	}
	return manga, chapters, nil
}

func (c *Client) Pages(ctx context.Context, _ model.Manga, chapter model.Chapter) ([]string, error) {
	body, _, err := c.get(ctx, chapter.URL, "")
	if err != nil {
		return nil, err
	}
	pages := parseReaderPageURLs(string(body), chapter.URL)
	if len(pages) == 0 {
		return nil, fmt.Errorf("не удалось найти список страниц главы %s; возможно, сайт изменил формат страницы или доступ закрыт", chapter.Number)
	}
	return pages, nil
}

func (c *Client) FetchImage(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	return c.get(ctx, rawURL, referer)
}

func (c *Client) get(ctx context.Context, rawURL, referer string) ([]byte, string, error) {
	if err := c.wait(ctx); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/json,image/avif,image/webp,image/apng,*/*")
	req.Header.Set("Accept-Language", "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7")
	if referer == "" {
		referer = rawURL
	}
	req.Header.Set("Referer", referer)
	// User-supplied cookies are sent only to the same host, never to third-party image servers.
	if c.cookie != "" {
		target, _ := url.Parse(rawURL)
		ref, _ := url.Parse(referer)
		if target != nil && ref != nil && strings.EqualFold(target.Hostname(), ref.Hostname()) {
			req.Header.Set("Cookie", c.cookie)
		}
	}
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
		if resp.StatusCode == http.StatusPaymentRequired {
			return nil, "", fmt.Errorf("HTTP 402 от %s: сервер Grouple отклонил запрос; это ограничение на стороне сайта (может потребоваться вход или DWMNG_COOKIE)", resp.Request.URL.Host)
		}
		return nil, "", fmt.Errorf("HTTP %d от %s; проверьте доступность страницы и авторизацию", resp.StatusCode, resp.Request.URL.Host)
	}
	if len(body) == 0 {
		return nil, "", fmt.Errorf("пустой ответ от %s", resp.Request.URL.Host)
	}
	contentType := resp.Header.Get("Content-Type")
	if mediaType, _, parseErr := mime.ParseMediaType(contentType); parseErr == nil {
		contentType = mediaType
	}
	if strings.HasPrefix(rawURL, "http") && strings.HasPrefix(contentType, "text/html") && referer != rawURL {
		return nil, "", fmt.Errorf("вместо изображения получена HTML-страница; возможно, CDN заблокировал запрос")
	}
	return body, contentType, nil
}

func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	delay := time.Until(c.nextAt)
	if delay < 0 {
		delay = 0
	}
	c.nextAt = now.Add(delay + 300*time.Millisecond)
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

func sourceName(host string) string {
	switch {
	case strings.Contains(host, "mintmanga"), strings.Contains(host, "seimanga"):
		return "SeiManga"
	case strings.Contains(host, "selfmanga"):
		return "SelfManga"
	default:
		return "ReadManga"
	}
}

func parseHTML(raw string) *htmlNode {
	root := &htmlNode{tag: "root"}
	stack := []*htmlNode{root}
	for pos := 0; pos < len(raw); {
		if raw[pos] != '<' {
			next := strings.IndexByte(raw[pos:], '<')
			if next < 0 {
				next = len(raw) - pos
			}
			text := html.UnescapeString(raw[pos : pos+next])
			stack[len(stack)-1].children = append(stack[len(stack)-1].children, &htmlNode{text: text})
			pos += next
			continue
		}
		if strings.HasPrefix(raw[pos:], "<!--") {
			end := strings.Index(raw[pos+4:], "-->")
			if end < 0 {
				break
			}
			pos += 4 + end + 3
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
			for i := len(stack) - 1; i > 0; i-- {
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
		node := &htmlNode{tag: name, attrs: parseAttributes(attrText)}
		parent := stack[len(stack)-1]
		parent.children = append(parent.children, node)
		selfClosing := strings.HasSuffix(token, "/") || isVoid(name)
		if !selfClosing {
			stack = append(stack, node)
		}
	}
	return root
}

func tagEnd(raw string, start int) int {
	var quote byte
	for i := start; i < len(raw); i++ {
		ch := raw[i]
		if quote != 0 {
			if ch == quote {
				quote = 0
			}
			continue
		}
		if ch == '"' || ch == '\'' {
			quote = ch
		} else if ch == '>' {
			return i
		}
	}
	return -1
}

func parseAttributes(raw string) map[string]string {
	attrs := make(map[string]string)
	for _, match := range attributePattern.FindAllStringSubmatch(raw, -1) {
		value := match[2]
		if value == "" {
			value = match[3]
		}
		if value == "" {
			value = match[4]
		}
		attrs[strings.ToLower(match[1])] = html.UnescapeString(value)
	}
	return attrs
}

func isVoid(tag string) bool {
	switch tag {
	case "area", "base", "br", "col", "embed", "hr", "img", "input", "link", "meta", "param", "source", "track", "wbr":
		return true
	default:
		return false
	}
}

func findTextByClass(root *htmlNode, class string) string {
	var result string
	walk(root, func(n *htmlNode) {
		if result == "" && hasClass(n, class) {
			result = strings.Join(strings.Fields(nodeText(n)), " ")
		}
	})
	return result
}

func walk(root *htmlNode, fn func(*htmlNode)) {
	if root == nil {
		return
	}
	fn(root)
	for _, child := range root.children {
		walk(child, fn)
	}
}

func hasClass(n *htmlNode, wanted string) bool {
	for _, class := range strings.Fields(attr(n, "class")) {
		if class == wanted {
			return true
		}
	}
	return false
}

func attr(n *htmlNode, name string) string {
	if n == nil || n.attrs == nil {
		return ""
	}
	return n.attrs[strings.ToLower(name)]
}

func nodeText(n *htmlNode) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var collect func(*htmlNode)
	collect = func(node *htmlNode) {
		if node.text != "" {
			b.WriteString(node.text)
			b.WriteByte(' ')
		}
		for _, child := range node.children {
			collect(child)
		}
	}
	collect(n)
	return b.String()
}

func jsString(value string) string {
	value = strings.TrimSpace(value)
	if len(value) >= 2 && ((value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'')) {
		value = value[1 : len(value)-1]
	}
	value = strings.ReplaceAll(value, `\/`, "/")
	value = strings.ReplaceAll(value, `\u002F`, "/")
	return value
}

// Search implements the Grouple-family title search used by ReadManga, SeiManga and SelfManga.
func (c *Client) Search(ctx context.Context, query string) ([]model.Manga, error) {
	base := c.baseURL
	if base == "" {
		base = "https://3.readmanga.ru"
	}
	q := url.Values{}
	q.Set("q", query)
	q.Set("offset", "0")
	q.Set("sortType", "RATING")
	body, _, err := c.get(ctx, base+"/search/advancedResults?"+q.Encode(), base+"/")
	if err != nil {
		return nil, err
	}
	doc := parseHTML(string(body))
	var results []model.Manga
	seen := map[string]bool{}
	walk(doc, func(tile *htmlNode) {
		if tile.tag != "div" || !hasClass(tile, "tile") {
			return
		}
		link := findFirstLink(tile)
		if link == nil {
			return
		}
		href := attr(link, "href")
		if href == "" || seen[href] {
			return
		}
		title := ""
		image := findFirstTag(tile, "img")
		if image != nil {
			title = strings.TrimSpace(attr(image, "title"))
		}
		if title == "" {
			title = strings.TrimSpace(nodeText(findFirstTag(tile, "h3")))
		}
		if title == "" {
			title = strings.TrimSpace(nodeText(link))
		}
		if title == "" {
			return
		}
		cover := ""
		if image != nil {
			cover = firstNonEmpty(attr(image, "data-original"), attr(image, "original"), attr(image, "data-src"), attr(image, "src"))
			if cover != "" {
				cover = absolute(base, cover)
			}
		}
		seen[href] = true
		results = append(results, model.Manga{
			Title: title, Source: c.Name(), URL: absolute(base, href), CoverURL: cover,
		})
	})
	return results, nil
}

func parseReaderPageURLs(raw, chapterURL string) []string {
	base, _ := url.Parse(chapterURL)
	var pages []string
	marker := strings.Index(raw, "readerInit(")
	if marker < 0 {
		marker = strings.Index(raw, "rm_h.initReader(")
	}
	if marker < 0 {
		marker = strings.Index(raw, "rm_h.readerDoInit(")
	}
	if marker >= 0 {
		start := strings.Index(raw[marker:], "[[")
		if start >= 0 {
			start += marker
			end := strings.Index(raw[start+2:], "]]")
			if end >= 0 {
				chunk := raw[start : start+2+end+2]
				for _, match := range readerEntryPattern.FindAllStringSubmatch(chunk, -1) {
					if len(match) < 4 {
						continue
					}
					host, extra, pathPart := match[1], match[2], match[3]
					var full string
					switch {
					case extra != "" && strings.HasPrefix(extra, "/manga/"):
						full = strings.TrimRight(host, "/") + pathPart
					case host != "":
						full = strings.TrimRight(host, "/") + "/" + strings.Trim(extra+"/"+pathPart, "/")
					case strings.HasPrefix(pathPart, "//"):
						full = "https:" + pathPart
					case strings.HasPrefix(pathPart, "http://") || strings.HasPrefix(pathPart, "https://"):
						full = pathPart
					default:
						full = base.ResolveReference(&url.URL{Path: pathPart}).String()
					}
					if strings.HasPrefix(full, "//") {
						full = "https:" + full
					}
					if strings.HasPrefix(full, "http://") || strings.HasPrefix(full, "https://") {
						pages = append(pages, full)
					}
				}
			}
		}
	}
	if len(pages) > 0 {
		return pages
	}
	// Legacy readerDoInit format: [server + page path] tuples.
	match := readerPattern.FindStringSubmatch(raw)
	if len(match) < 2 {
		return nil
	}
	for _, row := range strings.Split(match[1], "],[") {
		fields := strings.Split(row, ",")
		if len(fields) == 0 {
			continue
		}
		first := jsString(fields[0])
		third := ""
		if len(fields) >= 3 {
			third = jsString(fields[2])
		}
		joined := strings.TrimRight(first, "/") + "/" + strings.TrimLeft(third, "/")
		if first == "" {
			joined = third
		}
		ref, err := url.Parse(joined)
		if err == nil {
			pages = append(pages, base.ResolveReference(ref).String())
		}
	}
	return pages
}

func findFirstLink(root *htmlNode) *htmlNode {
	if root == nil {
		return nil
	}
	var candidate *htmlNode
	walk(root, func(n *htmlNode) {
		if candidate != nil || n.tag != "a" {
			return
		}
		if hasClass(n, "non-hover") {
			candidate = n
		}
	})
	if candidate != nil {
		return candidate
	}
	return findFirstTag(root, "a")
}

func findFirstTag(root *htmlNode, tag string) *htmlNode {
	if root == nil {
		return nil
	}
	var found *htmlNode
	walk(root, func(n *htmlNode) {
		if found == nil && n.tag == tag {
			found = n
		}
	})
	return found
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func absolute(base, raw string) string {
	if raw == "" {
		return ""
	}
	ref, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	root, _ := url.Parse(base)
	return root.ResolveReference(ref).String()
}
