package pack

import (
	"archive/zip"
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/L33kr/dwmng/internal/model"
)

func Write(destination, format string, manga model.Manga, volume string, chapters []model.DownloadedChapter) error {
	switch format {
	case "cbz", "zip":
		return writeArchive(destination, manga, volume, chapters)
	case "pdf":
		return writePDF(destination, manga, chapters)
	case "epub":
		return writeEPUB(destination, manga, chapters)
	default:
		return fmt.Errorf("неподдерживаемый формат %q", format)
	}
}

func writeArchive(destination string, manga model.Manga, volume string, chapters []model.DownloadedChapter) error {
	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(file)
	completed := false
	defer func() {
		_ = zw.Close()
		_ = file.Close()
		if !completed {
			_ = os.Remove(destination)
		}
	}()

	info, err := comicInfo(manga, volume, chapters)
	if err != nil {
		return err
	}
	if err := writeZipBytes(zw, "ComicInfo.xml", info); err != nil {
		return err
	}
	for i, chapter := range chapters {
		chapterDir := archiveChapterName(chapter.Chapter, i)
		pages := append([]model.PageFile(nil), chapter.Pages...)
		sort.SliceStable(pages, func(i, j int) bool { return pages[i].Name < pages[j].Name })
		for _, page := range pages {
			entry := chapterDir + "/" + filepath.Base(page.Name)
			if err := writeZipFile(zw, entry, page.Path); err != nil {
				return err
			}
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	completed = true
	return nil
}

func writeZipBytes(zw *zip.Writer, name string, data []byte) error {
	w, err := zw.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func writeZipFile(zw *zip.Writer, name, filename string) error {
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	w, err := zw.CreateHeader(&zip.FileHeader{Name: filepath.ToSlash(name), Method: zip.Deflate})
	if err != nil {
		return err
	}
	_, err = io.Copy(w, bufio.NewReader(file))
	return err
}

func comicInfo(manga model.Manga, volume string, chapters []model.DownloadedChapter) ([]byte, error) {
	type ComicInfo struct {
		XMLName xml.Name `xml:"ComicInfo"`
		Title   string   `xml:"Title,omitempty"`
		Series  string   `xml:"Series,omitempty"`
		Volume  string   `xml:"Volume,omitempty"`
		Writer  string   `xml:"Writer,omitempty"`
		Summary string   `xml:"Summary,omitempty"`
		LanguageISO string `xml:"LanguageISO,omitempty"`
		Manga   string   `xml:"Manga,omitempty"`
		PageCount int    `xml:"PageCount,omitempty"`
	}
	var authors []string
	for _, author := range manga.Authors {
		authors = append(authors, author)
	}
	pageCount := 0
	for _, chapter := range chapters {
		pageCount += len(chapter.Pages)
	}
	value := ComicInfo{
		Title: volume, Series: manga.Title, Volume: strings.TrimPrefix(volume, "Vol."),
		Writer: strings.Join(authors, ", "), Summary: manga.Description,
		LanguageISO: "rus", Manga: "YesAndRightToLeft", PageCount: pageCount,
	}
	data, err := xml.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(data, '\n')...), nil
}

func archiveChapterName(ch model.Chapter, index int) string {
	number := strings.TrimSpace(ch.Number)
	if number == "" {
		number = fmt.Sprintf("%03d", index+1)
	}
	name := strings.TrimSpace(ch.Name)
	name = strings.NewReplacer("/", "_", "\\", "_", ":", "_").Replace(name)
	if name != "" {
		return fmt.Sprintf("Ch.%s - %s", number, name)
	}
	return "Ch." + number
}
