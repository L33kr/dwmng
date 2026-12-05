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
	"time"

	"github.com/L33kr/dwmng/internal/download"
	"github.com/L33kr/dwmng/internal/source"
)

const version = "0.2.0"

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
  dwmng search "название" [--source all] [--limit 50] [--timeout 20]
  dwmng info <ссылка-на-тайтл>
  dwmng download <ссылка-на-тайтл> [параметры]

Команды:
  sources              список встроенных источников
  search               общий поиск по всем источникам
  info                 показать название и список глав
  download             скачать главы и собрать файлы по томам
  version              версия программы

Параметры search:
  --source all         all, mangalib, readmanga, seimanga, selfmanga, remanga, mangabuff, desu.me
  --limit 50           максимум результатов
  --timeout 20         таймаут на каждый источник в секундах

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
  dwmng search "Берсерк" --source remanga
  dwmng info "https://mangalib.me/ru/manga/3445--houseki-no-kuni"
  dwmng download "https://mangalib.me/ru/manga/3445--houseki-no-kuni" --format cbz,pdf,epub
  dwmng download "https://readmanga.live/example" --volumes 1-2 --format cbz

`, version)
}

func printSources() {
	fmt.Println("Источники поиска и загрузки:")
	fmt.Println("  MangaLib       mangalib.me / mangalib.org")
	fmt.Println("  ReadManga      3.readmanga.ru")
	fmt.Println("  SeiManga       1.seimanga.me (бывший MintManga)")
	fmt.Println("  SelfManga      1.selfmanga.live")
	fmt.Println("  ReManga        remanga.org")
	fmt.Println("  MangaBuff      mangabuff.ru")
	fmt.Println("  Desu.Me        desu.uno")
	fmt.Println()
	fmt.Println("Глобальный поиск запускает все семь источников параллельно.")
	fmt.Println("Отдельный источник: dwmng search \"название\" --source remanga")
}

func search(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	sourceName := fs.String("source", "all", "all, mangalib, readmanga, seimanga, selfmanga, remanga, mangabuff, desu.me")
	limit := fs.Int("limit", 50, "максимум результатов")
	timeout := fs.Int("timeout", 20, "таймаут на один источник в секундах")
	if err := fs.Parse(reorderFlags(args, map[string]bool{})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf(`укажите поисковый запрос: dwmng search "название"`)
	}
	query := strings.Join(fs.Args(), " ")
	searchers, err := source.FilterSearchers(source.AllSearchers(), *sourceName)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	fmt.Printf("Ищу \"%s\" в %d источниках...\n", query, len(searchers))
	results, statuses := source.SearchAll(ctx, query, searchers, time.Duration(*timeout)*time.Second)

	fmt.Println("\nИсточники:")
	for _, status := range statuses {
		if status.Err != nil {
			fmt.Printf("  ! %-12s ошибка: %v\n", status.Source, status.Err)
		} else {
			fmt.Printf("  ✓ %-12s %d\n", status.Source, status.Count)
		}
	}
	if *limit > 0 && len(results) > *limit {
		results = results[:*limit]
	}
	if len(results) == 0 {
		fmt.Println("\nНичего не найдено.")
		return nil
	}
	fmt.Printf("\nРезультаты (%d):\n", len(results))
	for i, item := range results {
		fmt.Printf("%2d. [%s] %s\n    %s\n", i+1, item.Source, item.Title, item.URL)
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
