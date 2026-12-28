// Package visualizer renders a compact, inline terminal music visualizer
// with audio-reactive spectrum bars and a now-playing status line.
// It never enters the alternate screen buffer and emits no ANSI escape
// sequences when color is disabled or output is not a TTY.
package visualizer

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// barBlocks maps normalized bar heights [0, 1] to Unicode block elements.
var barBlocks = []rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}

// asciiBars provides a plain ASCII fallback when ANSI/Unicode styling is off.
var asciiBars = []rune{' ', '.', '-', '=', '#'}

// State holds a single snapshot of playback state for rendering.
type State struct {
	Title         string
	Elapsed       float64
	Duration      float64
	PlaylistPos   int // 0-based index; -1 or 0 with PlaylistCount <= 1 hides queue counter
	PlaylistCount int
	Paused        bool
	Volume        float64
	HasVolume     bool
	// Audio telemetry in dBFS (0 = full scale, -60 or lower = silence).
	// HasAudio is true when real levels were read from mpv's astats filter.
	HasAudio bool
	RMSDB    float64
	PeakDB   float64
	LeftDB   float64
	RightDB  float64
	// Tick advances each animation frame for subtle motion when playing.
	Tick uint64
}

// Config controls rendering dimensions and styling.
type Config struct {
	Width    int  // terminal columns (clamped to >= 24)
	Height   int  // number of spectrum rows (default 4, clamped to 1..6)
	Bars     int  // number of spectrum bars (0 = auto from Width)
	UseColor bool // false disables all ANSI escape sequences (NO_COLOR / non-TTY)
	Compact  bool // single-line status without multi-row bars (used for plain fallback)
}

// Renderer smooths spectrum levels across frames so bars rise quickly and
// fall gradually like a classic terminal equalizer.
type Renderer struct {
	cfg   Config
	bars  []float64
	peaks []float64
	phase float64
}

// New returns a Renderer configured with sensible defaults.
func New(cfg Config) *Renderer {
	if cfg.Width <= 0 {
		cfg.Width = 80
	}
	if cfg.Width < 24 {
		cfg.Width = 24
	}
	if cfg.Height <= 0 {
		cfg.Height = 4
	}
	if cfg.Height > 6 {
		cfg.Height = 6
	}
	if cfg.Bars <= 0 {
		// Leave margin around the bars; max 40 bars keeps the layout tight.
		bars := (cfg.Width - 4) / 2
		if bars < 8 {
			bars = 8
		}
		if bars > 40 {
			bars = 40
		}
		cfg.Bars = bars
	} else {
		// A caller-supplied bar count still has to fit on one terminal row:
		// each bar plus one space between bars.
		maxBars := (cfg.Width + 1) / 2
		if maxBars < 1 {
			maxBars = 1
		}
		if cfg.Bars > maxBars {
			cfg.Bars = maxBars
		}
		if cfg.Bars < 1 {
			cfg.Bars = 1
		}
	}
	return &Renderer{
		cfg:   cfg,
		bars:  make([]float64, cfg.Bars),
		peaks: make([]float64, cfg.Bars),
	}
}

// Resize updates width and bar count without discarding the renderer.
func (r *Renderer) Resize(width int) {
	if width <= 0 {
		return
	}
	if width < 24 {
		width = 24
	}
	if width == r.cfg.Width {
		return
	}
	r.cfg.Width = width
	targetBars := (width - 4) / 2
	if targetBars < 8 {
		targetBars = 8
	}
	if targetBars > 40 {
		targetBars = 40
	}
	if targetBars != len(r.bars) {
		nextBars := make([]float64, targetBars)
		nextPeaks := make([]float64, targetBars)
		copy(nextBars, r.bars)
		copy(nextPeaks, r.peaks)
		r.bars = nextBars
		r.peaks = nextPeaks
		r.cfg.Bars = targetBars
	}
}

// BarCount returns the current number of spectrum bars.
func (r *Renderer) BarCount() int {
	return len(r.bars)
}

// Height returns the number of spectrum rows rendered in full mode.
func (r *Renderer) Height() int {
	return r.cfg.Height
}

// SetHeight updates the number of spectrum rows (clamped to 1..6) without
// discarding smoothed bar levels.
func (r *Renderer) SetHeight(height int) {
	if height < 1 {
		height = 1
	}
	if height > 6 {
		height = 6
	}
	r.cfg.Height = height
}

