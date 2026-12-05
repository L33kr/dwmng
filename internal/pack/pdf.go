package pack

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"strings"

	"github.com/L33kr/dwmng/internal/model"
)

type pdfObject struct { body []byte }

func writePDF(destination string, manga model.Manga, chapters []model.DownloadedChapter) error {
	var pages []model.PageFile
	for _, chapter := range chapters {
		pages = append(pages, chapter.Pages...)
	}
	if len(pages) == 0 {
		return fmt.Errorf("PDF не может быть пустым")
	}
	objects := make([]pdfObject, 2+len(pages)*3)
	objects[0].body = []byte("<< /Type /Catalog /Pages 2 0 R >>")
	var kids strings.Builder
	fmt.Fprintf(&kids, "<< /Type /Pages /Count %d /Kids [", len(pages))

	for i, page := range pages {
		width, height, compressed, err := pdfImage(page.Path)
		if err != nil {
			return fmt.Errorf("PDF: страница %s: %w", page.Name, err)
		}
		if width < 1 || height < 1 {
			return fmt.Errorf("PDF: некорректный размер страницы %s", page.Name)
		}
		pageID := 3 + i*3
		imageID := pageID + 1
		contentID := pageID + 2
		fmt.Fprintf(&kids, "%d 0 R ", pageID)
		const maxW, maxH = 595.0, 842.0
		scale := min(maxW/float64(width), maxH/float64(height))
		pageW := float64(width) * scale
		pageH := float64(height) * scale
		content := []byte(fmt.Sprintf("q %.3f 0 0 %.3f 0 0 cm /Im0 Do Q", pageW, pageH))
		objects[pageID-1].body = []byte(fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.3f %.3f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>",
			pageW, pageH, imageID, contentID,
		))
		objects[imageID-1].body = streamObject(fmt.Sprintf(
			"<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>",
			width, height, len(compressed),
		), compressed)
		objects[contentID-1].body = streamObject(fmt.Sprintf("<< /Length %d >>", len(content)), content)
	}
	kids.WriteString("] >>")
	objects[1].body = []byte(kids.String())

	var buffer bytes.Buffer
	buffer.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
	offsets := make([]int, len(objects))
	for i, object := range objects {
		offsets[i] = buffer.Len()
		fmt.Fprintf(&buffer, "%d 0 obj\n", i+1)
		buffer.Write(object.body)
		buffer.WriteString("\nendobj\n")
	}
	xref := buffer.Len()
	fmt.Fprintf(&buffer, "xref\n0 %d\n", len(objects)+1)
	buffer.WriteString("0000000000 65535 f \n")
	for _, offset := range offsets {
		fmt.Fprintf(&buffer, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&buffer, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)

	file, err := os.Create(destination)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, &buffer); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func streamObject(dictionary string, data []byte) []byte {
	var out bytes.Buffer
	out.WriteString(dictionary)
	out.WriteString("\nstream\n")
	out.Write(data)
	out.WriteString("\nendstream")
	return out.Bytes()
}

func pdfImage(filename string) (int, int, []byte, error) {
	file, err := os.Open(filename)
	if err != nil {
		return 0, 0, nil, err
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		return 0, 0, nil, fmt.Errorf("формат не поддерживается PDF-экспортом; CBZ/EPUB сохранят оригинал: %w", err)
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width < 1 || height < 1 || width > 20000 || height > 30000 {
		return 0, 0, nil, fmt.Errorf("недопустимый размер изображения %dx%d", width, height)
	}
	raw := make([]byte, width*height*3)
	pos := 0
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if a < 65535 {
				r += 65535 - a
				g += 65535 - a
				b += 65535 - a
			}
			raw[pos], raw[pos+1], raw[pos+2] = byte(r>>8), byte(g>>8), byte(b>>8)
			pos += 3
		}
	}
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	if _, err := zw.Write(raw); err != nil {
		_ = zw.Close()
		return 0, 0, nil, err
	}
	if err := zw.Close(); err != nil {
		return 0, 0, nil, err
	}
	return width, height, compressed.Bytes(), nil
}
