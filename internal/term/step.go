package term

import (
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// SudoPrompt is the prompt sudo shows for a password on macOS.
const SudoPrompt = "Password:"

const waitingHint = "  ... waiting for input above, such as a password: type it and press Return"

// bell has the terminal call for attention, in whatever way it does.
const bell = "\a"

// Downloads follows the downloads in progress in Homebrew's cache across a
// logged step's ticks: each one's size, and the tick it last grew at.
type Downloads struct {
	cache string
	seen  map[string]download
}

type download struct {
	size float64
	grew int
}

// NewDownloads follows the downloads in cache, or none when cache is empty.
func NewDownloads(cache string) *Downloads {
	return &Downloads{cache: cache, seen: map[string]download{}}
}

var downloadName = regexp.MustCompile(`^[0-9a-f]+--`)

// Status returns a logged step's status at tick n, the first being 0, of
// tick seconds each: its name and time so far, then the download that grew
// most of those that grew in the last three ticks, or else the one that grew
// last, as stalled. A download that has not grown since the step began, such
// as one an interrupted run left for resuming, is not shown.
func (d *Downloads) Status(name string, seconds, n, tick int) string {
	type file struct {
		path string
		size float64
	}
	var files []file
	if d.cache != "" {
		paths, _ := filepath.Glob(filepath.Join(d.cache, "downloads", "*.incomplete"))
		sort.Strings(paths)
		for _, p := range paths {
			// A download that finishes between the glob and the stat is gone.
			if info, err := os.Stat(p); err == nil {
				files = append(files, file{p, float64(info.Size())})
			}
		}
	}
	next := map[string]download{}
	var shown, stalled string
	var shownGrowth, shownSize, stalledSize float64
	stalledLast, growing := 0, 0
	for _, f := range files {
		var growth float64
		var last int
		if was, ok := d.seen[f.path]; ok {
			growth = f.size - was.size
			last = was.grew
			if growth > 0 {
				last = n
			}
		} else if n > 0 {
			growth, last = f.size, n
		} else {
			growth, last = 0, -1
		}
		next[f.path] = download{f.size, last}
		if last < 0 {
			continue
		}
		if n-last < 3 {
			growing++
			if shown == "" || growth > shownGrowth {
				shown, shownGrowth, shownSize = f.path, growth, f.size
			}
		} else if stalled == "" || last > stalledLast {
			stalled, stalledLast, stalledSize = f.path, last, f.size
		}
	}
	d.seen = next
	status := fmt.Sprintf("  ... %s, %s", name, duration(seconds))
	if shown != "" {
		status += fmt.Sprintf(": downloading %s, %s, %s/s", downloadOf(shown), size(shownSize), size(shownGrowth/float64(tick)))
		if growing > 1 {
			status += fmt.Sprintf(" (+%d more)", growing-1)
		}
	} else if stalled != "" {
		status += fmt.Sprintf(": %s stalled at %s, no growth for %s", downloadOf(stalled), size(stalledSize), duration((n-stalledLast)*tick))
	}
	return status
}

// downloadOf returns the name of a download Homebrew keeps in progress as
// <sha256>--<name>.incomplete.
func downloadOf(path string) string {
	name := downloadName.ReplaceAllString(filepath.Base(path), "")
	return strings.TrimSuffix(name, ".incomplete")
}

func size(bytes float64) string {
	switch {
	case bytes < 1024:
		return fmt.Sprintf("%d B", int64(bytes))
	case bytes < 1048576:
		return fmt.Sprintf("%d KB", int64(math.Trunc(bytes/1024)))
	case bytes < 1073741824:
		return fmt.Sprintf("%d MB", int64(math.Trunc(bytes/1048576)))
	}
	return fmt.Sprintf("%.1f GB", bytes/1073741824)
}

func duration(s int) string {
	if s < 60 {
		return fmt.Sprintf("%d s", s)
	}
	return fmt.Sprintf("%d min", s/60)
}

// StepView draws a logged step's status while its command runs. On a
// terminal the status is one line redrawn in place, led by the spinner;
// elsewhere it is a line each minute. It is the only writer to Out while it
// runs.
//
// A program writes its prompt with no newline, at the end of the status line,
// so while one asks, nothing clears a line: each write starts on a new one,
// and no status is drawn. A sudo below Root asks, and so does whatever Asking
// sees.
type StepView struct {
	Name      string
	OnTTY     bool
	Downloads *Downloads
	Tick      time.Duration
	Out       io.Writer
	// The process whose sudo children count as asking, and how the
	// processes are listed.
	Root        int
	ProcessTree func() string
	// What a program other than sudo asks for, as Mode.Asking says it, or nil
	// to look for sudo alone.
	Asking func() string
	// EndStopped ends each process group stopped below Root, for a command
	// that never continues one, such as brew: it runs its commands in the
	// background, where the terminal stops one that asks. Ended gets their
	// programs' names.
	EndStopped func(group int)
	Ended      []string

	statusLine string
	columns    int
	n, frame   int
	frozen     bool
	drawn      bool
	start      time.Time
	minutes    int
	waiting    string
	previous   string
	hinted     string
}

// Run draws the step until lines, its filtered output, is closed, printing
// each line it gets.
func (v *StepView) Run(lines <-chan string) {
	v.columns = 80
	v.start = time.Now()
	tick := time.NewTicker(v.Tick)
	defer tick.Stop()
	var frames <-chan time.Time
	if v.OnTTY {
		t := time.NewTicker(FrameTime)
		defer t.Stop()
		frames = t.C
	}
	v.doTick()
	for {
		select {
		case <-tick.C:
			v.n++
			v.endStopped()
			v.doTick()
		case <-frames:
			v.doFrame()
		case line, ok := <-lines:
			if !ok {
				v.clear()
				return
			}
			v.clear()
			fmt.Fprintln(v.Out, line)
			if v.OnTTY && v.waiting == "" {
				v.draw()
			}
		}
	}
}

// asker returns what is asking: a sudo's pid, what another program asks for,
// or "" for none. The sudo is looked for even though most turn the echo off,
// since one that waits for Touch ID leaves the terminal as it was.
func (v *StepView) asker() string {
	if pid := PromptingSudo(v.ProcessTree(), v.Root); pid != "" {
		return pid
	}
	if v.Asking != nil {
		return v.Asking()
	}
	return ""
}

func (v *StepView) endStopped() {
	if v.EndStopped == nil {
		return
	}
	groups, names := StoppedGroups(v.ProcessTree(), v.Root)
	if len(groups) == 0 {
		return
	}
	for _, g := range groups {
		v.EndStopped(g)
	}
	for _, name := range names {
		if !slices.Contains(v.Ended, name) {
			v.Ended = append(v.Ended, name)
		}
	}
	v.clear()
	fmt.Fprintf(v.Out, "  ... ended %s, stopped on a question that could not be asked\n", strings.Join(names, " and "))
}

// draw prints the status at the cursor, the spinner's frame in place of its
// "...", cut short of the terminal's width by room for sudo's prompt, since
// \033[K clears only the cursor's row and the frames redraw its start.
func (v *StepView) draw() {
	fmt.Fprint(v.Out, Cut("  "+Spinner[v.frame%len(Spinner)]+v.statusLine[5:], v.columns-len(SudoPrompt)-1))
	v.drawn, v.frozen = true, false
}

// doFrame draws the spinner's next frame over the drawn status's. Once a
// program has asked, the frames stop until the status is drawn again, since the
// cursor may have left its row.
func (v *StepView) doFrame() {
	if !v.drawn || v.frozen {
		return
	}
	if v.asker() != "" {
		v.frozen = true
		return
	}
	v.frame++
	Frame(v.Out, v.frame)
}

// doTick updates the status and draws it, unless a program is asking, which
// it points at once the same one has asked for a tick.
func (v *StepView) doTick() {
	seconds := int(time.Since(v.start).Seconds())
	tickSeconds := max(int(v.Tick/time.Second), 1)
	v.statusLine = v.Downloads.Status(v.Name, seconds, v.n, tickSeconds)
	v.waiting = v.asker()
	if v.waiting == "" {
		v.hinted = ""
	}
	switch {
	case v.waiting != "":
		// The status stays drawn: a sudo that goes without a Return reaching
		// the terminal, such as one answered by Touch ID, leaves it on the
		// line.
		if v.waiting == v.previous && v.waiting != v.hinted {
			if v.OnTTY {
				fmt.Fprint(v.Out, "\n")
			}
			hint := waitingHint
			if v.OnTTY {
				hint += bell
			}
			fmt.Fprintln(v.Out, hint)
			v.hinted = v.waiting
			v.drawn = false
		}
	case v.OnTTY:
		_, v.columns = Size()
		fmt.Fprint(v.Out, "\r\033[K")
		v.draw()
	case seconds/60 > v.minutes:
		v.minutes = seconds / 60
		fmt.Fprintln(v.Out, v.statusLine)
	}
	v.previous = v.waiting
}

// clear leaves the cursor, on a terminal, at the start of a line holding no
// status, clearing the status line unless a program may have written its
// prompt on the cursor's line.
func (v *StepView) clear() {
	if !v.OnTTY {
		return
	}
	if v.drawn || v.waiting != "" {
		v.waiting = v.asker()
	}
	if v.waiting != "" {
		fmt.Fprint(v.Out, "\n")
	} else if v.drawn {
		fmt.Fprint(v.Out, "\r\033[K")
	}
	v.drawn = false
}
