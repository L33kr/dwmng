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
	"github.com/L33kr/dwmng/internal/ui"
)

const version = "0.2.2"

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s %v\n", ui.ErrorText("Ошибка:"), err)
		os.Exit(1)
	}
}

func run(args []string) error {
	filtered := make([]string, 0, len(args))
	noColor := false
	for _, arg := range args {
		if arg == "--no-color" {
			noColor = true
			continue
		}
		filtered = append(filtered, arg)
	}
	ui.Init(noColor)
	args = filtered

	if len(args) == 0 {
		printUsage()
		return nil
	}
	switch args[0] {
	case "help", "-h", "--help":
		printUsage()
		return nil
	case "version", "--version", "-v":
		fmt.Printf("%s %s %s/%s\n", ui.Brand("dwmng"), ui.Muted("v"+version), runtime.GOOS, runtime.GOARCH)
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
	fmt.Printf("%s %s — консольный загрузчик манги\n\n", ui.Brand("dwmng"), ui.Muted("v"+version))
	fmt.Println(ui.Heading("Использование"))
	fmt.Printf("  %s\n", ui.Command("dwmng sources"))
	fmt.Printf("  %s\n", ui.Command("dwmng search \"название\" [--source all] [--limit 50] [--timeout 20]"))
	fmt.Printf("  %s\n", ui.Command("dwmng info <ссылка-на-тайтл>"))
	fmt.Printf("  %s\n\n", ui.Command("dwmng download <ссылка-на-тайтл> [параметры]"))

	fmt.Println(ui.Heading("Команды"))
	printHelpRow("sources", "список встроенных источников")
	printHelpRow("search", "общий поиск по всем источникам")
	printHelpRow("info", "показать название и список глав")
	printHelpRow("download", "скачать главы и собрать файлы по томам")
	printHelpRow("version", "версия программы")

	fmt.Println()
	fmt.Println(ui.Heading("Параметры search"))
	printHelpRow("--source all", "all, mangalib, readmanga, seimanga, selfmanga, remanga, mangabuff, desu.uno, comx, inkstory")
	printHelpRow("--limit 50", "максимум результатов")
	printHelpRow("--timeout 20", "таймаут на каждый источник в секундах")

	fmt.Println()
	fmt.Println(ui.Heading("Параметры download"))
	printHelpRow("--format cbz,pdf", "форматы: cbz, zip, pdf, epub, images")
	printHelpRow("--mode volume", "volume (по томам), chapter (по главам), single (один файл)")
	printHelpRow("--volumes 1-3", "фильтр томов")
	printHelpRow("--chapters 1-10,12", "фильтр номеров глав")
	printHelpRow("--out downloads", "каталог сохранения")
	printHelpRow("--workers 4", "параллельная загрузка страниц")
	printHelpRow("--skip-existing", "пропускать готовые файлы (по умолчанию true)")

	fmt.Println()
	fmt.Println(ui.Heading("Оформление"))
	printHelpRow("--no-color", "отключить цвета для любого запуска")
	printHelpRow("NO_COLOR=1", "отключить цвета через переменную окружения")
	fmt.Println()
	fmt.Println(ui.Heading("Примеры"))
	fmt.Printf("  %s\n", ui.Command("dwmng search \"Страна самоцветов\""))
	fmt.Printf("  %s\n", ui.Command("dwmng search \"Берсерк\" --source remanga"))
	fmt.Printf("  %s\n", ui.Command("dwmng info \"https://mangalib.me/ru/manga/3445--houseki-no-kuni\""))
	fmt.Printf("  %s\n", ui.Command("dwmng download \"https://mangalib.me/ru/manga/3445--houseki-no-kuni\" --format cbz,pdf,epub"))
	fmt.Printf("  %s\n", ui.Command("dwmng download \"https://readmanga.live/example\" --volumes 1-2 --format cbz"))
}

func printHelpRow(option, description string) {
	padding := 24 - len([]rune(option))
	if padding < 2 { padding = 2 }
	fmt.Printf("  %s%s%s\n", ui.Option(option), strings.Repeat(" ", padding), description)
}

func printSources() {
	fmt.Printf("%s\n\n", ui.Heading("Источники поиска и загрузки"))
	printSourceRow("MangaLib", "mangalib.me / mangalib.org")
	printSourceRow("ReadManga", "3.readmanga.ru")
	printSourceRow("SeiManga", "1.seimanga.me (бывший MintManga)")
	printSourceRow("SelfManga", "1.selfmanga.live")
	printSourceRow("ReManga", "remanga.org")
	printSourceRow("MangaBuff", "mangabuff.ru")
	printSourceRow("Desu.Uno", "desu.uno")
	printSourceRow("Com-X", "com-x.life")
	printSourceRow("InkStory", "inkstory.net")
	fmt.Println()
	fmt.Println(ui.Muted("Глобальный поиск запускает все девять источников параллельно."))
	fmt.Printf("%s %s\n", ui.Muted("Отдельный источник:"), ui.Command("dwmng search \"название\" --source remanga"))
}

func printSourceRow(name, domain string) {
	fmt.Printf("  %s  %s\n", ui.Source(name), ui.URL(domain))
}

func search(args []string) error {
	fs := flag.NewFlagSet("search", flag.ContinueOnError)
	sourceName := fs.String("source", "all", "all, mangalib, readmanga, seimanga, selfmanga, remanga, mangabuff, desu.uno, comx, inkstory")
	limit := fs.Int("limit", 50, "максимум результатов")
	timeout := fs.Int("timeout", 20, "таймаут на один источник в секундах")
	if err := fs.Parse(reorderFlags(args, map[string]bool{})); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		return fmt.Errorf("укажите поисковый запрос: dwmng search \"название\"")
	}
	query := strings.Join(fs.Args(), " ")
	searchers, err := source.FilterSearchers(source.AllSearchers(), *sourceName)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	fmt.Printf("%s %s\n", ui.Heading("Поиск"), ui.Highlight(fmt.Sprintf("%q", query)))
	fmt.Printf("%s %s\n", ui.Label("Источников:"), ui.Highlight(fmt.Sprintf("%d", len(searchers))))
	results, statuses := source.SearchAll(ctx, query, searchers, time.Duration(*timeout)*time.Second)

	fmt.Printf("\n%s\n", ui.Heading("Состояние источников"))
	for _, status := range statuses {
		if status.Err != nil {
			fmt.Printf("  %s %s  %s %s\n",
				ui.ErrorText("✗"),
				ui.Source(status.Source),
				ui.ErrorText("ошибка:"),
				ui.Muted(status.Err.Error()),
			)
		} else {
			fmt.Printf("  %s %s  %s\n",
				ui.Success("✓"),
				ui.Source(status.Source),
				ui.Success(fmt.Sprintf("%d найдено", status.Count)),
			)
		}
	}

	if *limit > 0 && len(results) > *limit {
		results = results[:*limit]
	}
	if len(results) == 0 {
		fmt.Printf("\n%s\n", ui.Warning("Ничего не найдено."))
		return nil
	}

	fmt.Printf("\n%s %s\n", ui.Heading("Результаты"), ui.Muted(fmt.Sprintf("(%d)", len(results))))
	for i, item := range results {
		fmt.Printf("  %s  %s  %s\n",
			ui.Muted(fmt.Sprintf("%02d.", i+1)),
			ui.Source(item.Source),
			ui.Title(item.Title),
		)
		fmt.Printf("      %s %s\n", ui.Muted("↳"), ui.URL(item.URL))
		if i+1 < len(results) {
			fmt.Println()
		}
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

	fmt.Printf("%s\n\n", ui.Heading("Информация о тайтле"))
	fmt.Printf("%s  %s\n", ui.Label("Название:"), ui.Title(manga.Title))
	if manga.OriginalTitle != "" {
		fmt.Printf("%s  %s\n", ui.Label("Оригинал:"), manga.OriginalTitle)
	}
	fmt.Printf("%s  %s\n", ui.Label("Источник:"), ui.Source(provider.Name()))
	if len(manga.Authors) > 0 {
		fmt.Printf("%s  %s\n", ui.Label("Автор:"), strings.Join(manga.Authors, ", "))
	}
	if manga.Description != "" {
		fmt.Printf("%s  %s\n", ui.Label("Описание:"), strings.TrimSpace(manga.Description))
	}
	fmt.Printf("%s  %s\n\n", ui.Label("Глав:"), ui.Highlight(fmt.Sprintf("%d", len(chapters))))
	fmt.Println(ui.Heading("Список глав"))
	fmt.Printf("%s  %s  %s\n", ui.Header(fmt.Sprintf("%-10s", "ТОМ")), ui.Header(fmt.Sprintf("%-10s", "ГЛАВА")), ui.Header("НАЗВАНИЕ"))
	fmt.Println(ui.Muted(strings.Repeat("─", 60)))
	for _, chapter := range chapters {
		volume := chapter.Volume
		if volume == "" {
			volume = "—"
		}
		fmt.Printf("%s  %s  %s\n", ui.Muted(fmt.Sprintf("%-10s", volume)), ui.Highlight(fmt.Sprintf("%-10s", chapter.Number)), chapter.Name)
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
		OutputDir:    *out,
		Formats:      formats,
		Mode:         *mode,
		Volumes:      *volumes,
		Chapters:     *chapters,
		Workers:      *workers,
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
