package model

type Manga struct {
	Slug          string
	Title         string
	OriginalTitle string
	Description   string
	Authors       []string
	CoverURL      string
	Source        string
	URL           string
}

type Chapter struct {
	ID         int64
	ExternalID string
	Volume     string
	Number     string
	Name       string
	Branch     string
	URL        string
	BranchID   int64
}

type PageFile struct {
	Path string
	Name string
	MIME string
}

type DownloadedChapter struct {
	Chapter Chapter
	Dir     string
	Pages   []PageFile
}
