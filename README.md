# dwmng

Консольный загрузчик манги с русскоязычных сайтов. Написан на Go, работает в Linux/macOS/Windows и собирается в один бинарный файл.

## Источники

| Источник | Ссылка на тайтл | Поиск |
|---|---|---|
| MangaLib | Да (mangalib.me, mangalib.org) | Да |
| ReadManga | Да | Пока нет |
| MintManga | Да | Пока нет |
| SelfManga | Да | Пока нет |

MangaLib использует публичные GET-методы API api.cdnlibs.org. ReadManga/MintManga/SelfManga используют HTML страницы тайтла и данные rm_h.readerDoInit на странице главы. У сайтов нет гарантии стабильности неофициальных API и разметки: если сайт изменит формат, соответствующий адаптер потребуется обновить.

## Форматы и структура

Поддерживаются:
- **CBZ** — ZIP-архив изображений с ComicInfo.xml, подходит для Komga, Kavita, KOReader и других комикс-читалок;
- **ZIP** — тот же набор изображений с обычным расширением;
- **PDF** — отдельный файл на выбранный том или главу;
- **EPUB** — EPUB 3 с одной страницей-комиксом на XHTML-страницу, направление чтения RTL;
- **images** — обычные папки с главами и страницами.

По умолчанию программа создаёт один файл на том. Главы внутри архива хранятся в отдельных папках, а страницы имеют нумерацию с ведущими нулями.

Пример:
~~~text
downloads/
└── Страна самоцветов/
    ├── Страна самоцветов - Vol.01.cbz
    ├── Страна самоцветов - Vol.01.pdf
    └── Страна самоцветов - Vol.02.epub
~~~

PDF-экспорт в первой версии использует стандартные декодеры Go для JPEG, PNG и GIF. CBZ/ZIP/EPUB сохраняют оригинальные файлы страниц, в том числе WebP/AVIF, если их отдаёт источник. Поддержка CBR/RAR пока не реализована.

## Установка

Нужен Go 1.22 или новее. Для запуска собранной программы дополнительные библиотеки не нужны.

~~~bash
git clone https://github.com/L33kr/dwmng.git
cd dwmng
go build -o dwmng ./cmd/dwmng
./dwmng help
~~~

Для установки в $GOPATH/bin:
~~~bash
go install ./cmd/dwmng
~~~

## Использование

### Поиск MangaLib

~~~bash
dwmng search "Страна самоцветов"
dwmng search "Берсерк" --limit 10
~~~

### Информация о тайтле и главах

~~~bash
dwmng info "https://mangalib.me/ru/manga/3445--houseki-no-kuni"
~~~

### Скачать тома в нескольких форматах

~~~bash
dwmng download "https://mangalib.me/ru/manga/3445--houseki-no-kuni" \
  --format cbz,pdf,epub \
  --out ~/Manga
~~~

### Выбрать тома или главы

~~~bash
# Томá 1–3
dwmng download URL --volumes 1-3 --format cbz

# Главы 1–10 и 12
dwmng download URL --chapters 1-10,12 --format cbz,pdf

# Один архив на главу
dwmng download URL --mode chapter --format cbz

# Один архив на все выбранные главы
dwmng download URL --mode single --format epub
~~~

### Скачать с ReadManga / MintManga / SelfManga

Передайте ссылку на страницу тайтла:
~~~bash
dwmng info "https://readmanga.live/..."
dwmng download "https://readmanga.live/..." --format cbz,pdf
~~~

Для закрытых страниц можно передать собственную Cookie-строку из браузера через переменную окружения. Она не сохраняется в файлы и не выводится в лог:
~~~bash
export DWMNG_COOKIE='name=value; another=value'
dwmng download "https://readmanga.live/..." --format cbz
~~~

Для глав MangaLib, которые сам сайт отдаёт только после авторизации, можно передать собственный API-токен:
~~~bash
export MANGALIB_TOKEN='your-token'
dwmng download "https://mangalib.me/..." --format cbz
~~~

Токены и cookies не нужно публиковать, добавлять в issue или коммитить в репозиторий. Храните их в переменных окружения и отзывайте, если они случайно раскрылись.

## Параметры

| Параметр | Значение по умолчанию | Описание |
|---|---|---|
| --format | cbz | Список форматов через запятую: cbz,zip,pdf,epub,images |
| --mode | volume | volume — по томам; chapter — по главам; single — один файл |
| --volumes | все | Фильтр томов, например 1-3 |
| --chapters | все | Фильтр глав, например 1-10,12,20.5 |
| --out | downloads | Каталог сохранения |
| --workers | 4 | Параллельные загрузки страниц |
| --skip-existing | true | Пропускать уже готовые файлы; выключить через --skip-existing=false |

Загрузка продолжается с пропуском готовых файлов. Каждый архив сначала записывается во временный файл и только после успешной сборки получает конечное имя.

## Разработка

~~~bash
go test ./...
go vet ./...
~~~

### Архитектура

- internal/source — интерфейс источника и выбор адаптера по домену;
- internal/source/mangalib — клиент API MangaLib, лимит запросов и CDN;
- internal/source/readmanga — адаптер сайтов ReadManga/MintManga/SelfManga;
- internal/download — выбор глав, группировка по томам, загрузка страниц и продолжение;
- internal/pack — упаковка CBZ/ZIP/PDF/EPUB.

## Ограничения и ответственное использование

- Программа запрашивает обычные страницы и изображения, доступные текущему аккаунту/посетителю.
- Не обходит CAPTCHA, paywall, DRM, антибот-защиту, закрытые аккаунты или иные ограничения доступа.
- Не реализует оплату, скачивание платных глав или обход авторизации.
- Соблюдайте правила сайтов, права переводчиков и правообладателей и законы вашей страны. Используйте программу для материалов, которые разрешено сохранять.

## Что использовалось как архитектурные ориентиры

При проектировании изучены:
- [metafates/mangal](https://github.com/metafates/mangal) — CLI, выбор глав и экспорт;
- [koshiex/mangalib-dl](https://github.com/koshiex/mangalib-dl) — современный MangaLib API-клиент, CDN и томовые CBZ;
- [lirix360/ReadmangaGrabber](https://github.com/lirix360/ReadmangaGrabber) — сайты ReadManga/MintManga/SelfManga и раскладка глав по томам;
- [aeviww/lib-downloader](https://github.com/aeviww/lib-downloader) — разделение общего клиента CDNLibs и отдельных провайдеров.

Код этих проектов не копировался; реализации написаны для этого репозитория.
