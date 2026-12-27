package player

import (
	"io"
	"os"
	"strings"
	"sync"
	"unicode"

	"github.com/sakshamcozykun/kamui/internal/picker"
	"golang.org/x/term"
)

// Console is the terminal used for the now-playing line and its keys. Open it
// once per command and share it between playback sessions, because a pending
// key read cannot be cancelled and handed over to a second reader.
type Console struct {
	out   io.Writer
	width func() int
	// raw switches the terminal to single-key input and returns the function
	// that restores it. It is nil when standard input is not a terminal.
	raw  func() (restore func(), err error)
	next func() (picker.Key, error)
	once sync.Once
	keys chan picker.Key
}

// OpenConsole returns the controlling console, or nil when standard output is
// not a terminal and a line that updates in place would only add noise.
func OpenConsole() *Console {
	if !term.IsTerminal(int(os.Stdout.Fd())) || os.Getenv("TERM") == "dumb" {
		return nil
	}
	ui := picker.New(os.Stdin, os.Stdout)
	c := &Console{
		out: os.Stdout,
		width: func() int {
			w, _, err := term.GetSize(int(os.Stdout.Fd()))
			if err != nil {
				return 0
			}
			return w
		},
	}
	if ui.Interactive() {
		c.raw, c.next = ui.RawMode, ui.NextKey
	}
	return c
}

// startKeys enables single-key input. The channel is nil when keys are
// unavailable, and restore is always safe to call.
func (c *Console) startKeys() (keys <-chan picker.Key, restore func()) {
	if c.raw == nil {
		return nil, func() {}
	}
	undo, err := c.raw()
	if err != nil {
		return nil, func() {}
	}
	c.once.Do(func() {
		c.keys = make(chan picker.Key, 16)
		go c.readKeys()
	})
	// Drop keys typed before this session took over the terminal.
	for {
		select {
		case <-c.keys:
		default:
			return c.keys, undo
		}
	}
}

func (c *Console) readKeys() {
	for {
		key, err := c.next()
		if err != nil {
			return
		}
		select {
		case c.keys <- key:
		default: // nobody is listening; do not block the reader
		}
	}
}

// statusLine redraws one terminal line in place. It overwrites with spaces
// instead of using escape codes, which older Windows consoles do not support.
type statusLine struct {
	out  io.Writer
	last string
	used int
}

func (s *statusLine) draw(text string) {
	if text == s.last {
		return
	}
	w := displayWidth(text)
	pad := ""
	if s.used > w {
		pad = strings.Repeat(" ", s.used-w)
	}
	_, _ = io.WriteString(s.out, "\r"+text+pad)
	s.last, s.used = text, w
}

// finish leaves the last status visible and moves to the next line.
func (s *statusLine) finish() {
	if s.last != "" {
		_, _ = io.WriteString(s.out, "\r\n")
		s.last, s.used = "", 0
	}
}

// runeWidth is the number of terminal cells r takes: none for combining and
// invisible characters, two for East Asian wide characters and emoji.
func runeWidth(r rune) int {
	switch {
	case unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf):
		return 0
	case r >= 0x1100 && r <= 0x115F,
		r >= 0x2E80 && r <= 0x303E,
		r >= 0x3041 && r <= 0xA4CF,
		r >= 0xAC00 && r <= 0xD7A3,
		r >= 0xF900 && r <= 0xFAFF,
		r >= 0xFE30 && r <= 0xFE6F,
		r >= 0xFF00 && r <= 0xFF60,
		r >= 0xFFE0 && r <= 0xFFE6,
		r >= 0x1F300 && r <= 0x1FAFF,
		r >= 0x20000 && r <= 0x3FFFD:
		return 2
	}
	return 1
}

func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		w += runeWidth(r)
	}
	return w
}

// fitWidth shortens s to at most width terminal cells.
func fitWidth(s string, width int) string {
	if displayWidth(s) <= width {
		return s
	}
	if width <= 3 {
		return strings.Repeat(".", max(width, 0))
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := runeWidth(r)
		if used+w > width-3 {
			break
		}
		b.WriteRune(r)
		used += w
	}
	return strings.TrimRight(b.String(), " ") + "..."
}

// plainText keeps remote text on one line and removes control characters, so
// a track title cannot move the cursor or send terminal commands.
func plainText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
