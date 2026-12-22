// Package ui is how macelium's output looks: its colors, its marks, and a
// method of Printer for each kind of thing a command says. Other packages
// write plain text themselves and everything else through it, which its
// test checks.
package ui

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/dbaggott/macelium/internal/gitdiff"
	"github.com/dbaggott/macelium/internal/wording"
)

// The SGR sequences macelium draws in. Yellow is this Mac's side and blue
// the state repo's, a pair that stays apart for red-green color blindness,
// and grey is neither's. Green is only a done mark's, and a fixed color,
// since some themes' own green is close to their yellow.
const (
	Bold  = "\033[1m"
	Dim   = "\033[2m"
	Reset = "\033[0m"
	Mac   = "\033[33m"
	Repo  = "\033[94m"
	Grey  = "\033[90m"
	green = "\033[38;5;34m"
)

// The marks that lead a line, which show on a terminal without color too.
const (
	// StepMark leads a step, on the terminal and in the step log.
	StepMark = "==> "
	WarnSign = "⚠"
	doneSign = "✔"
	gutter   = "  │ "
)

// DiffLimit is how many lines of a file or a diff are shown before the rest
// is offered.
const DiffLimit = 30

// Colors reports whether a terminal is drawn on in color.
func Colors() bool { return os.Getenv("NO_COLOR") == "" }

// Paint draws text in sgr when on is true.
func Paint(text, sgr string, on bool) string {
	if !on || sgr == "" {
		return text
	}
	return sgr + text + Reset
}

// DoneMark is the mark of something done, such as a question answered.
func DoneMark(color bool) string { return Paint(doneSign, green, color) }

// Question is a question as it is asked.
func Question(text string) string { return Paint(text, Bold, true) }

// Prompt is a question answered by typing, with its default, which may be
// empty.
func Prompt(question, def string) string {
	if def != "" {
		def = " [" + def + "]"
	}
	return Question(question) + def + ": "
}

var sgrSequence = regexp.MustCompile("\033\\[[0-9;]*m")

// width is how many columns text takes on the screen.
func width(text string) int {
	return utf8.RuneCountInString(sgrSequence.ReplaceAllString(text, ""))
}

// Columns lays rows out in aligned columns, three spaces apart, the last
// column of each row unpadded.
func Columns(rows [][]string) []string {
	var widths []int
	for _, r := range rows {
		for i, cell := range r[:len(r)-1] {
			if i >= len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], width(cell))
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		var b strings.Builder
		for j, cell := range r {
			b.WriteString(cell)
			if j < len(r)-1 {
				b.WriteString(strings.Repeat(" ", widths[j]-width(cell)+3))
			}
		}
		out[i] = b.String()
	}
	return out
}

// Printer writes to a command's output, in bold and in color as it allows.
type Printer struct {
	out         io.Writer
	bold, color bool
}

// New returns a printer to out, which terminal says is one.
func New(out io.Writer, terminal bool) Printer {
	return Printer{out: out, bold: terminal, color: terminal && Colors()}
}

// Paint draws text in sgr when the printer draws in color.
func (p Printer) Paint(text, sgr string) string { return Paint(text, sgr, p.color) }

// PaintIn draws text in sgr inside text drawn in outer, which it goes back
// to after.
func (p Printer) PaintIn(text, sgr, outer string) string {
	if !p.color {
		return text
	}
	return sgr + text + Reset + outer
}

// Warning is text marked as a warning, the sign alone in color, so that
// yellow text still means this Mac's side.
func (p Printer) Warning(text string) string {
	return p.Paint(WarnSign, Bold+Mac) + " " + text
}

func (p Printer) println(text string) { fmt.Fprintln(p.out, text) }

// Rule heads something to read or decide, after a blank line: a section, an
// item or a file. A color in title is drawn with PaintIn, in Bold.
func (p Printer) Rule(title string) {
	const columns = 60
	line := "── " + title + " " + strings.Repeat("─", max(3, columns-width(title)-4))
	p.println("\n" + Paint(line, Bold, p.bold))
}

// Step says what macelium is doing now, after a blank line. What it prints
// follows, up to its StepDone, when it has one.
func (p Printer) Step(name string) {
	p.println("\n" + Paint(StepMark+name, Bold, p.bold))
}

// StepDone says how the step above ended well.
func (p Printer) StepDone(text string) { p.println(p.Ticked(text)) }

