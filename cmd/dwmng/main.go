package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"strings"
	"syscall"

	"github.com/L33kr/dwmng/internal/download"
	"github.com/L33kr/dwmng/internal/source"
	"github.com/L33kr/dwmng/internal/source/mangalib"
)

const version = "0.1.0"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "Ошибка:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		printUsage()
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		printUsage()
		return nil
	case "version", "--version", "-v":
		fmt.Printf("dwmng %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		return nil
	case "sources":
		printSources()
		return nil
	case "search":
		return search(args[1:])
	case "info":
		return info(args[1:])
	case "download", "dl":
		return downloadCommand(args[1:])
	default:
		printUsage()
		return fmt.Errorf("неизвестная команда %q", args[0])
	}
}

func printUsage() {
	fmt.Printf(`dwmng %s — консольный загрузчик манги

Использование:
  dwmng sources
  dwmng search "название" [--source mangalib]
  dwmng info <ссылка-на-тайтл>
  dwmng download <ссылка-на-тайтл> [параметры]

Команды:
  sources              список встроенных источников
  search               поиск тайтла (пока MangaLib)
  info                 показать название и список глав
  download             скачать главы и собрать файлы по томам
  version              версия программы

Параметры download:
  --format cbz,pdf     форматы: cbz, zip, pdf, epub, images
  --mode volume        volume (по томам), chapter (по главам), single (один файл)
  --volumes 1-3        фильтр томов
  --chapters 1-10,12   фильтр номеров глав
  --out downloads      каталог сохранения
  --workers 4          параллельная загрузка страниц
  --skip-existing      пропускать готовые файлы (по умолчанию true)

Примеры:
  dwmng search "Страна самоцветов"
  dwmng info "https://mangalib.me/ru/manga/3445--houseki-no-kuni"
  dwmng download "https://mangalib.me/ru/manga/3445--houseki-no-kuni" --format cbz,pdf,epub
  dwmng download "https://readmanga.live/example" --volumes 1-2 --format cbz

`, version)
}

func printSources() {
	fmt.Println("Встроенные источники:")
	fmt.Println("  mangalib.me / mangalib.org       MangaLib (API)")
	fmt.Println("  readmanga.*                      ReadManga")
	fmt.Println("  mintmanga.*                      MintManga")
	fmt.Println("  selfmanga.*                      SelfManga")
	fmt.Println()
	fmt.Println("Поиск по названию пока реализован для MangaLib; остальные источники принимают прямую ссылку на тайтл.")
}

func search(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	sourceName := fs.String("source", "mangalib", "источник поиска")
	limit := fs.Int("limit", 20, "максимум результатов")
	if err := fs.Parse(reorderFlags(args, map[string]bool{})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf(`укажите поисковый запрос: dwmng search "название"`)
	}
	if !strings.EqualFold(*sourceName, "mangalib") {
		return fmt.Errorf("поиск пока доступен только на MangaLib; для других источников передайте прямую ссылку")
	}
	client := mangalib.New()
	results, err := client.Search(context.Background(), strings.Join(fs.Args(), " "))
	if err != nil {
		return err
	}
	if *limit > 0 && len(results) > *limit {
		results = results[:*limit]
	}
	if len(results) == 0 {
		fmt.Println("Ничего не найдено.")
		return nil
	}
	for i, item := range results {
		if item.URL == "" && item.Slug != "" {
			item.URL = "https://mangalib.me/ru/manga/" + item.Slug
		}
		fmt.Printf("%2d. %s\n    %s\n", i+1, item.Title, item.URL)
	}
	return nil
}

func info(args []string) error {
	fs := flag.NewFlagSet("info", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("использование: dwmng info <ссылка-на-тайтл>")
	}
	provider, err := source.ForURL(fs.Arg(0))
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	manga, chapters, err := provider.Resolve(ctx, fs.Arg(0))
	if err != nil {
		return err
	}
	fmt.Printf("Название: %s\n", manga.Title)
	if manga.OriginalTitle != "" {
		fmt.Printf("Оригинал: %s\n", manga.OriginalTitle)
	}
	fmt.Printf("Источник: %s\n", provider.Name())
	if len(manga.Authors) > 0 {
		fmt.Printf("Автор: %s\n", strings.Join(manga.Authors, ", "))
	}
	if manga.Description != "" {
		fmt.Printf("Описание: %s\n", strings.TrimSpace(manga.Description))
	}
	fmt.Printf("Глав: %d\n\n", len(chapters))
	fmt.Printf("%-10s %-10s %s\n", "Том", "Глава", "Название")
	fmt.Println(strings.Repeat("-", 60))
	for _, chapter := range chapters {
		volume := chapter.Volume
		if volume == "" {
			volume = "—"
		}
		fmt.Printf("%-10s %-10s %s\n", volume, chapter.Number, chapter.Name)
	}
	return nil
}

func downloadCommand(args []string) error {
	fs := flag.NewFlagSet("download", flag.ContinueOnError)
	format := fs.String("format", "cbz", "cbz,zip,pdf,epub,images (можно перечислить через запятую)")
	mode := fs.String("mode", "volume", "volume, chapter или single")
	volumes := fs.String("volumes", "", "диапазон томов, например 1-3")
	chapters := fs.String("chapters", "", "диапазон глав, например 1-10,12")
	out := fs.String("out", "downloads", "каталог сохранения")
	workers := fs.Int("workers", 4, "число параллельных загрузок страниц")
	skip := fs.Bool("skip-existing", true, "не загружать уже готовые файлы")
	if err := fs.Parse(reorderFlags(args, map[string]bool{"skip-existing": true})); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("использование: dwmng download <ссылка-на-тайтл> [--format cbz,pdf]")
	}
	provider, err := source.ForURL(fs.Arg(0))
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	formats := strings.Split(*format, ",")
	return download.Run(ctx, provider, fs.Arg(0), download.Options{
		OutputDir: *out,
		Formats: formats,
		Mode: *mode,
		Volumes: *volumes,
		Chapters: *chapters,
		Workers: *workers,
		SkipExisting: *skip,
	})
}

func reorderFlags(args []string, boolFlags map[string]bool) []string {
	flags := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positionals = append(positionals, arg)
			continue
		}
		flags = append(flags, arg)
		name := strings.TrimLeft(strings.SplitN(arg, "=", 2)[0], "-")
		if strings.Contains(arg, "=") || boolFlags[name] {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positionals...)
}
