package visualizer

import (
	"math"
	"strings"
	"testing"
)

func TestDBToLevel(t *testing.T) {
	cases := []struct {
		name string
		db   float64
		want float64
		tol  float64
	}{
		{"silence_neg_inf", math.Inf(-1), 0, 0},
		{"silence_below_floor", -72, 0, 0},
		{"floor", -60, 0, 0},
		{"full_scale", 0, 1, 0},
		{"above_full", 3, 1, 0},
		{"nan", math.NaN(), 0, 0},
		{"mid", -30, math.Pow(0.5, 1.35), 1e-6},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := DBToLevel(tc.db)
			if math.IsNaN(got) || math.Abs(got-tc.want) > tc.tol {
				t.Fatalf("DBToLevel(%v) = %v, want %v", tc.db, got, tc.want)
			}
		})
	}
}

func TestParseAstatsMetadata(t *testing.T) {
	rms, peak, left, right, ok := ParseAstatsMetadata(map[string]any{
		"lavfi.astats.Overall.RMS_level":  "-18.5",
		"lavfi.astats.Overall.Peak_level": "-4.2",
		"lavfi.astats.1.RMS_level":        "-20.0",
		"lavfi.astats.2.RMS_level":        "-16.0",
	})
	if !ok {
		t.Fatal("expected metadata to parse")
	}
	if rms != -18.5 || peak != -4.2 || left != -20.0 || right != -16.0 {
		t.Fatalf("unexpected values: rms=%v peak=%v left=%v right=%v", rms, peak, left, right)
	}

	// -inf should parse cleanly as silence.
	rms, _, _, _, ok = ParseAstatsMetadata(map[string]any{
		"lavfi.astats.Overall.RMS_level": "-inf",
	})
	if !ok || !math.IsInf(rms, -1) {
		t.Fatalf("expected -inf RMS, got %v (ok=%v)", rms, ok)
	}

	// Empty or missing keys return ok=false.
	if _, _, _, _, ok := ParseAstatsMetadata(map[string]any{}); ok {
		t.Fatal("expected empty map to return ok=false")
	}
	if _, _, _, _, ok := ParseAstatsMetadata(nil); ok {
		t.Fatal("expected nil to return ok=false")
	}
}

func TestRendererAudioReactivityAndPauseDecay(t *testing.T) {
	r := New(Config{Width: 60, Height: 4, Bars: 12, UseColor: false})

	// Loud audio drives bars up.
	loud := State{Title: "Time", HasAudio: true, RMSDB: -8, PeakDB: -1, LeftDB: -8, RightDB: -8}
	for i := 0; i < 6; i++ {
		r.Update(loud)
	}
	loudBars := r.BarsSnapshot()
	var loudAvg float64
	for _, v := range loudBars {
		loudAvg += v
	}
	loudAvg /= float64(len(loudBars))
	if loudAvg < 0.25 {
		t.Fatalf("expected loud audio to raise bars, avg=%v", loudAvg)
	}

	// Paused state decays bars toward zero.
	paused := loud
	paused.Paused = true
	for i := 0; i < 12; i++ {
		r.Update(paused)
	}
	pausedBars := r.BarsSnapshot()
	var pausedAvg float64
	for _, v := range pausedBars {
		pausedAvg += v
	}
	pausedAvg /= float64(len(pausedBars))
	if pausedAvg >= loudAvg {
		t.Fatalf("expected paused bars to decay below loud avg (%v >= %v)", pausedAvg, loudAvg)
	}
	if pausedAvg > 0.05 {
		t.Fatalf("expected paused bars near zero, avg=%v", pausedAvg)
	}
}

func TestRendererNoColorAndQueueFormatting(t *testing.T) {
	r := New(Config{Width: 80, Height: 4, Bars: 16, UseColor: false})
	frame := r.RenderFrame(State{
		Title:         "Wish You Were Here",
		Elapsed:       83,
		Duration:      334,
		PlaylistPos:   2,
		PlaylistCount: 15,
	})
	if strings.Contains(frame, "\x1b[") {
		t.Fatalf("expected no ANSI escapes when UseColor=false, got %q", frame)
	}
	if !strings.Contains(frame, "Wish You Were Here") {
		t.Fatalf("missing title in frame: %q", frame)
	}
	if !strings.Contains(frame, "[3/15]") {
		t.Fatalf("missing queue position [3/15] in frame: %q", frame)
	}
	if !strings.Contains(frame, "01:23 / 05:34") {
		t.Fatalf("missing duration in frame: %q", frame)
	}
	if !strings.Contains(frame, "[n] next") {
		t.Fatalf("expected next control hint for playlist in frame: %q", frame)
	}
}

