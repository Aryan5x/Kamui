package player

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveSubtitle(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "Dune.SRT")
	if err := os.WriteFile(valid, []byte("1\n00:00:01,000 --> 00:00:02,000\nHello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.Abs(valid)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ResolveSubtitle(valid)
	if err != nil {
		t.Fatalf("ResolveSubtitle(valid) error = %v", err)
	}
	if got != want {
		t.Errorf("ResolveSubtitle(valid) = %q, want %q", got, want)
	}

	if got, err := ResolveSubtitle("  "); err != nil || got != "" {
		t.Errorf("ResolveSubtitle(blank) = %q, %v; want empty, nil", got, err)
	}

	if _, err := ResolveSubtitle(dir); err == nil {
		t.Error("ResolveSubtitle(directory) succeeded, want error")
	}
	if _, err := ResolveSubtitle(filepath.Join(dir, "missing.srt")); err == nil {
		t.Error("ResolveSubtitle(missing) succeeded, want error")
	}

	bad := filepath.Join(dir, "poster.png")
	if err := os.WriteFile(bad, []byte("not a subtitle"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveSubtitle(bad); err == nil {
		t.Error("ResolveSubtitle(unsupported extension) succeeded, want error")
	}
}

func TestPlaybackArgs(t *testing.T) {
	without := playbackArgs("Dune", "")
	if len(without) != 1 || without[0] != "--force-media-title=Dune" {
		t.Errorf("playbackArgs without subtitle = %v", without)
	}

	with := playbackArgs("Dune", `C:\subs\Dune.srt`)
	if len(with) != 2 || with[0] != "--force-media-title=Dune" || with[1] != `--sub-file=C:\subs\Dune.srt` {
		t.Errorf("playbackArgs with subtitle = %v", with)
	}
}
