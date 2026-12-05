package pack

import (
	"archive/zip"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/L33kr/dwmng/internal/model"
)

func TestWriteSupportedFormats(t *testing.T) {
	dir := t.TempDir()
	imgPath := filepath.Join(dir, "0001.png")
	img := image.NewRGBA(image.Rect(0, 0, 8, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.White)
		}
	}
	f, err := os.Create(imgPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	manga := model.Manga{Title: "Тест", Source: "Test", URL: "https://example.invalid/title"}
	chapters := []model.DownloadedChapter{{
		Chapter: model.Chapter{Volume: "1", Number: "1", Name: "Глава"},
		Pages: []model.PageFile{{Path: imgPath, Name: "0001.png", MIME: "image/png"}},
	}}
	for _, format := range []string{"cbz", "zip", "pdf", "epub"} {
		target := filepath.Join(dir, "out."+format)
		if err := Write(target, format, manga, "Vol.01", chapters); err != nil {
			t.Fatalf("%s: %v", format, err)
		}
		data, err := os.ReadFile(target)
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: output not written", format)
		}
		if format == "pdf" && !strings.HasPrefix(string(data), "%PDF-1.4") {
			t.Fatal("PDF header is missing")
		}
		if format == "cbz" || format == "zip" || format == "epub" {
			reader, err := zip.OpenReader(target)
			if err != nil {
				t.Fatalf("%s: invalid zip: %v", format, err)
			}
			if len(reader.File) == 0 {
				t.Fatalf("%s: empty zip", format)
			}
			_ = reader.Close()
		}
	}
}
