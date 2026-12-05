package ui

import (
	"os"
	"strings"
)

var enabled bool

// Init enables ANSI styling only for an interactive terminal.
// NO_COLOR and --no-color always take precedence.
func Init(noColor bool) {
	enabled = false
	if noColor || os.Getenv("NO_COLOR") != "" || os.Getenv("CLICOLOR") == "0" {
		return
	}
	if strings.EqualFold(os.Getenv("TERM"), "dumb") {
		return
	}
	if os.Getenv("FORCE_COLOR") != "" {
		enabled = true
		return
	}
	info, err := os.Stdout.Stat()
	enabled = err == nil && info.Mode()&os.ModeCharDevice != 0
}

func paint(code, value string) string {
	if !enabled || value == "" {
		return value
	}
	return "\x1b[" + code + "m" + value + "\x1b[0m"
}

func Brand(value string) string      { return paint("1;38;5;81", value) }
func Heading(value string) string    { return paint("1;38;5;117", value) }
func Title(value string) string      { return paint("1;97", value) }
func Highlight(value string) string  { return paint("1;38;5;221", value) }
func Label(value string) string      { return paint("38;5;110", value) }
func Muted(value string) string      { return paint("38;5;244", value) }
func Success(value string) string    { return paint("1;38;5;114", value) }
func Warning(value string) string    { return paint("1;38;5;214", value) }
func ErrorText(value string) string  { return paint("1;38;5;203", value) }
func Command(value string) string    { return paint("1;38;5;150", value) }
func Option(value string) string     { return paint("38;5;179", value) }
func URL(value string) string        { return paint("4;38;5;75", value) }
func File(value string) string       { return paint("38;5;150", value) }
func Header(value string) string     { return paint("1;38;5;110", value) }

// Source gives each supported site a stable, distinct color.
func Source(name string) string {
	code := "38;5;177"
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "mangalib":
		code = "1;38;5;213"
	case "readmanga":
		code = "1;38;5;75"
	case "seimanga":
		code = "1;38;5;81"
	case "selfmanga":
		code = "1;38;5;114"
	case "remanga":
		code = "1;38;5;214"
	case "mangabuff":
		code = "1;38;5;221"
	case "desu.uno", "desu.me", "desu":
		code = "1;38;5;177"
	case "com-x":
		code = "1;38;5;208"
	case "inkstory":
		code = "1;38;5;159"
	}
	return paint(code, "["+name+"]")
}