// LineCount returns the total number of lines RenderFrame outputs.
func (r *Renderer) LineCount() int {
	if r.cfg.Compact {
		return 1
	}
	// spectrum rows + now-playing line + progress/controls line
	return r.cfg.Height + 2
}

// DBToLevel maps a dBFS audio level (typically -60..0) to [0, 1].
func DBToLevel(db float64) float64 {
	if math.IsNaN(db) || math.IsInf(db, -1) || db <= -60 {
		return 0
	}
	if math.IsInf(db, 1) || db >= 0 {
		return 1
	}
	// Mild perceptual curve so quiet passages still show subtle movement.
	norm := (db + 60.0) / 60.0
	return math.Pow(norm, 1.35)
}

// ParseAstatsMetadata extracts RMS, peak, and optional L/R channel dBFS
// values from mpv's `af-metadata/<label>` property map.
func ParseAstatsMetadata(meta any) (rms, peak, left, right float64, ok bool) {
	m, isMap := meta.(map[string]any)
	if !isMap || len(metaMapKeys(m)) == 0 {
		return 0, 0, 0, 0, false
	}
	rms, hasRMS := parseMetaDB(m, "lavfi.astats.Overall.RMS_level")
	peak, hasPeak := parseMetaDB(m, "lavfi.astats.Overall.Peak_level")
	if !hasRMS && !hasPeak {
		return 0, 0, 0, 0, false
	}
	if !hasRMS {
		rms = peak - 6
	}
	if !hasPeak {
		peak = rms
	}
	var hasL, hasR bool
	left, hasL = parseMetaDB(m, "lavfi.astats.1.RMS_level")
	right, hasR = parseMetaDB(m, "lavfi.astats.2.RMS_level")
	if !hasL {
		left = rms
	}
	if !hasR {
		right = rms
	}
	return rms, peak, left, right, true
}

func metaMapKeys(m map[string]any) map[string]any {
	return m
}

func parseMetaDB(m map[string]any, key string) (float64, bool) {
	raw, exists := m[key]
	if !exists || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) {
			return 0, false
		}
		return v, true
	case string:
		s := strings.TrimSpace(v)
		if s == "" {
			return 0, false
		}
		if strings.EqualFold(s, "-inf") {
			return math.Inf(-1), true
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil || math.IsNaN(f) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}

// Update advances the spectrum bar state from the latest playback snapshot.
func (r *Renderer) Update(s State) {
	n := len(r.bars)
	if n == 0 {
		return
	}

	if s.Paused {
		// Decay smoothly while paused without advancing animation phase.
		for i := range r.bars {
			r.bars[i] *= 0.72
			if r.bars[i] < 0.02 {
				r.bars[i] = 0
			}
			r.peaks[i] *= 0.88
			if r.peaks[i] < r.bars[i] {
				r.peaks[i] = r.bars[i]
			}
		}
		return
	}

	r.phase += 0.28
	var overall, peakLvl, leftLvl, rightLvl float64
	if s.HasAudio {
		overall = DBToLevel(s.RMSDB)
		peakLvl = DBToLevel(s.PeakDB)
		leftLvl = DBToLevel(s.LeftDB)
		rightLvl = DBToLevel(s.RightDB)
	} else {
		// Fallback envelope when mpv's astats filter is unavailable.
		// Keeps the display alive and responsive to play/pause without
		// falsely claiming real FFT data.
		overall = 0.34 + 0.16*math.Sin(r.phase*0.53)
		peakLvl = overall + 0.14
		leftLvl = overall
		rightLvl = overall
	}

	for i := 0; i < n; i++ {
		pos := float64(i) / float64(max(n-1, 1))
		// Blend stereo L/R balance across the spectrum width.
		stereo := leftLvl*(1-pos) + rightLvl*pos
		energy := overall*0.55 + stereo*0.25 + peakLvl*0.20

		// Shape bars into a pleasant frequency profile (stronger bass/mids,
		// lively harmonics across upper bands) driven by real amplitude.
		shape := 0.72 + 0.28*math.Sin(pos*math.Pi*1.15)
		wave := 0.62 +
			0.24*math.Sin(r.phase*1.1+float64(i)*0.55) +
			0.14*math.Cos(r.phase*2.3-float64(i)*0.92)
		target := energy * shape * wave
		if s.HasAudio && overall < 0.015 && peakLvl < 0.03 {
			// True silence: let bars drop cleanly to zero.
			target = 0
		}
		target = clamp01(target)

		// Fast attack, smooth release.
		if target >= r.bars[i] {
			r.bars[i] = r.bars[i]*0.30 + target*0.70
		} else {
			r.bars[i] = r.bars[i]*0.74 + target*0.26
		}
		if r.bars[i] >= r.peaks[i] {
			r.peaks[i] = r.bars[i]
		} else {
			r.peaks[i] = math.Max(r.bars[i], r.peaks[i]-0.035)
		}
	}
}

