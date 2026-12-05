package download

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/L33kr/dwmng/internal/model"
	"github.com/L33kr/dwmng/internal/pack"
	"github.com/L33kr/dwmng/internal/source"
	"github.com/L33kr/dwmng/internal/ui"
)

type Options struct {
	OutputDir     string
	Formats       []string
	Mode          string
	Volumes       string
	Chapters      string
	Workers       int
	SkipExisting  bool
}

type unit struct {
	label    string
	stem     string
	chapters []model.Chapter
}

func Run(ctx context.Context, provider source.Provider, rawURL string, opts Options) error {
	if opts.OutputDir == "" {
		opts.OutputDir = "downloads"
	}
	if opts.Mode == "" {
		opts.Mode = "volume"
	}
	if opts.Workers < 1 {
		opts.Workers = 4
	}
	if len(opts.Formats) == 0 {
		opts.Formats = []string{"cbz"}
	}
	for i, f := range opts.Formats {
		f = strings.ToLower(strings.TrimSpace(f))
		if f != "cbz" && f != "zip" && f != "pdf" && f != "epub" && f != "images" {
			return fmt.Errorf("неизвестный формат %q; доступны cbz, zip, pdf, epub, images", f)
		}
		opts.Formats[i] = f
	}
	if opts.Mode != "volume" && opts.Mode != "chapter" && opts.Mode != "single" {
		return fmt.Errorf("режим должен быть volume, chapter или single")
	}

	manga, chapters, err := provider.Resolve(ctx, rawURL)
	if err != nil {
		return err
	}
	if len(chapters) == 0 {
		return fmt.Errorf("источник не вернул ни одной главы")
	}
	sortChapters(chapters)
	chapters = filterChapters(chapters, opts.Volumes, opts.Chapters)
	if len(chapters) == 0 {
		return fmt.Errorf("по заданным фильтрам главы не найдены")
	}
	units := makeUnits(chapters, opts.Mode)
	titleDir := filepath.Join(opts.OutputDir, safeName(manga.Title))
	if err := os.MkdirAll(titleDir, 0o755); err != nil {
		return err
	}

	fmt.Printf("%s  %s\n", ui.Label("Источник:"), ui.Source(provider.Name()))
	fmt.Printf("%s  %s\n", ui.Label("Тайтл:"), ui.Title(manga.Title))
	fmt.Printf("%s  %s\n", ui.Label("Глав:"), ui.Highlight(fmt.Sprintf("%d", len(chapters))))
	fmt.Printf("%s  %s\n", ui.Label("Групп:"), ui.Highlight(fmt.Sprintf("%d", len(units))))
	for _, current := range units {
		if err := ctx.Err(); err != nil {
			return err
		}
		missing := missingFormats(titleDir, manga.Title, current, opts.Formats, opts.SkipExisting)
		if len(missing) == 0 {
			fmt.Printf("%s %s %s\n", ui.Warning("↷"), ui.Muted(current.label), ui.Muted("уже скачано — пропускаю"))
			continue
		}
		fmt.Printf("\n%s %s\n", ui.Heading("▸"), ui.Heading(current.label))
		fmt.Printf("  %s %s\n", ui.Label("Глав в группе:"), ui.Highlight(fmt.Sprintf("%d", len(current.chapters))))
		staging, err := os.MkdirTemp("", "dwmng-*")
		if err != nil {
			return err
		}
		downloaded, downloadErr := stageUnit(ctx, provider, manga, current.chapters, staging, opts.Workers)
		if downloadErr != nil {
			_ = os.RemoveAll(staging)
			return fmt.Errorf("%s: %w", current.label, downloadErr)
		}
		for _, format := range missing {
			base := safeName(manga.Title + " - " + current.stem)
			var final string
			if format == "images" {
				final = filepath.Join(titleDir, base+" (images)")
				err = copyImageTree(downloaded, final)
			} else {
				final = filepath.Join(titleDir, base+"."+format)
				tmp := final + ".part"
				_ = os.Remove(tmp)
				err = pack.Write(tmp, format, manga, current.label, downloaded)
				if err == nil {
					err = os.Rename(tmp, final)
				}
				if err != nil {
					_ = os.Remove(tmp)
				}
			}
			if err != nil {
				_ = os.RemoveAll(staging)
				return fmt.Errorf("создание %s: %w", format, err)
			}
			fmt.Printf("  %s %s\n", ui.Success("✓"), ui.File(final))
		}
		_ = os.RemoveAll(staging)
	}
	fmt.Printf("\n%s\n", ui.Success("Готово: все выбранные группы обработаны."))
	return nil
}