// Ticked is text marked as done.
func (p Printer) Ticked(text string) string { return DoneMark(p.color) + " " + text }

// Done says, after a blank line, what is done, or already was, outside a
// step.
func (p Printer) Done(text string) {
	p.println("")
	p.StepDone(text)
}

// Note says something worth knowing, after a blank line.
func (p Printer) Note(text string) { p.println("\n" + text) }

// Warn says something to look out for, after a blank line.
func (p Printer) Warn(text string) { p.Note(p.Warning(text)) }

// Strong is text in bold, when the printer draws in bold.
func (p Printer) Strong(text string) string { return Paint(text, Bold, p.bold) }

// Rows prints a list's rows in aligned columns, indented.
func (p Printer) Rows(rows [][]string) {
	for _, line := range Columns(rows) {
		p.println("  " + line)
	}
}

// Block prints lines behind a gutter, which keeps them apart from the
// headings and choices around them, at most limit of them when limit is not
// 0, and reports whether it left any out.
func (p Printer) Block(lines []string, limit int) bool {
	more := 0
	if limit > 0 && len(lines) > limit {
		more = len(lines) - limit
		lines = lines[:limit]
	}
	for _, line := range lines {
		p.println(gutter + line)
	}
	if more > 0 {
		p.println(fmt.Sprintf("%s… %d more lines", gutter, more))
	}
	return more > 0
}

// Text prints a file's content as a block, in sgr, the color of the side it
// is on.
func (p Printer) Text(content, sgr string, limit int) bool {
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		if line != "" {
			lines[i] = p.Paint(line, sgr)
		}
	}
	return p.Block(lines, limit)
}

// SidesDiff prints a diff from this Mac's version of a file to the state
// repo's, called repo, as a block: under a legend saying whose lines are
// whose, each in its side's color.
func (p Printer) SidesDiff(f gitdiff.File, repo string, limit int) bool {
	lines := f.Header
	if len(f.Lines) > 0 {
		legend := p.Paint(wording.Fill("- only on this {machine}"), Mac) + "   " + p.Paint("+ only in "+repo, Repo)
		lines = append(lines[:len(lines):len(lines)], legend)
	}
	return p.Block(append(lines, p.hunks(f, Mac, Repo)...), limit)
}

// SideDiff prints what changed on one side as a block, in sgr, that side's
// color.
func (p Printer) SideDiff(f gitdiff.File, sgr string, limit int) bool {
	return p.Block(append(f.Header[:len(f.Header):len(f.Header)], p.hunks(f, sgr, sgr)...), limit)
}

// CommitDiff prints what a commit to the state repo does to a file as a
// block: a new file's content, and else its changes.
func (p Printer) CommitDiff(f gitdiff.File, limit int) bool {
	if !f.New {
		return p.SideDiff(f, Repo, limit)
	}
	var lines []string
	for _, line := range f.Header {
		if line != "new file mode 100644" {
			lines = append(lines, line)
		}
	}
	for _, line := range f.Lines {
		if text, ok := strings.CutPrefix(line, "+"); ok {
			lines = append(lines, p.Paint(text, Repo))
		}
	}
	return p.Block(lines, limit)
}

// hunks are a diff's lines, the removed ones in one color and the added
// ones in another, and each hunk's header giving way to where it is.
func (p Printer) hunks(f gitdiff.File, removed, added string) []string {
	lines := make([]string, len(f.Lines))
	for i, line := range f.Lines {
		switch {
		case strings.HasPrefix(line, "@@"):
			line = p.Paint(hunkLocation(line), Grey)
		case strings.HasPrefix(line, "-"):
			line = p.Paint(line, removed)
		case strings.HasPrefix(line, "+"):
			line = p.Paint(line, added)
		}
		lines[i] = line
	}
	return lines
}

// hunkHeader is a hunk's header in a git diff: the start of its lines on
// each side, then what git or chezmoi names as the hunk's context.
var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,\d+)? \+(\d+)(?:,\d+)? @@ ?(.*)$`)

// hunkLocation says where a hunk is, in place of its header: the line it
// starts at in the new version, or in the old one when the new has none,
// and its context, when the header gives one.
func hunkLocation(header string) string {
	m := hunkHeader.FindStringSubmatch(header)
	if m == nil {
		return header
	}
	start := m[2]
	if start == "0" {
		start = m[1]
	}
	loc := "line " + start
	if context := strings.TrimSpace(m[3]); context != "" {
		loc += " · in " + context
	}
	return loc
}
