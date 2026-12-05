package pack

import (
	"archive/zip"
	"crypto/sha256"
	"fmt"
	"html"
	"mime"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/L33kr/dwmng/internal/model"
)

type epubPage struct {
	File   model.PageFile
	Number int
	Title  string
}

func writeEPUB(destination string, manga model.Manga, chapters []model.DownloadedChapter) error {
	var pages []epubPage
	for _, chapter := range chapters {
		chapterTitle := "Глава " + chapter.Chapter.Number
		if chapter.Chapter.Name != "" {
			chapterTitle += " — " + chapter.Chapter.Name
		}
		for _, page := range chapter.Pages {
			pages = append(pages, epubPage{File: page, Number: len(pages) + 1, Title: chapterTitle})
		}
	}
	if len(pages) == 0 {
		return fmt.Errorf("EPUB не может быть пустым")
	}

	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(file)
	ok := false
	defer func() {
		_ = zw.Close()
		_ = file.Close()
		if !ok {
			_ = os.Remove(destination)
		}
	}()

	// EPUB requires the mimetype entry to be first and stored without compression.
	if err := writeZipStored(zw, "mimetype", []byte("application/epub+zip")); err != nil {
		return err
	}
	if err := writeZipBytes(zw, "META-INF/container.xml", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container">
  <rootfiles><rootfile full-path="OEBPS/content.opf" media-type="application/oebps-package+xml"/></rootfiles>
</container>`)); err != nil {
		return err
	}
	css := []byte("html,body{margin:0;padding:0;background:#111;color:#eee}body{display:flex;align-items:center;justify-content:center;min-height:100vh}img{display:block;max-width:100%;max-height:100vh;width:auto;height:auto;object-fit:contain}h1{font:1rem sans-serif;text-align:center}")
	if err := writeZipBytes(zw, "OEBPS/styles.css", css); err != nil {
		return err
	}

	manifest := strings.Builder{}
	spine := strings.Builder{}
	nav := strings.Builder{}
	nav.WriteString(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops" xml:lang="ru" lang="ru" dir="rtl">
<head><title>` + html.EscapeString(manga.Title) + `</title><link rel="stylesheet" type="text/css" href="styles.css"/></head>
<body><nav epub:type="toc" id="toc"><h1>` + html.EscapeString(manga.Title) + `</h1><ol>`)
	manifest.WriteString(`<item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/><item id="css" href="styles.css" media-type="text/css"/>`)
	for _, page := range pages {
		ext := strings.ToLower(filepath.Ext(page.File.Name))
		if ext == "" {
			ext = ".img"
		}
		imageName := fmt.Sprintf("images/page-%04d%s", page.Number, ext)
		pageName := fmt.Sprintf("page-%04d.xhtml", page.Number)
		if err := writeZipFile(zw, "OEBPS/"+imageName, page.File.Path); err != nil {
			return err
		}
		mediaType := mediaTypeFor(page.File.MIME, ext)
		manifest.WriteString(fmt.Sprintf(`<item id="image-%d" href="%s" media-type="%s"/>`, page.Number, imageName, html.EscapeString(mediaType)))
		manifest.WriteString(fmt.Sprintf(`<item id="page-%d" href="%s" media-type="application/xhtml+xml"/>`, page.Number, pageName))
		spine.WriteString(fmt.Sprintf(`<itemref idref="page-%d"/>`, page.Number))
		xhtml := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<html xmlns="http://www.w3.org/1999/xhtml" xml:lang="ru" lang="ru" dir="rtl">
<head><title>%s — стр. %d</title><link rel="stylesheet" type="text/css" href="styles.css"/></head>
<body><h1>%s</h1><img src="%s" alt="%s — страница %d"/></body></html>`,
			html.EscapeString(page.Title), page.Number, html.EscapeString(page.Title), imageName, html.EscapeString(manga.Title), page.Number)
		if err := writeZipBytes(zw, "OEBPS/"+pageName, []byte(xhtml)); err != nil {
			return err
		}
		nav.WriteString(fmt.Sprintf(`<li><a href="%s">%s — %d</a></li>`, pageName, html.EscapeString(page.Title), page.Number))
	}
	nav.WriteString("</ol></nav></body></html>")
	if err := writeZipBytes(zw, "OEBPS/nav.xhtml", []byte(nav.String())); err != nil {
		return err
	}

	hash := sha256.Sum256([]byte(manga.Source + ":" + manga.URL + ":" + manga.Title))
	identifier := fmt.Sprintf("urn:uuid:%x", hash[:16])
	var creators strings.Builder
	for _, author := range manga.Authors {
		creators.WriteString("<dc:creator>" + html.EscapeString(author) + "</dc:creator>")
	}
	opf := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<package xmlns="http://www.idpf.org/2007/opf" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:dcterms="http://purl.org/dc/terms/" xmlns:rendition="http://www.idpf.org/vocab/rendition/#" version="3.0" unique-identifier="pub-id" xml:lang="ru" dir="rtl">
<metadata><dc:identifier id="pub-id">%s</dc:identifier><dc:title>%s</dc:title><dc:language>ru</dc:language>%s
<meta property="dcterms:modified">%s</meta><meta property="rendition:layout">pre-paginated</meta><meta property="rendition:spread">auto</meta><meta property="rendition:orientation">auto</meta>
</metadata><manifest>%s</manifest><spine page-progression-direction="rtl">%s</spine></package>`,
		identifier, html.EscapeString(manga.Title), creators.String(), time.Now().UTC().Format("2006-01-02T15:04:05Z"), manifest.String(), spine.String())
	if err := writeZipBytes(zw, "OEBPS/content.opf", []byte(opf)); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	ok = true
	return nil
}

func writeZipStored(zw *zip.Writer, name string, data []byte) error {
	header := &zip.FileHeader{Name: name, Method: zip.Store}
	w, err := zw.CreateHeader(header)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func mediaTypeFor(raw, ext string) string {
	if mediaType, _, err := mime.ParseMediaType(raw); err == nil && strings.HasPrefix(mediaType, "image/") {
		return mediaType
	}
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".avif":
		return "image/avif"
	default:
		return "application/octet-stream"
	}
}
