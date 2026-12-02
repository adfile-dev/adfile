package main

import (
	"embed"
	"io"
	"strings"
	"text/template"

	"adfile.dev/adfile/internal/color"
)

// commandTexts is what the commands say at length, each a file beside
// its command: cmd_<name>.txt is what help says of the command, as it
// is printed, and cmd_<name>_<what>.txt a template of something the
// command tells a person.
//
//go:embed cmd_*.txt
var commandTexts embed.FS

// commandText returns a file of [commandTexts]. A name that is no
// file's is a mistake of the program's, which a test of every command
// finds.
func commandText(name string) string {
	data, err := commandTexts.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// description returns what help says of a command, from its file.
func description(name string) string {
	return strings.TrimSpace(commandText(name))
}

// renderRequest is a template of a command's text and what fills it.
type renderRequest struct {
	// Name is the template's file.
	Name string
	Data any
}

// render writes a command's text to w. The template has bold, grey,
// green, yellow and red, each a function of one text that colours it
// where w shows colour and leaves it as it is elsewhere.
func render(w io.Writer, req renderRequest) error {
	shown := color.Enabled(w)
	in := func(c color.Color) func(string) string {
		return func(s string) string {
			if !shown {
				return s
			}
			return color.Sprintf(c, "%s", s)
		}
	}
	t, err := template.New(req.Name).
		Option("missingkey=error").
		Funcs(template.FuncMap{
			"bold":   in(color.Bold),
			"grey":   in(color.Grey),
			"green":  in(color.Green),
			"yellow": in(color.Yellow),
			"red":    in(color.Red),
		}).
		Parse(commandText(req.Name))
	if err != nil {
		return err
	}
	return t.Execute(w, req.Data)
}
