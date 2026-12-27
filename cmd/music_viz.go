package cmd

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/cozykun/goimg"
	"github.com/sakshamcozykun/kamui/internal/player"
	"github.com/sakshamcozykun/kamui/internal/visualizer"
	"golang.org/x/term"
)

// musicVizFlag controls the opt-in --visualize / --viz mode.
var musicVizFlag bool

// shouldVisualize reports whether the inline ANSI visualizer should run.
// Non-TTY stdout, dumb terminals, NO_COLOR, and consoles without VT support
// disable visual output and fall back cleanly to the plain single-line status.
func shouldVisualize(flagOn bool, out *os.File) bool {
	if !flagOn || out == nil {
		return false
	}
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	if !term.IsTerminal(int(out.Fd())) {
		return false
	}
	restore, ok := enableVT(out)
	restore()
	return ok
}

// coverState shares cover-tracking state and an async cover fetch channel
// across fallback retries and consecutive piped radio tracks.
type coverState struct {
	lastURL string
	wantURL string
	lines   int
	mu      sync.Mutex
	cached  coverResult
}

type coverResult struct {
	url   string
	data  []byte
	lines int
}

// vizRenderer implements player.AudioRenderer on top of player.PlayAudio's
// shared IPC, key reader, raw-mode handling, and signal cleanup.
type vizRenderer struct {
	out           *os.File
	fallbackTitle string
	coverURLs     []string
	cs            *coverState
	rend          *visualizer.Renderer
	drawnLines    int
	lastDrawn     int
	endedNewline  bool
	cursorHidden  bool
	restoreVT     func()
	tick          uint64
}

func newVizRenderer(out *os.File, fallbackTitle string, coverURLs []string, cs *coverState) *vizRenderer {
	if out == nil {
		out = os.Stdout
	}
	if cs == nil {
		cs = &coverState{}
	}
	width := 80
	if w, _, err := term.GetSize(int(out.Fd())); err == nil && w > 0 {
		width = w
	}
	return &vizRenderer{
		out:           out,
		fallbackTitle: fallbackTitle,
		coverURLs:     coverURLs,
		cs:            cs,
		rend: visualizer.New(visualizer.Config{
			// Reserve the last column so lines never auto-wrap on Windows consoles.
			Width:    max(width-1, 24),
			Height:   3,
			UseColor: true,
		}),
	}
}

func (v *vizRenderer) Render(snap player.AudioSnapshot, width int) {
	if !v.cursorHidden {
		if v.restoreVT == nil && term.IsTerminal(int(v.out.Fd())) {
			v.restoreVT, _ = enableVT(v.out)
		}
		fmt.Fprint(v.out, "\x1b[?25l")
		v.cursorHidden = true
	}
	if width > 0 {
		v.rend.Resize(max(width-1, 24))
	}
	title := strings.TrimSpace(snap.Title)
	if title == "" {
		title = v.fallbackTitle
	}
	state := visualizer.State{
		Title:    visualizer.SanitizeTitle(title),
		Elapsed:  snap.Position,
		Duration: snap.Duration,
		Paused:   snap.Paused,
		Tick:     v.tick,
	}
	v.tick++
	if snap.Tracks > 1 && snap.Track > 0 {
		state.PlaylistPos = snap.Track - 1
		state.PlaylistCount = snap.Tracks
	} else {
		state.PlaylistPos = -1
	}
	if rms, peak, left, right, ok := visualizer.ParseAstatsMetadata(snap.RawAstats); ok {
		state.HasAudio = true
		state.RMSDB = rms
		state.PeakDB = peak
		state.LeftDB = left
		state.RightDB = right
	}

	v.requestCover(coverForPosition(v.coverURLs, max(state.PlaylistPos, 0)))
	v.applyReadyCover()

	var lines []string
	if width > 0 && width < 25 {
		// Too narrow for the multi-row visualizer minimum (24 cols); draw one
		// clipped line so rows never wrap or break redraw positioning.
		lines = []string{visualizer.Truncate(visualizer.FormatPlainStatus(state), max(width-1, 1))}
	} else {
		lines = v.rend.RenderLines(state)
	}
	var buf strings.Builder
	// Move back to the top row without emitting a trailing newline on the last
	// row, so redraws never scroll the buffer or stack frames on Windows.
	if v.drawnLines > 1 {
		fmt.Fprintf(&buf, "\x1b[%dA", v.drawnLines-1)
	}
	for i, line := range lines {
		if i > 0 {
			buf.WriteString("\r\n")
		}
		buf.WriteString("\r\x1b[2K")
		buf.WriteString(line)
	}
	v.drawnLines = len(lines)
	v.lastDrawn = len(lines)
	v.endedNewline = false
	_, _ = io.WriteString(v.out, buf.String())
}

func (v *vizRenderer) Clear() {
	if term.IsTerminal(int(v.out.Fd())) {
		restore, ok := enableVT(v.out)
		if !ok {
			v.drawnLines = 0
			v.lastDrawn = 0
			v.endedNewline = false
			v.cs.lines = 0
			v.cs.lastURL = ""
			return
		}
		defer restore()
	}
	rows := v.drawnLines
	extra := 0
	if v.endedNewline {
		rows = v.lastDrawn
		extra = 1
	}
	up := v.cs.lines + extra
	if rows > 1 {
		up += rows - 1
	}
	if up > 0 {
		fmt.Fprintf(v.out, "\x1b[%dA\r\x1b[J", up)
	} else if rows > 0 {
		fmt.Fprint(v.out, "\r\x1b[J")
	}
	v.drawnLines = 0
	v.lastDrawn = 0
	v.endedNewline = false
	v.cs.lines = 0
	v.cs.lastURL = ""
}

