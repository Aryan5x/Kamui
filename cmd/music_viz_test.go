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

func TestVisualizerIsOnByDefaultAndCanBeTurnedOff(t *testing.T) {
	defer func(old bool) { musicVizFlag = old }(musicVizFlag)

	if !musicVizFlag {
		t.Fatal("expected the visualizer to be on by default")
	}
	for _, name := range []string{"visualize", "viz"} {
		flag := musicCmd.Flags().Lookup(name)
		if flag == nil || flag.DefValue != "true" {
			t.Fatalf("expected --%s to default to true, got %+v", name, flag)
		}
		if err := flag.Value.Set("false"); err != nil {
			t.Fatal(err)
		}
		if musicVizFlag {
			t.Fatalf("expected --%s=false to turn the visualizer off", name)
		}
		musicVizFlag = true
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
	if strings.Contains(text, "\x1b[?1049h") || strings.Contains(text, "\x1b[?1049l") {
		t.Fatalf("visualizer must stay inline, found alternate screen sequence: %q", text)
	}
	if !strings.Contains(text, "Safe Title") {
		t.Fatalf("expected sanitized title in frame: %q", text)
	}
	if strings.Contains(text, "\x1b[2J") || strings.Contains(text, "\x1b]0;evil") {
		t.Fatalf("escape sequence leaked into rendered output: %q", text)
	}
	if !strings.HasSuffix(strings.TrimSuffix(text, "\x1b[?25h"), "\n") {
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

func TestVizRendererAdaptsHeightToShortViewports(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "viz-rows.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	vr := newVizRenderer(f, "Fallback", nil, &coverState{})
	snap := player.AudioSnapshot{Title: "Track", Duration: 120}

	settle := func(width, rows int) {
		// The first call at a new size only marks the resize as pending; the
		// renderer clears and re-anchors the frame after resizeSettleTicks
		// stable polls (Windows conhost/ConPTY reflows asynchronously).
		vr.renderWithRows(snap, width, rows)
		for i := 0; i < resizeSettleTicks; i++ {
			vr.renderWithRows(snap, width, rows)
		}
	}

	settle(60, 3)
	if vr.drawnLines != 1 {
		t.Fatalf("rows=3: drawnLines=%d, want 1", vr.drawnLines)
	}
	settle(60, 4)
	if vr.drawnLines != 3 {
		t.Fatalf("rows=4: drawnLines=%d, want 3 (1 bar + title + progress)", vr.drawnLines)
	}
	settle(60, 5)
	if vr.drawnLines != 4 {
		t.Fatalf("rows=5: drawnLines=%d, want 4 (2 bars + title + progress)", vr.drawnLines)
	}
	settle(60, 20)
	if vr.drawnLines != 5 {
		t.Fatalf("rows=20: drawnLines=%d, want 5 (3 bars + title + progress)", vr.drawnLines)
	}

	// Ensure width=0 does not truncate the single-line fallback to 1 char.
	settle(0, 3)
	outBytes, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(outBytes), "Track") {
		t.Fatalf("expected full title when width=0 and rows=3, got %q", string(outBytes))
	}

	// Shrinking below the cover-art threshold should clear stale cover rows.
	vr.cs.lines = 6
	vr.cs.lastURL = "https://example.com/cover.jpg"
	settle(60, 8)
	if vr.cs.lines != 0 || vr.cs.lastURL != "" {
		t.Fatalf("expected cover state cleared at rows=8, got lines=%d lastURL=%q", vr.cs.lines, vr.cs.lastURL)
	}
}

func TestVizRendererRedrawsInPlaceAndResetsOnResize(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "viz-rel.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	vr := newVizRenderer(f, "Fallback", nil, &coverState{})
	// A console row that does not match the frame must not affect drawing.
	vr.cursor = func() (int, int, int, bool) { return 10, 60, 24, true }
	snap := player.AudioSnapshot{Title: "Track", Duration: 120}

	vr.renderWithRows(snap, 60, 24)
	if vr.drawnLines != 5 {
		t.Fatalf("drawnLines=%d, want 5", vr.drawnLines)
	}
	before, _ := os.ReadFile(f.Name())
	vr.renderWithRows(snap, 60, 24)
	got, _ := os.ReadFile(f.Name())
	frame := string(got[len(before):])
	// 5 lines: move up 4 from the previous frame's last line.
	if !strings.HasPrefix(frame, "\x1b[4A") {
		t.Fatalf("expected relative cursor-up move, got %q", frame)
	}
	if strings.Contains(frame, ";1H") || strings.Contains(frame, "[H") {
		t.Fatalf("expected no absolute cursor move, got %q", frame)
	}
	if !strings.HasSuffix(frame, "\x1b[J") {
		t.Fatalf("expected trailing erase below frame, got %q", frame)
	}

	// A resize clears scrollback and viewport, then draws the fresh frame at
	// the top-left with no cursor-up move, so relative redraws restart cleanly.
	before = got
	vr.renderWithRows(snap, 40, 20) // size change: pending
	for i := 0; i < resizeSettleTicks; i++ {
		vr.renderWithRows(snap, 40, 20)
	}
	got, _ = os.ReadFile(f.Name())
	settled := string(got[len(before):])
	if !strings.Contains(settled, "\x1b[2J\x1b[H") {
		t.Fatalf("expected viewport clear after resize, got %q", settled)
	}
	if idx := strings.Index(settled, "\x1b[2J\x1b[H"); idx >= 0 && strings.Contains(settled[idx+len("\x1b[2J\x1b[H"):], "\x1b[4A") {
		t.Fatalf("expected fresh frame at top without cursor-up, got %q", settled)
	}
	before = got
	vr.renderWithRows(snap, 40, 20)
	got, _ = os.ReadFile(f.Name())
	frame = string(got[len(before):])
	if !strings.HasPrefix(frame, "\x1b[4A") {
		t.Fatalf("expected relative redraw after resize, got %q", frame)
	}
	if strings.Contains(frame, ";1H") {
		t.Fatalf("expected no absolute cursor move after resize, got %q", frame)
	}
}

func TestVizRendererSkipsOversizedCoverAndDebouncesResizeRedraw(t *testing.T) {
	f, err := os.Create(filepath.Join(t.TempDir(), "viz-cover.txt"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	const coverURL = "https://example.com/cover.jpg"
	coverData := strings.Repeat("COVER\r\n", 10)
	cs := &coverState{
		wantURL: coverURL,
		cached:  coverResult{url: coverURL, data: []byte(coverData), lines: 10},
	}
	vr := newVizRenderer(f, "Fallback", []string{coverURL}, cs)
	snap := player.AudioSnapshot{Title: "Track", Duration: 120}

	// Cover (10) + viz (5) + safety (1) = 16 > 15, so it must not be drawn.
	vr.renderWithRows(snap, 60, 15)
	if vr.cs.lines != 0 || vr.cs.lastURL != "" {
		t.Fatalf("oversized cover should not draw at rows=15, got lines=%d lastURL=%q", vr.cs.lines, vr.cs.lastURL)
	}

	// Resizing to 18 fits, but drawing pauses until the new size is stable
	// and reflow has settled. Clears may repeat during the settle window, but
	// no frame is drawn until the final settle poll.
	beforeSettle, _ := os.ReadFile(f.Name())
	vr.renderWithRows(snap, 60, 18) // size change: pending
	for i := 1; i < resizeSettleTicks; i++ {
		vr.renderWithRows(snap, 60, 18)
	}
	if vr.drawnLines != 0 {
		t.Fatalf("renderer drew a frame while resize was unsettled")
	}
	// Settle poll clears the viewport and draws the frame at the top-left.
	vr.renderWithRows(snap, 60, 18)
	if vr.cs.lines != 0 {
		t.Fatalf("cover redrew together with resize clear, got lines=%d", vr.cs.lines)
	}
	settledBytes, _ := os.ReadFile(f.Name())
	if !strings.Contains(string(settledBytes[len(beforeSettle):]), "\x1b[2J\x1b[H") {
		t.Fatalf("expected viewport clear on settle, got %q", string(settledBytes[len(beforeSettle):]))
	}
	// The cover waits for the resize debounce (5 stable ticks) after the clear.
	for i := 0; i < 3; i++ {
		vr.renderWithRows(snap, 60, 18)
		if vr.cs.lines != 0 {
			t.Fatalf("cover redrew before resize debounce ended at tick %d", i+1)
		}
	}
	vr.renderWithRows(snap, 60, 18)
	if vr.cs.lines != 10 || vr.cs.lastURL != coverURL {
		t.Fatalf("expected cover drawn after resize settled, got lines=%d lastURL=%q", vr.cs.lines, vr.cs.lastURL)
	}

	// Shrinking clears the cover and suppresses redrawing the same track again
	// even after expanding back and waiting for resize to settle.
	vr.renderWithRows(snap, 60, 10)
	if vr.cs.suppressedURL != coverURL {
		t.Fatalf("expected cover suppressed at rows=10, got suppressed=%q", vr.cs.suppressedURL)
	}
	for i := 0; i < resizeSettleTicks; i++ {
		vr.renderWithRows(snap, 60, 10)
	}
	if vr.cs.lines != 0 || vr.cs.lastURL != "" {
		t.Fatalf("expected cover cleared at rows=10, got lines=%d lastURL=%q", vr.cs.lines, vr.cs.lastURL)
	}
	for i := 0; i < resizeSettleTicks+8; i++ {
		vr.renderWithRows(snap, 60, 20)
	}
	if vr.cs.lines != 10 || vr.cs.lastURL != coverURL {
		t.Fatalf("cover should reappear after resize settles, got lines=%d lastURL=%q", vr.cs.lines, vr.cs.lastURL)
	}

	// Horizontal resize must emit viewport clear (\x1b[2J\x1b[H) so wrapped
	// bar fragments from Windows conhost/ConPTY never linger on screen.
	vr.renderWithRows(snap, 40, 20)
	for i := 0; i < resizeSettleTicks; i++ {
		vr.renderWithRows(snap, 40, 20)
	}
	outBytes, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(outBytes), "\x1b[2J\x1b[H") {
		t.Fatalf("expected viewport clear on horizontal resize, got %q", string(outBytes))
	}
}
