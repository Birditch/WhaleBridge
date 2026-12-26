package term

import (
	"cmp"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"

	"whalebridge/internal/exit"
	"whalebridge/internal/platform"
)

// What --color and WHALE_COLOR may say.
const (
	Auto   = "auto"   // colour where a terminal shows it
	Always = "always" // colour wherever the text goes
	Never  = "never"
)

// Asked is what --color said, "" where it was not written.
var Asked string

// Known reports whether --color or WHALE_COLOR may say this. Saying nothing
// is the same as auto.
func Known(choice string) bool {
	return slices.Contains([]string{"", Auto, Always, Never}, choice)
}

// Take reads --color off the front of a command line, written as
// --color=never or as --color never.
func Take(args []string) ([]string, error) {
	for len(args) > 0 {
		choice, joined := strings.CutPrefix(args[0], "--color=")
		switch {
		case joined:
			args = args[1:]
		case args[0] == "--color":
			if args = args[1:]; len(args) > 0 {
				choice, args = args[0], args[1:]
			} else {
				choice = ""
			}
		default:
			return args, nil
		}
		if choice == "" || !Known(choice) {
			return nil, exit.Misuse("--color 请填 auto、always 或 never，例如 whale --color=never status")
		}
		Asked = choice
	}
	return args, nil
}

// For decides whether what is written to w gets colour. Something that is
// not a file, such as a buffer, is no terminal.
func For(w io.Writer) Paint {
	f, file := w.(*os.File)
	screen := file && platform.Terminal(f)
	// A console that cannot be told to follow escape sequences would print
	// them, whatever was asked for.
	return Paint{decide(Asked, os.Getenv, screen) && (!screen || prepare(f))}
}

// decide is the rule. What was said to this program itself goes first, on the
// command line before the environment. Then comes what the environment says
// to every program, and last whether anybody is looking.
func decide(asked string, env func(string) string, screen bool) bool {
	switch cmp.Or(asked, env("WHALE_COLOR")) {
	case Always:
		return true
	case Never:
		return false
	}
	switch {
	case forces(env("FORCE_COLOR")), forces(env("CLICOLOR_FORCE")):
		return true
	case env("NO_COLOR") != "", env("TERM") == "dumb":
		return false
	}
	return screen
}

// forces reports whether a variable that asks for colour does. By custom 0
// is a way of writing that it does not.
func forces(v string) bool { return v != "" && v != "0" && v != "false" }

// Style is what a piece of text is to the person who reads it.
type Style string

// The styles, as the terminal knows them.
const (
	Plain  Style = ""
	OK     Style = "32" // in order, or done: green
	Warn   Style = "33" // waiting, switched off, worth a look: yellow
	Bad    Style = "31" // broken: red
	Accent Style = "36" // something to type, open or copy: cyan
	Dim    Style = "2"  // labels, and what is beside the point
	Bold   Style = "1"  // names and headings
)

// Paint styles the text that goes to one stream. The zero value leaves all
// text as it is.
type Paint struct{ on bool }

// In puts a piece of text in a style. A style ends where the text does, so
// one is never put inside another. Blanks have nothing to show it on.
func (p Paint) In(s Style, text string) string {
	if !p.on || s == Plain || strings.TrimSpace(text) == "" {
		return text
	}
	return "\x1b[" + string(s) + "m" + text + "\x1b[0m"
}

func (p Paint) OK(text string) string     { return p.In(OK, text) }
func (p Paint) Warn(text string) string   { return p.In(Warn, text) }
func (p Paint) Bad(text string) string    { return p.In(Bad, text) }
func (p Paint) Accent(text string) string { return p.In(Accent, text) }
func (p Paint) Dim(text string) string    { return p.In(Dim, text) }
func (p Paint) Bold(text string) string   { return p.In(Bold, text) }

// typed is a whale command in the middle of a sentence: the words after it,
// up to the first that is not written in ASCII. What stands in angle or
// square brackets is for the person to fill in, in any language.
var typed = regexp.MustCompile(`(?:sudo )?\bwhale -{0,2}[a-z][!-~]*(?: (?:<[^<>\n]*>|\[[^\[\]\n]*\]|[!-;=?-Z^-~])+)*`)

// Prose styles what there is to type in a text: the commands in its
// sentences, and the lines set in by two spaces, which is how this program
// writes a command that stands by itself. Such a line may say what the command
// is for in front of it, up to a colon, or behind it, after a gap.
func (p Paint) Prose(text string) string {
	if !p.on {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if !strings.HasPrefix(line, "  ") {
			lines[i] = typed.ReplaceAllStringFunc(line, p.Accent)
			continue
		}
		from, to := 2, len(line)
		if gap := strings.Index(line[from:], "  "); gap >= 0 {
			to = from + gap
		}
		if colon := strings.Index(line[from:to], "："); colon >= 0 {
			from += colon + len("：")
		}
		lines[i] = line[:from] + p.Accent(line[from:to]) + line[to:]
	}
	return strings.Join(lines, "\n")
}

// Lead styles what a text says first, and in the rest what there is to type.
// The first thing said ends at a full stop, a colon or a bracket, or where a
// command begins: a line in colour from end to end is harder to read than one
// in none.
func (p Paint) Lead(s Style, text string) string {
	if !p.on {
		return text
	}
	end := len(text)
	if i := strings.IndexAny(text, "。：（；\n"); i > 0 {
		end = i
	}
	if at := typed.FindStringIndex(text[:end]); at != nil && at[0] > 0 {
		end = at[0]
	}
	return p.In(s, text[:end]) + p.Prose(text[end:])
}