func stageUnit(ctx context.Context, provider source.Provider, manga model.Manga, chapters []model.Chapter, root string, workers int) ([]model.DownloadedChapter, error) {
	out := make([]model.DownloadedChapter, 0, len(chapters))
	for chapterIndex, chapter := range chapters {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		label := chapterLabel(chapter, chapterIndex)
		fmt.Printf("  %s %s %s\n", ui.Muted("•"), ui.Label("Глава"), ui.Highlight(label))
		fmt.Printf("    %s\n", ui.Muted("получаю список страниц..."))
		pageURLs, err := provider.Pages(ctx, manga, chapter)
		if err != nil {
			return nil, fmt.Errorf("глава %s: %w", label, err)
		}
		if len(pageURLs) == 0 {
			return nil, fmt.Errorf("глава %s не содержит страниц", label)
		}
		chapterDir := filepath.Join(root, fmt.Sprintf("%03d_%s", chapterIndex+1, safeName(label)))
		if err := os.MkdirAll(chapterDir, 0o755); err != nil {
			return nil, err
		}
		files, err := downloadPageSet(ctx, provider, pageURLs, chapter.URL, chapterDir, workers)
		if err != nil {
			return nil, fmt.Errorf("глава %s: %w", label, err)
		}
		fmt.Printf("    %s %s\n", ui.Success("✓"), ui.Muted(fmt.Sprintf("Загружено страниц: %d", len(files))))
		out = append(out, model.DownloadedChapter{Chapter: chapter, Dir: chapterDir, Pages: files})
	}
	return out, nil
}

func downloadPageSet(ctx context.Context, provider source.Provider, urls []string, referer, dir string, workers int) ([]model.PageFile, error) {
	type result struct {
		index int
		file  model.PageFile
		err   error
	}
	if workers > len(urls) {
		workers = len(urls)
	}
	jobs := make(chan int)
	results := make(chan result, len(urls))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				data, contentType, err := provider.FetchImage(ctx, urls[index], referer)
				if err == nil && (len(data) == 0 || strings.HasPrefix(strings.ToLower(contentType), "text/html")) {
					err = fmt.Errorf("сервер вернул пустой ответ или HTML вместо изображения")
				}
				if err != nil {
					once.Do(func() { firstErr = fmt.Errorf("страница %d: %w", index+1, err); cancel() })
					continue
				}
				ext := imageExtension(contentType, urls[index], data)
				name := fmt.Sprintf("%04d%s", index+1, ext)
				local := filepath.Join(dir, name)
				if err := os.WriteFile(local, data, 0o644); err != nil {
					once.Do(func() { firstErr = err; cancel() })
					continue
				}
				results <- result{index: index, file: model.PageFile{Path: local, Name: name, MIME: contentType}}
			}
		}()
	}
send:
	for i := range urls {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break send
		}
	}
	close(jobs)
	wg.Wait()
	close(results)
	files := make([]model.PageFile, len(urls))
	for item := range results {
		files[item.index] = item.file
	}
	if firstErr != nil {
		return nil, firstErr
	}
	for i, file := range files {
		if file.Path == "" {
			return nil, fmt.Errorf("страница %d не была загружена", i+1)
		}
	}
	return files, nil
}

func imageExtension(contentType, rawURL string, data []byte) string {
	switch {
	case strings.Contains(contentType, "jpeg"), strings.Contains(http.DetectContentType(data), "jpeg"):
		return ".jpg"
	case strings.Contains(contentType, "png"), strings.Contains(http.DetectContentType(data), "png"):
		return ".png"
	case strings.Contains(contentType, "webp"), strings.Contains(http.DetectContentType(data), "webp"):
		return ".webp"
	case strings.Contains(contentType, "gif"), strings.Contains(http.DetectContentType(data), "gif"):
		return ".gif"
	case strings.Contains(contentType, "avif"), strings.Contains(http.DetectContentType(data), "avif"):
		return ".avif"
	}
	u, err := url.Parse(rawURL)
	if err == nil {
		ext := strings.ToLower(path.Ext(u.Path))
		switch ext {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif", ".avif", ".bmp":
			if ext == ".jpeg" {
				return ".jpg"
			}
			return ext
		}
	}
	return ".img"
}

