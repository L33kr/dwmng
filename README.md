# dwmng

Консольный загрузчик манги с русскоязычных сайтов. Написан на Go, работает в Linux/macOS/Windows и собирается в один бинарный файл.

## Источники

| Источник | Актуальный домен | Поиск | Скачивание |
|---|---|---:|---:|
| MangaLib | mangalib.me / mangalib.org | Да | Да |
| ReadManga | 3.readmanga.ru и совместимые зеркала | Да | Да |
| SeiManga (бывший MintManga) | 1.seimanga.me | Да | Да |
| SelfManga | 1.selfmanga.live | Да | Да |
| ReManga | remanga.org | Да | Да |
| MangaBuff | mangabuff.ru | Да | Да |
| Desu.Uno | desu.uno | Да | Да |
| Com-X | com-x.life | Да | Да |
| InkStory | inkstory.net | Да | Да |

**Глобальный поиск** параллельно запрашивает все девять источников. Результаты содержат имя сайта и прямую ссылку на тайтл. Ошибка или недоступность одного сайта не мешает показать результаты остальных. Можно ограничить поиск одним источником через `--source`.

MangaLib и ReManga используют JSON API, Desu.Uno — JSON API `/api/manga` и AJAX-поиск `/manga/search/`, MangaBuff — HTML-каталог, Com-X — HTML-поиск и данные глав из window.__DATA__, InkStory — REST API. У InkStory номер тома берётся из поля volume в записи главы API, а не вычисляется из подписи. ReadManga/SeiManga/SelfManga используют общий Grouple HTML движок. API и разметка сторонних сайтов могут меняться. Com-X может возвращать браузерную проверку, а доступность API InkStory зависит от состояния самого сайта; приложение не пытается обходить CAPTCHA или антибот-защиту. Grouple может возвращать HTTP 402 при отказе в доступе, а API InkStory может быть недоступен из-за DNS. Некоторые сайты могут временно отвечать 403/429, показывать CAPTCHA или быть недоступны из конкретной сети; программа такие ограничения не обходит, а показывает ошибку только для соответствующего источника.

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

### Глобальный поиск

По умолчанию поиск идёт по всем девяти подключённым источникам одновременно:

~~~bash
dwmng search "Страна самоцветов"
dwmng search "Берсерк" --limit 20
~~~

Выбрать один сайт и изменить таймаут на каждый источник:

~~~bash
dwmng search "Берсерк" --source remanga
dwmng search "Берсерк" --source mangalib
dwmng search "Берсерк" --source comx
dwmng search "Берсерк" --source inkstory
dwmng search "Берсерк" --source all --timeout 30
~~~

Доступные значения `--source`: `all`, `mangalib`, `readmanga`, `seimanga` (также алиас `mintmanga`), `selfmanga`, `remanga`, `mangabuff`, `desu.uno` (также алиасы `desu` и `desu.me`), `comx` и `inkstory`.

В выводе сначала показывается состояние каждого источника, затем единый нумерованный список с доменом/источником и URL. В интерактивном терминале источник, название тайтла и ссылка выделяются разными цветами; у каждого сайта свой постоянный цвет. Цвета автоматически отключаются при перенаправлении вывода. Для принудительного отключения используйте `--no-color` или переменную окружения `NO_COLOR=1`.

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

### Скачать с других источников

Скачивание по прямой ссылке работает с каждым из поддержанных источников:

~~~bash
dwmng info "https://remanga.org/manga/..."
dwmng download "https://remanga.org/manga/..." --format cbz,pdf

dwmng download "https://mangabuff.ru/manga/..." --format cbz
dwmng download "https://desu.uno/manga/..." --format epub
dwmng info "https://com-x.life/15548-kak-vyzhit-v-akademii.html"
dwmng download "https://com-x.life/15548-kak-vyzhit-v-akademii.html" --format cbz
dwmng info "https://inkstory.net/content/<slug>/chapters"
dwmng download "https://inkstory.net/content/<slug>/chapters" --format cbz
dwmng download "https://1.seimanga.me/..." --format cbz
dwmng download "https://1.selfmanga.live/..." --format cbz
~~~

Для закрытых страниц можно передать собственную Cookie-строку из браузера через переменную окружения. Она не сохраняется в файлы и не выводится в лог:
~~~bash
export DWMNG_COOKIE='name=value; another=value'
dwmng download "https://readmanga.live/..." --format cbz
~~~

Для доступа к страницам, которые требуют авторизации, можно передать собственные токены через окружение. Программа не запрашивает логин/пароль:

~~~bash
export MANGALIB_TOKEN='your-mangalib-token'
export REMANGA_TOKEN='your-remanga-token'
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
| --no-color | авто | Отключить ANSI-цвета во всём выводе |

Загрузка продолжается с пропуском готовых файлов. Каждый архив сначала записывается во временный файл и только после успешной сборки получает конечное имя.

## Разработка

~~~bash
go test ./...
go vet ./...
~~~

### Архитектура

- internal/source — интерфейс источника и выбор адаптера по домену;
- internal/source/mangalib — клиент API MangaLib, лимит запросов и CDN;
- internal/source/readmanga — адаптер ReadManga/SeiManga/SelfManga и поиск Grouple;
- internal/source/remanga — API ReManga;
- internal/source/mangabuff — HTML-поиск и загрузка MangaBuff;
- internal/source/desu — JSON API Desu.Uno;
- internal/source/comx — поиск, чтение window.__DATA__ и загрузка страниц Com-X;
- internal/source/inkstory — REST API InkStory, метаданные томов и расшифровка страниц;
- internal/source/search — параллельный глобальный поиск всех источников;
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
- [vraestoren/remanga.py](https://github.com/vraestoren/remanga.py) — ReManga API;
- [redcatpet/mangayomi-ru-sources](https://github.com/redcatpet/mangayomi-ru-sources) — актуальные русскоязычные источники, Grouple/Lib движки и API-паттерны.
- [aeviww/lib-downloader](https://github.com/aeviww/lib-downloader) — разделение общего клиента CDNLibs и отдельных провайдеров.

Код этих проектов не копировался; реализации написаны для этого репозитория.