func (v *vizRenderer) Close() {
	if v.drawnLines > 0 {
		fmt.Fprint(v.out, "\r\n")
		v.lastDrawn = v.drawnLines
		v.endedNewline = true
		v.drawnLines = 0
	}
	if v.cursorHidden {
		fmt.Fprint(v.out, "\x1b[?25h")
		v.cursorHidden = false
	}
	if v.restoreVT != nil {
		v.restoreVT()
		v.restoreVT = nil
	}
}

func (v *vizRenderer) requestCover(nextURL string) {
	if nextURL == "" || nextURL == v.cs.wantURL {
		return
	}
	v.cs.mu.Lock()
	v.cs.wantURL = nextURL
	alreadyCached := v.cs.cached.url == nextURL && len(v.cs.cached.data) > 0
	v.cs.mu.Unlock()
	if alreadyCached {
		return
	}
	go func(u string) {
		res := fetchTrackCover(u, v.out)
		if len(res.data) == 0 {
			return
		}
		v.cs.mu.Lock()
		if res.url == v.cs.wantURL {
			v.cs.cached = res
		}
		v.cs.mu.Unlock()
	}(nextURL)
}

func (v *vizRenderer) applyReadyCover() {
	v.cs.mu.Lock()
	ready := v.cs.cached
	want := v.cs.wantURL
	v.cs.mu.Unlock()
	if ready.url == want && len(ready.data) > 0 && ready.url != v.cs.lastURL {
		v.Clear()
		_, _ = v.out.Write(ready.data)
		v.cs.lines = ready.lines
		v.cs.lastURL = ready.url
	}
}

// youtubeThumbnailURL returns the letterbox-free 16:9 thumbnail URL for a YouTube video ID.
func youtubeThumbnailURL(videoID string) string {
	id := strings.TrimSpace(videoID)
	if id == "" {
		return ""
	}
	return "https://i.ytimg.com/vi/" + id + "/mqdefault.jpg"
}

// fetchTrackCover renders inline album art into memory via goimg, trims extra
// trailing blank lines, and converts bare LF to CRLF for raw-mode textual
// half-block output. Binary graphics protocols (sixel/kitty/iTerm2) keep their
// payload bytes untouched.
func fetchTrackCover(coverURL string, out *os.File) coverResult {
	res := coverResult{url: coverURL}
	if coverURL == "" || out == nil || os.Getenv("NO_COLOR") != "" {
		return res
	}
	if !term.IsTerminal(int(out.Fd())) {
		return res
	}
	cfg := posterConfig()
	if cfg.MaxWidth == 0 && cfg.MaxHeight == 0 {
		if cols, rows, err := term.GetSize(int(out.Fd())); err == nil && cols > 0 && rows > 0 {
			maxRows := rows - 8
			if maxRows < 6 {
				maxRows = 6
			}
			switch cfg.Protocol {
			case goimg.ProtocolSixel, goimg.ProtocolKitty, goimg.ProtocolITerm2:
				cfg.MaxWidth = cols * 10
				cfg.MaxHeight = maxRows * 10
			default:
				w := cols
				if w > 48 {
					w = 48
				}
				cfg.MaxWidth = w
				cfg.MaxHeight = maxRows * 2
			}
		}
	}

	r, w, err := os.Pipe()
	if err != nil {
		return res
	}

	var buf bytes.Buffer
	done := make(chan struct{})
	go func() {
		_, _ = io.Copy(&buf, r)
		close(done)
	}()

	cfg.Output = w
	img := goimg.New(cfg)
	viewErr := img.ViewImage(coverURL)
	_ = w.Close()
	<-done
	_ = r.Close()

	if viewErr != nil && !isSyncError(viewErr) {
		return res
	}
	trimmed := trimCoverTrailingBlankLines(buf.Bytes())
	if len(trimmed) == 0 {
		return res
	}
	res.data = normalizeCoverNewlines(trimmed)
	res.lines = bytes.Count(res.data, []byte("\n"))
	return res
}

// trimCoverTrailingBlankLines removes extra trailing empty lines while keeping
// internal ANSI image sequences intact, ending with exactly one newline.
func trimCoverTrailingBlankLines(raw []byte) []byte {
	trimmed := bytes.TrimRight(raw, "\r\n")
	if len(trimmed) == 0 {
		return nil
	}
	return append(trimmed, '\n')
}

// isBinaryGraphics reports whether payload uses a native terminal image
// protocol (Sixel, Kitty, or iTerm2) whose bytes must not be newline-rewritten.
func isBinaryGraphics(data []byte) bool {
	return bytes.HasPrefix(data, []byte("\x1bP")) ||
		bytes.HasPrefix(data, []byte("\x1b_G")) ||
		bytes.HasPrefix(data, []byte("\x1b]1337;"))
}

// normalizeCoverNewlines ensures textual half-block output uses CRLF so rows
// always start at column 0 when raw mode disables OPOST on Unix terminals.
func normalizeCoverNewlines(data []byte) []byte {
	if len(data) == 0 || isBinaryGraphics(data) {
		return data
	}
	normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
	return bytes.ReplaceAll(normalized, []byte("\n"), []byte("\r\n"))
}

// coverForPosition returns the cover URL for a playlist index, falling back
// to the first entry when the index is unavailable.
func coverForPosition(covers []string, pos int) string {
	if len(covers) == 0 {
		return ""
	}
	if pos >= 0 && pos < len(covers) {
		return covers[pos]
	}
	return covers[0]
}