func TestRendererColorAndResize(t *testing.T) {
	r := New(Config{Width: 80, Height: 3, UseColor: true})
	initial := r.BarCount()
	frame := r.RenderFrame(State{
		Title:    "Breathe",
		Elapsed:  10,
		Duration: 160,
		HasAudio: true,
		RMSDB:    -10,
		PeakDB:   -2,
	})
	if !strings.Contains(frame, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when UseColor=true, got %q", frame)
	}
	if strings.Contains(frame, "[n] next") {
		t.Fatalf("did not expect next hint for single track: %q", frame)
	}
	r.Resize(40)
	if r.BarCount() >= initial {
		t.Fatalf("expected fewer bars after shrinking width: before=%d after=%d", initial, r.BarCount())
	}
}

func TestFormatDurationAndPlainStatus(t *testing.T) {
	if got := FormatDuration(65); got != "01:05" {
		t.Fatalf("got %q, want 01:05", got)
	}
	if got := FormatDuration(3661); got != "1:01:01" {
		t.Fatalf("got %q, want 1:01:01", got)
	}
	if got := FormatDuration(-5); got != "00:00" {
		t.Fatalf("got %q, want 00:00", got)
	}
	status := FormatPlainStatus(State{
		Title:         "Money",
		Elapsed:       125,
		Duration:      382,
		PlaylistPos:   0,
		PlaylistCount: 10,
		Paused:        true,
	})
	want := "Paused: Money [1/10] (02:05 / 06:22)"
	if status != want {
		t.Fatalf("FormatPlainStatus() = %q, want %q", status, want)
	}
}

func TestTruncateWideCharacters(t *testing.T) {
	wide := strings.Repeat("界", 60) // 120 terminal cells
	got := Truncate(wide, 20)
	if w := displayWidth(got); w > 20 {
		t.Fatalf("Truncate(wide, 20) width = %d, want <= 20 (%q)", w, got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("expected ellipsis suffix, got %q", got)
	}

	// Verify ⌚ (U+231A, East Asian Wide = 2 cells each) independently of displayWidth.
	watches := strings.Repeat("⌚", 20) // 40 terminal cells
	gotWatch := Truncate(watches, 11)
	// Max 5 watches (10 cells) + 1 ellipsis (1 cell) = 11 cells.
	if n := strings.Count(gotWatch, "⌚"); n != 5 || gotWatch != "⌚⌚⌚⌚⌚…" {
		t.Fatalf("Truncate(20 watches, 11) = %q (watches=%d), want 5 watches + ellipsis", gotWatch, n)
	}
}

func TestSanitizeTitleAndRendering(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"csi_screen_clear", "\x1b[2J\x1b[HTime\x1b[31m!", "Time!"},
		{"osc_bel_title", "\x1b]0;Evil Title\x07Good Song", "Good Song"},
		{"osc_st_title", "\x1b]2;Evil\x1b\\Track", "Track"},
		{"charset_escape", "\x1b(BTime", "Time"},
		{"invalid_utf8", "A\xffBC", "A\ufffdBC"},
		{"c1_csi", "\xc2\x9b31mRed\xc2\x9b0m Song", "Red Song"},
		{"multiline_and_tabs", "Line 1\nLine 2\r\n\tLine 3", "Line 1 Line 2 Line 3"},
		{"bell_bs_del", "A\aB\bC\x7fD", "ABCD"},
		{"only_controls", "\x1b[2J\n\t\r\x07\x7f", ""},
		{"wide_unicode_kept", "夜の街 \x1b[32m🎵\x1b[0m\nMix", "夜の街 🎵 Mix"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := SanitizeTitle(tc.in); got != tc.want {
				t.Fatalf("SanitizeTitle(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	// RenderLines and FormatPlainStatus must both strip control/escape chars and stay on one line.
	evil := "\x1b[2J\x1b]0;pwn\x07Track\nLine2\r\t\x1b[31mRed"
	r := New(Config{Width: 80, Height: 2, UseColor: false})
	lines := r.RenderLines(State{Title: evil})
	titleLine := lines[2]
	if strings.Contains(titleLine, "\x1b") || strings.ContainsAny(titleLine, "\r\n\t\x07") {
		t.Fatalf("unsanitized title line: %q", titleLine)
	}
	if !strings.Contains(titleLine, "Track Line2 Red") {
		t.Fatalf("unexpected title line: %q", titleLine)
	}
	plain := FormatPlainStatus(State{Title: evil})
	if strings.Contains(plain, "\x1b") || strings.ContainsAny(plain, "\r\n\t\x07") {
		t.Fatalf("unsanitized plain status: %q", plain)
	}
	if !strings.Contains(plain, "Track Line2 Red") {
		t.Fatalf("unexpected plain status: %q", plain)
	}
	// Controls-only title falls back to Unknown track.
	if fallback := FormatPlainStatus(State{Title: "\x1b[2J\n\x07"}); !strings.Contains(fallback, "Unknown track") {
		t.Fatalf("expected Unknown track fallback, got %q", fallback)
	}
}