// BarsSnapshot returns a copy of the current normalized bar levels.
func (r *Renderer) BarsSnapshot() []float64 {
	out := make([]float64, len(r.bars))
	copy(out, r.bars)
	return out
}

// RenderLines updates the spectrum and returns the formatted frame lines
// without cursor movement codes.
func (r *Renderer) RenderLines(s State) []string {
	r.Update(s)
	if r.cfg.Compact {
		return []string{FormatPlainStatus(s)}
	}

	lines := make([]string, 0, r.cfg.Height+2)
	for row := r.cfg.Height - 1; row >= 0; row-- {
		lines = append(lines, r.renderBarRow(row))
	}
	lines = append(lines, r.renderTitleLine(s))
	lines = append(lines, r.renderProgressLine(s))
	return lines
}

// RenderFrame renders the visualizer frame as a single string joined with \n.
func (r *Renderer) RenderFrame(s State) string {
	return strings.Join(r.RenderLines(s), "\n")
}

func (r *Renderer) renderBarRow(row int) string {
	var b strings.Builder
	rows := float64(r.cfg.Height)
	for i, val := range r.bars {
		if i > 0 {
			b.WriteByte(' ')
		}
		// Fraction of this cell filled by the bar.
		cell := val*rows - float64(row)
		ch := pickBlock(cell, r.cfg.UseColor)
		if !r.cfg.UseColor {
			b.WriteRune(ch)
			continue
		}
		if ch == ' ' {
			b.WriteByte(' ')
			continue
		}
		b.WriteString(barColor(row, r.cfg.Height))
		b.WriteRune(ch)
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

func pickBlock(cell float64, unicode bool) rune {
	if cell <= 0.02 {
		return ' '
	}
	if cell >= 1 {
		if unicode {
			return barBlocks[len(barBlocks)-1]
		}
		return asciiBars[len(asciiBars)-1]
	}
	if unicode {
		idx := int(math.Round(cell * float64(len(barBlocks)-1)))
		if idx < 1 {
			idx = 1
		}
		if idx >= len(barBlocks) {
			idx = len(barBlocks) - 1
		}
		return barBlocks[idx]
	}
	idx := int(math.Round(cell * float64(len(asciiBars)-1)))
	if idx < 1 {
		idx = 1
	}
	if idx >= len(asciiBars) {
		idx = len(asciiBars) - 1
	}
	return asciiBars[idx]
}

// barColor colors lower rows cyan/green, mid rows yellow, and top rows magenta/red.
func barColor(row, height int) string {
	if height <= 1 {
		return "\x1b[36m"
	}
	ratio := float64(row) / float64(height-1)
	switch {
	case ratio >= 0.8:
		return "\x1b[95m"
	case ratio >= 0.5:
		return "\x1b[36m"
	default:
		return "\x1b[34m"
	}
}

func (r *Renderer) renderTitleLine(s State) string {
	title := SanitizeTitle(s.Title)
	if title == "" {
		title = "Unknown track"
	}
	badge := "▶"
	if s.Paused {
		badge = "⏸"
	}
	queue := ""
	if s.PlaylistCount > 1 && s.PlaylistPos >= 0 {
		queue = fmt.Sprintf("  [%d/%d]", s.PlaylistPos+1, s.PlaylistCount)
	}
	stateText := ""
	if s.Paused {
		stateText = "  PAUSED"
	}
	maxTitle := r.cfg.Width - displayWidth(badge) - displayWidth(queue) - displayWidth(stateText) - 1
	if maxTitle < 4 && stateText != "" {
		stateText = ""
		maxTitle = r.cfg.Width - displayWidth(badge) - displayWidth(queue) - 1
	}
	if maxTitle < 4 && queue != "" {
		queue = ""
		maxTitle = r.cfg.Width - displayWidth(badge) - 1
	}
	if maxTitle < 1 {
		maxTitle = 1
	}
	title = Truncate(title, maxTitle)
	if r.cfg.UseColor {
		return fmt.Sprintf("\x1b[1m%s %s\x1b[0m\x1b[2m%s%s\x1b[0m", badge, title, queue, stateText)
	}
	return fmt.Sprintf("%s %s%s%s", badge, title, queue, stateText)
}

func (r *Renderer) renderProgressLine(s State) string {
	elapsed := FormatDuration(s.Elapsed)
	total := "--:--"
	if s.Duration > 0 {
		total = FormatDuration(s.Duration)
	}
	times := elapsed + " / " + total
	controls := "[space] pause  [n] next  [q] quit"
	if s.PlaylistCount <= 1 {
		controls = "[space] pause  [q] quit"
	}
	// Fit progress bar in whatever space remains; drop hints/bar when narrow.
	barWidth := r.cfg.Width - len(times) - len(controls) - 4
	if barWidth < 6 {
		controls = "[q]"
		barWidth = r.cfg.Width - len(times) - len(controls) - 4
	}
	if barWidth < 4 {
		controls = ""
		barWidth = r.cfg.Width - len(times) - 2
	}
	if barWidth > 32 {
		barWidth = 32
	}
	if barWidth < 4 {
		if r.cfg.UseColor {
			return fmt.Sprintf("\x1b[2m%s\x1b[0m", Truncate(times, r.cfg.Width))
		}
		return Truncate(times, r.cfg.Width)
	}
	bar := renderProgressBar(s.Elapsed, s.Duration, barWidth, r.cfg.UseColor)
	if controls == "" {
		return fmt.Sprintf("%s  %s", bar, times)
	}
	if r.cfg.UseColor {
		return fmt.Sprintf("%s  %s  \x1b[2m%s\x1b[0m", bar, times, controls)
	}
	return fmt.Sprintf("%s  %s  %s", bar, times, controls)
}

func renderProgressBar(elapsed, duration float64, width int, unicode bool) string {
	if width <= 0 {
		return ""
	}
	filled := 0
	if duration > 0 && elapsed > 0 {
		ratio := clamp01(elapsed / duration)
		filled = int(math.Round(ratio * float64(width)))
	}
	fillChar := '#'
	emptyChar := '-'
	if unicode {
		fillChar = '━'
		emptyChar = '─'
	}
	var b strings.Builder
	if unicode {
		b.WriteString("\x1b[36m")
	}
	for i := 0; i < filled; i++ {
		b.WriteRune(fillChar)
	}
	if unicode {
		b.WriteString("\x1b[0m\x1b[2m")
	}
	for i := filled; i < width; i++ {
		b.WriteRune(emptyChar)
	}
	if unicode {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// FormatPlainStatus returns a single ANSI-free status line suitable for
// non-TTY outputs, NO_COLOR=1, or fallback modes.
func FormatPlainStatus(s State) string {
	title := SanitizeTitle(s.Title)
	if title == "" {
		title = "Unknown track"
	}
	prefix := "Playing"
	if s.Paused {
		prefix = "Paused"
	}
	queue := ""
	if s.PlaylistCount > 1 && s.PlaylistPos >= 0 {
		queue = fmt.Sprintf(" [%d/%d]", s.PlaylistPos+1, s.PlaylistCount)
	}
	times := FormatDuration(s.Elapsed)
	if s.Duration > 0 {
		times += " / " + FormatDuration(s.Duration)
	}
	return fmt.Sprintf("%s: %s%s (%s)", prefix, title, queue, times)
}

// FormatDuration formats seconds as MM:SS or H:MM:SS.
func FormatDuration(seconds float64) string {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		return "00:00"
	}
	total := int(math.Round(seconds))
	h := total / 3600
	m := (total % 3600) / 60
	sec := total % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, sec)
	}
	return fmt.Sprintf("%02d:%02d", m, sec)
}

// SanitizeTitle strips ANSI/VT escape sequences and control characters and
// collapses whitespace so untrusted track titles always stay on one safe line.
func SanitizeTitle(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = skipEscapeSequence(s, i)
			continue
		}
		if s[i] == 0xc2 && i+1 < len(s) && s[i+1] == 0x9b {
			// 8-bit CSI (U+009B)
			i = skipCSIBody(s, i+2)
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == '\r' || r == '\n' || r == '\t' || r == '\v' || r == '\f':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// Drop C0/DEL/C1 control characters.
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func skipEscapeSequence(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	switch s[i+1] {
	case '[': // CSI: ESC [ params intermediates final-byte
		return skipCSIBody(s, i+2)
	case ']', 'P', 'X', '^', '_': // OSC / DCS / SOS / PM / APC: terminated by BEL or ST (ESC \)
		j := i + 2
		for j < len(s) {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
			j++
		}
		return len(s)
	default:
		// Consume optional intermediate bytes (0x20..0x2F) and final byte
		// (0x30..0x7E), e.g. character-set selection ESC ( B.
		j := i + 1
		for j < len(s) && s[j] >= 0x20 && s[j] <= 0x2f {
			j++
		}
		if j < len(s) {
			return j + 1
		}
		return len(s)
	}
}

func skipCSIBody(s string, j int) int {
	for j < len(s) {
		c := s[j]
		j++
		if c >= 0x40 && c <= 0x7e {
			return j
		}
	}
	return len(s)
}

// Truncate shortens s to at most maxCells terminal display columns, appending
// an ellipsis when trimmed.
func Truncate(s string, maxCells int) string {
	if maxCells <= 0 {
		return ""
	}
	if displayWidth(s) <= maxCells {
		return s
	}
	if maxCells == 1 {
		for _, r := range s {
			if runeWidth(r) <= 1 {
				return string(r)
			}
			return "…"
		}
		return ""
	}
	limit := maxCells - 1 // reserve 1 cell for "…"
	var b strings.Builder
	used := 0
	for _, r := range s {
		w := runeWidth(r)
		if used+w > limit {
			break
		}
		b.WriteRune(r)
		used += w
	}
	b.WriteRune('…')
	return b.String()
}

// displayWidth returns the approximate terminal column width of s.
func displayWidth(s string) int {
	total := 0
	for _, r := range s {
		total += runeWidth(r)
	}
	return total
}

// runeWidth estimates the terminal cell width of a single Unicode rune without
// adding external dependencies (0 for combining marks, 2 for East Asian Wide /
// Fullwidth and common emoji blocks, 1 otherwise).
func runeWidth(r rune) int {
	switch {
	case r == 0 || r == '\u200d' || r == '\ufe0e' || r == '\ufe0f':
		return 0
	case (r >= 0x0300 && r <= 0x036f) ||
		(r >= 0x1ab0 && r <= 0x1aff) ||
		(r >= 0x1dc0 && r <= 0x1dff) ||
		(r >= 0x20d0 && r <= 0x20ff) ||
		(r >= 0xfe20 && r <= 0xfe2f):
		return 0
	case (r >= 0x1100 && r <= 0x115f) ||
		(r >= 0x231a && r <= 0x231b) ||
		(r >= 0x23e9 && r <= 0x23ec) ||
		r == 0x23f0 || r == 0x23f3 ||
		(r >= 0x25fd && r <= 0x25fe) ||
		(r >= 0x2614 && r <= 0x2615) ||
		(r >= 0x2648 && r <= 0x2653) ||
		r == 0x267f || r == 0x2693 || r == 0x26a1 ||
		(r >= 0x26aa && r <= 0x26ab) ||
		(r >= 0x26bd && r <= 0x26be) ||
		(r >= 0x26c4 && r <= 0x26c5) ||
		r == 0x26ce || r == 0x26d4 || r == 0x26ea ||
		(r >= 0x26f2 && r <= 0x26f3) ||
		r == 0x26f5 || r == 0x26fa || r == 0x26fd ||
		r == 0x2705 || (r >= 0x270a && r <= 0x270b) ||
		r == 0x2728 || r == 0x274c || r == 0x274e ||
		(r >= 0x2753 && r <= 0x2755) || r == 0x2757 ||
		(r >= 0x2795 && r <= 0x2797) ||
		r == 0x27b0 || r == 0x27bf ||
		(r >= 0x2b1b && r <= 0x2b1c) ||
		r == 0x2b50 || r == 0x2b55 ||
		(r >= 0x2e80 && r <= 0xa4cf) ||
		(r >= 0xac00 && r <= 0xd7a3) ||
		(r >= 0xf900 && r <= 0xfaff) ||
		(r >= 0xfe10 && r <= 0xfe19) ||
		(r >= 0xfe30 && r <= 0xfe6f) ||
		(r >= 0xff00 && r <= 0xff60) ||
		(r >= 0xffe0 && r <= 0xffe6) ||
		(r >= 0x1f300 && r <= 0x1faff) ||
		(r >= 0x20000 && r <= 0x3fffd):
		return 2
	default:
		return 1
	}
}

func clamp01(v float64) float64 {
	if math.IsNaN(v) || v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}