func missingFormats(dir, title string, u unit, formats []string, skip bool) []string {
	var missing []string
	for _, f := range formats {
		base := safeName(title + " - " + u.stem)
		target := filepath.Join(dir, base+"."+f)
		if f == "images" {
			target = filepath.Join(dir, base+" (images)")
		}
		if skip {
			if _, err := os.Stat(target); err == nil {
				continue
			}
		}
		missing = append(missing, f)
	}
	return missing
}

func copyImageTree(chapters []model.DownloadedChapter, final string) error {
	tmp := final + ".part"
	_ = os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.RemoveAll(tmp)
		}
	}()
	for i, ch := range chapters {
		dirName := safeName(chapterLabel(ch.Chapter, i))
		targetDir := filepath.Join(tmp, dirName)
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			return err
		}
		for _, page := range ch.Pages {
			data, err := os.ReadFile(page.Path)
			if err != nil {
				return err
			}
			if err := os.WriteFile(filepath.Join(targetDir, page.Name), data, 0o644); err != nil {
				return err
			}
		}
	}
	_ = os.RemoveAll(final)
	if err := os.Rename(tmp, final); err != nil {
		return err
	}
	ok = true
	return nil
}

func makeUnits(chapters []model.Chapter, mode string) []unit {
	if mode == "single" {
		return []unit{{label: "Все выбранные главы", stem: "Все главы", chapters: chapters}}
	}
	if mode == "chapter" {
		units := make([]unit, 0, len(chapters))
		for _, chapter := range chapters {
			label := chapterLabel(chapter, 0)
			units = append(units, unit{label: label, stem: "Ch." + padNumber(chapter.Number), chapters: []model.Chapter{chapter}})
		}
		return units
	}
	byVolume := map[string][]model.Chapter{}
	var order []string
	for _, chapter := range chapters {
		key := strings.TrimSpace(chapter.Volume)
		if key == "" {
			key = "без тома"
		}
		if _, ok := byVolume[key]; !ok {
			order = append(order, key)
		}
		byVolume[key] = append(byVolume[key], chapter)
	}
	sort.SliceStable(order, func(i, j int) bool { return compareNumber(order[i], order[j]) < 0 })
	units := make([]unit, 0, len(order))
	for _, volume := range order {
		stem := "Без тома"
		if volume != "без тома" {
			stem = "Vol." + padNumber(volume)
		}
		units = append(units, unit{label: stem, stem: stem, chapters: byVolume[volume]})
	}
	return units
}

func filterChapters(chapters []model.Chapter, volumes, numbers string) []model.Chapter {
	out := make([]model.Chapter, 0, len(chapters))
	for _, chapter := range chapters {
		if volumes != "" && !matchesSelector(chapter.Volume, volumes) {
			continue
		}
		if numbers != "" && !matchesSelector(chapter.Number, numbers) {
			continue
		}
		out = append(out, chapter)
	}
	return out
}

func matchesSelector(value, selector string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return false
	}
	for _, token := range strings.Split(selector, ",") {
		token = strings.TrimSpace(token)
		if token == "" {
			continue
		}
		if strings.Contains(token, "-") {
			parts := strings.SplitN(token, "-", 2)
			start, end := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1])
			if start != "" && compareNumber(value, start) < 0 {
				continue
			}
			if end != "" && compareNumber(value, end) > 0 {
				continue
			}
			return true
		}
		if compareNumber(value, token) == 0 {
			return true
		}
	}
	return false
}

func sortChapters(chapters []model.Chapter) {
	sort.SliceStable(chapters, func(i, j int) bool {
		if cmp := compareNumber(chapters[i].Volume, chapters[j].Volume); cmp != 0 {
			if chapters[i].Volume == "" {
				return false
			}
			if chapters[j].Volume == "" {
				return true
			}
			return cmp < 0
		}
		return compareNumber(chapters[i].Number, chapters[j].Number) < 0
	})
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

func chapterLabel(ch model.Chapter, index int) string {
	label := "Глава " + ch.Number
	if strings.TrimSpace(ch.Name) != "" {
		label += " — " + ch.Name
	}
	if ch.Number == "" {
		label = fmt.Sprintf("Глава %03d", index+1)
	}
	return label
}

func padNumber(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return "00"
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil && !strings.Contains(value, ".") {
		if len(value) < 2 {
			return "0" + value
		}
	}
	return value
}

var unsafeName = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]`)

func safeName(value string) string {
	value = unsafeName.ReplaceAllString(value, "_")
	value = strings.TrimSpace(strings.Trim(value, "."))
	if value == "" {
		return "Без названия"
	}
	if len(value) > 150 {
		value = value[:150]
	}
	return value
}

var _ = time.Second
