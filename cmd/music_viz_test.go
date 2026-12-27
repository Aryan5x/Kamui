package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sakshamcozykun/kamui/internal/player"
)

func TestYoutubeThumbnailURL(t *testing.T) {
	if got := youtubeThumbnailURL("abc123"); got != "https://i.ytimg.com/vi/abc123/mqdefault.jpg" {
		t.Fatalf("got %q", got)
	}
	if got := youtubeThumbnailURL("  "); got != "" {
		t.Fatalf("expected empty URL for blank ID, got %q", got)
	}
}

func TestTrimCoverTrailingBlankLines(t *testing.T) {
	got := string(trimCoverTrailingBlankLines([]byte("row1\nrow2\n\n\r\n")))
	want := "row1\nrow2\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if empty := trimCoverTrailingBlankLines([]byte("\n\r\n")); len(empty) != 0 {
		t.Fatalf("expected empty result for blank input, got %q", string(empty))
	}
}

func TestCoverForPosition(t *testing.T) {
	covers := []string{"https://example.com/1.jpg", "https://example.com/2.jpg"}
	if got := coverForPosition(covers, 1); got != covers[1] {
		t.Fatalf("got %q, want %q", got, covers[1])
	}
	if got := coverForPosition(covers, -1); got != covers[0] {
		t.Fatalf("got %q, want %q", got, covers[0])
	}
	if got := coverForPosition(covers, 5); got != covers[0] {
		t.Fatalf("got %q, want %q", got, covers[0])
	}
	if got := coverForPosition(nil, 0); got != "" {
		t.Fatalf("expected empty URL, got %q", got)
	}
}

func TestNormalizeCoverNewlines(t *testing.T) {
	got := string(normalizeCoverNewlines([]byte("row1\nrow2\n")))
	want := "row1\r\nrow2\r\n"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	// Already CRLF should not be doubled.
	if got := string(normalizeCoverNewlines([]byte("row1\r\nrow2\r\n"))); got != want {
		t.Fatalf("double CRLF: got %q, want %q", got, want)
	}
	// Binary graphics payloads must remain untouched.
	for _, seq := range []string{"\x1bP0;0qdata\n", "\x1b_Ga=T;data\n", "\x1b]1337;File=a:b\n"} {
		if got := string(normalizeCoverNewlines([]byte(seq))); got != seq {
			t.Fatalf("binary payload mutated: got %q, want %q", got, seq)
		}
	}
}

func TestShouldVisualizeRespectsGuards(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "out.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if shouldVisualize(true, f) {
		t.Fatal("expected false for non-TTY output")
	}
	if shouldVisualize(false, os.Stdout) {
		t.Fatal("expected false when flag is off")
	}
	t.Setenv("NO_COLOR", "1")
	if shouldVisualize(true, os.Stdout) {
		t.Fatal("expected false when NO_COLOR=1")
	}
}

func TestVizRendererHidesAndRestoresCursorAndSanitizesTitle(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "viz.txt")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	vr := newVizRenderer(f, "Fallback", nil, &coverState{})
	vr.Render(player.AudioSnapshot{
		Title:    "\x1b[2J\x1b]0;evil\x07Safe\nTitle",
		Position: 12,
		Duration: 120,
		Track:    1,
		Tracks:   3,
	}, 60)
	vr.Close()
	_ = f.Close()

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	if !strings.HasPrefix(text, "\x1b[?25l") {
		t.Fatalf("expected cursor hide prefix, got %q", text[:min(len(text), 16)])
	}
	if !strings.HasSuffix(text, "\x1b[?25h") {
		t.Fatalf("expected cursor restore suffix, got %q", text[max(0, len(text)-16):])
	}
	if !strings.Contains(text, "Safe Title") {
		t.Fatalf("expected sanitized title in frame: %q", text)
	}
	if strings.Contains(text, "\x1b[2J") || strings.Contains(text, "\x1b]0;evil") {
		t.Fatalf("escape sequence leaked into rendered output: %q", text)
	}
	if strings.HasSuffix(strings.TrimSuffix(text, "\x1b[?25h"), "\n") == false {
		t.Fatalf("expected Close to end on a fresh line")
	}
}

func TestVizRendererClearAfterCloseErasesFullFrame(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "viz-clear.txt")
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatal(err)
	}
	cs := &coverState{lines: 10, lastURL: "https://example.com/cover.jpg"}
	vr := newVizRenderer(f, "Fallback", nil, cs)
	vr.Render(player.AudioSnapshot{Title: "Track 1", Duration: 100}, 60)
	vr.Close()
	vr.Clear()
	_ = f.Close()

	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	// 3 spectrum + title + progress = 5 lines -> move up 4 + 1 trailing newline + 10 cover = 15.
	if !strings.Contains(string(raw), "\x1b[15A\r\x1b[J") {
		t.Fatalf("expected Clear() after Close() to move up 15 rows, got %q", string(raw))
	}
	if cs.lines != 0 || cs.lastURL != "" {
		t.Fatalf("expected coverState reset after Clear(), got lines=%d lastURL=%q", cs.lines, cs.lastURL)
	}
}
