package cmd

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/cozykun/goimg"
	"github.com/sakshamcozykun/kamui/internal/imdb"
)

func clearTerminalEnv(t *testing.T) {
	t.Helper()
	oldFlag := posterModeFlag
	posterModeFlag = ""
	resetPosterNotices()
	t.Cleanup(func() {
		posterModeFlag = oldFlag
		resetPosterNotices()
	})
	for _, key := range []string{
		"KAMUI_POSTER_MODE", "GOIMG_PROTOCOL", "NO_COLOR", "WT_SESSION", "TERM",
		"TERM_PROGRAM", "KITTY_WINDOW_ID", "LC_TERMINAL", "WEZTERM_EXECUTABLE",
		"GHOSTTY_RESOURCES_DIR",
	} {
		t.Setenv(key, "")
	}
}

func TestPosterProtocolWindowsTerminalUsesHalfblock(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("WT_SESSION", "session-id")
	t.Setenv("TERM", "xterm-256color")

	if got := posterProtocol(); got != goimg.ProtocolHalfblock {
		t.Errorf("protocol = %q, want halfblock", got)
	}
	cfg := posterConfig()
	if cfg.MaxWidth != 32 || cfg.MaxHeight != 72 {
		t.Errorf("halfblock bounds = %dx%d, want 32x72", cfg.MaxWidth, cfg.MaxHeight)
	}
	if cfg.Output != os.Stderr {
		t.Error("poster output should be stderr so it stays with the movie card")
	}
}

func TestPosterProtocolPrefersNativeGraphicsTerminal(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("WT_SESSION", "session-id")
	t.Setenv("WEZTERM_EXECUTABLE", "/usr/bin/wezterm")

	if got := posterProtocol(); got != goimg.ProtocolAuto {
		t.Errorf("protocol = %q, want auto", got)
	}
	cfg := posterConfig()
	if cfg.MaxWidth != 0 || cfg.MaxHeight != 0 {
		t.Errorf("native protocol bounds should stay unset, got %dx%d", cfg.MaxWidth, cfg.MaxHeight)
	}
}

func TestPosterProtocolExplicitOverrideWins(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("WT_SESSION", "session-id")
	t.Setenv("GOIMG_PROTOCOL", "SIXEL")

	if got := posterProtocol(); got != goimg.ProtocolSixel {
		t.Errorf("protocol = %q, want sixel", got)
	}
	if cfg := posterConfig(); cfg.MaxWidth != 0 || cfg.MaxHeight != 0 {
		t.Errorf("sixel bounds should stay unset, got %dx%d", cfg.MaxWidth, cfg.MaxHeight)
	}
}

func TestIsSyncError(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"nil", nil, false},
		{"sync path error", &os.PathError{Op: "sync", Path: "/dev/stderr", Err: errors.New("The handle is invalid.")}, true},
		{"wrapped sync error", fmt.Errorf("render: %w", &os.PathError{Op: "sync", Path: "/dev/stderr", Err: errors.New("invalid handle")}), true},
		{"write path error", &os.PathError{Op: "write", Path: "/dev/stderr", Err: errors.New("broken pipe")}, false},
		{"download error", errors.New("download poster: 404"), false},
	}
	for _, tc := range cases {
		if got := isSyncError(tc.err); got != tc.want {
			t.Errorf("%s: isSyncError() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPosterProtocolOutsideWindowsTerminalUsesAuto(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("TERM", "xterm-256color")

	if got := posterProtocol(); got != goimg.ProtocolAuto {
		t.Errorf("protocol = %q, want auto", got)
	}
}

func TestResolvePosterMode(t *testing.T) {
	cases := []struct {
		name         string
		flagMode     string
		envMode      string
		goimgProto   string
		isTTY        bool
		wantMode     posterMode
		wantProtocol goimg.Protocol
		wantRender   bool
		wantWarn     bool
		wantSkipNote bool
	}{
		{
			name:         "default auto on tty renders",
			isTTY:        true,
			wantMode:     posterModeAuto,
			wantProtocol: goimg.ProtocolAuto,
			wantRender:   true,
		},
		{
			name:         "default auto off tty skips with note",
			isTTY:        false,
			wantMode:     posterModeAuto,
			wantRender:   false,
			wantSkipNote: true,
		},
		{
			name:         "none skips on tty without note",
			flagMode:     "none",
			isTTY:        true,
			wantMode:     posterModeNone,
			wantRender:   false,
			wantSkipNote: false,
		},
		{
			name:       "none skips off tty without note",
			flagMode:   " NONE ",
			isTTY:      false,
			wantMode:   posterModeNone,
			wantRender: false,
		},
		{
			name:         "flag overrides KAMUI_POSTER_MODE and GOIMG_PROTOCOL",
			flagMode:     "kitty",
			envMode:      "sixel",
			goimgProto:   "blocks",
			isTTY:        false,
			wantMode:     posterModeKitty,
			wantProtocol: goimg.ProtocolKitty,
			wantRender:   true,
		},
		{
			name:         "KAMUI_POSTER_MODE overrides GOIMG_PROTOCOL",
			envMode:      "sixel",
			goimgProto:   "kitty",
			isTTY:        true,
			wantMode:     posterModeSixel,
			wantProtocol: goimg.ProtocolSixel,
			wantRender:   true,
		},
		{
			name:         "GOIMG_PROTOCOL used when flag and env unset",
			goimgProto:   "kitty",
			isTTY:        false,
			wantMode:     posterModeKitty,
			wantProtocol: goimg.ProtocolKitty,
			wantRender:   true,
		},
		{
			name:         "blocks alias matches halfblock",
			flagMode:     "blocks",
			isTTY:        false,
			wantMode:     posterModeBlocks,
			wantProtocol: goimg.ProtocolHalfblock,
			wantRender:   true,
		},
		{
			name:         "halfblock alias matches blocks",
			flagMode:     "HalfBlock",
			isTTY:        false,
			wantMode:     posterModeBlocks,
			wantProtocol: goimg.ProtocolHalfblock,
			wantRender:   true,
		},
		{
			name:         "iterm alias matches iterm2",
			flagMode:     "iterm",
			isTTY:        false,
			wantMode:     posterModeITerm,
			wantProtocol: goimg.ProtocolITerm2,
			wantRender:   true,
		},
		{
			name:         "iterm2 alias matches iterm",
			flagMode:     "ITERM2",
			isTTY:        false,
			wantMode:     posterModeITerm,
			wantProtocol: goimg.ProtocolITerm2,
			wantRender:   true,
		},
		{
			name:         "explicit auto overrides GOIMG_PROTOCOL",
			flagMode:     "auto",
			goimgProto:   "kitty",
			isTTY:        true,
			wantMode:     posterModeAuto,
			wantProtocol: goimg.ProtocolAuto,
			wantRender:   true,
		},
		{
			name:         "unknown mode warns and falls back to auto on tty",
			flagMode:     "ascii-magic",
			isTTY:        true,
			wantMode:     posterModeAuto,
			wantProtocol: goimg.ProtocolAuto,
			wantRender:   true,
			wantWarn:     true,
		},
		{
			name:         "unknown mode warns and skips when not tty",
			envMode:      "bogus",
			isTTY:        false,
			wantMode:     posterModeAuto,
			wantRender:   false,
			wantWarn:     true,
			wantSkipNote: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolvePosterMode(tc.flagMode, tc.envMode, tc.goimgProto, tc.isTTY)
			if got.Mode != tc.wantMode {
				t.Errorf("Mode = %q, want %q", got.Mode, tc.wantMode)
			}
			if got.Protocol != tc.wantProtocol {
				t.Errorf("Protocol = %q, want %q", got.Protocol, tc.wantProtocol)
			}
			if got.Render != tc.wantRender {
				t.Errorf("Render = %v, want %v", got.Render, tc.wantRender)
			}
			if (got.Warning != "") != tc.wantWarn {
				t.Errorf("Warning = %q, wantWarn = %v", got.Warning, tc.wantWarn)
			}
			if (got.SkipNote != "") != tc.wantSkipNote {
				t.Errorf("SkipNote = %q, wantSkipNote = %v", got.SkipNote, tc.wantSkipNote)
			}
		})
	}
}

func TestPosterAutoOverrideIgnoresGoimgEnv(t *testing.T) {
	clearTerminalEnv(t)
	t.Setenv("GOIMG_PROTOCOL", "kitty")
	t.Setenv("TERM", "xterm-256color")
	posterModeFlag = "auto"

	envGoimg := os.Getenv("GOIMG_PROTOCOL")
	decision := resolvePosterMode(posterModeFlag, os.Getenv("KAMUI_POSTER_MODE"), envGoimg, true)
	if got := posterConfigFor(decision, envGoimg).Protocol; got != goimg.ProtocolHalfblock {
		t.Errorf("movie card protocol = %q, want halfblock when --poster-mode auto overrides GOIMG_PROTOCOL", got)
	}
	if got := posterProtocol(); got != goimg.ProtocolKitty {
		t.Errorf("posterProtocol() = %q, want kitty so shared callers stay unaffected", got)
	}
}

func TestPrintPosterModesAndStreams(t *testing.T) {
	var pngBuf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	img.Set(1, 0, color.RGBA{G: 255, A: 255})
	img.Set(0, 1, color.RGBA{B: 255, A: 255})
	img.Set(1, 1, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatal(err)
	}
	pngBytes := pngBuf.Bytes()

	var posterHits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posterHits.Add(1)
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(pngBytes)
	}))
	t.Cleanup(server.Close)

	movie := imdb.Movie{Title: "Dune", Year: 2021, Rating: 8.0, Poster: server.URL + "/poster.png"}

	t.Run("none writes no poster bytes to either stream", func(t *testing.T) {
		clearTerminalEnv(t)
		posterHits.Store(0)
		posterModeFlag = "none"

		stdout, stderr, err := captureOutput(t, func() error {
			printMovieCard(movie)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" {
			t.Errorf("stdout should be empty, got %q", stdout)
		}
		if strings.Contains(stderr, "Poster:") || strings.Contains(stderr, "Poster skipped") || strings.Contains(stderr, "\x1b[") {
			t.Errorf("stderr should not contain poster output or skip note, got %q", stderr)
		}
		if posterHits.Load() != 0 {
			t.Errorf("poster URL should not be fetched, got %d requests", posterHits.Load())
		}
	})

	t.Run("auto on non-tty skips poster and notes once", func(t *testing.T) {
		clearTerminalEnv(t)
		posterHits.Store(0)

		stdout, stderr, err := captureOutput(t, func() error {
			printMovieCard(movie)
			printMovieCard(movie)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" {
			t.Errorf("stdout should be empty, got %q", stdout)
		}
		if strings.Contains(stderr, "Poster:") || strings.Contains(stderr, "\x1b[") {
			t.Errorf("stderr should skip poster bytes when not a TTY, got %q", stderr)
		}
		if got := strings.Count(stderr, "Poster skipped"); got != 1 {
			t.Errorf("expected 1 skip note across repeated cards, got %d in %q", got, stderr)
		}
		if posterHits.Load() != 0 {
			t.Errorf("poster URL should not be fetched, got %d requests", posterHits.Load())
		}
	})

	t.Run("unknown mode warns once and falls back to auto", func(t *testing.T) {
		clearTerminalEnv(t)
		posterHits.Store(0)
		posterModeFlag = "not-a-mode"

		stdout, stderr, err := captureOutput(t, func() error {
			printMovieCard(movie)
			printMovieCard(movie)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" {
			t.Errorf("stdout should be empty, got %q", stdout)
		}
		if got := strings.Count(stderr, `unknown poster mode "not-a-mode"`); got != 1 {
			t.Errorf("expected 1 warning, got %d in %q", got, stderr)
		}
		if got := strings.Count(stderr, "Poster skipped"); got != 1 {
			t.Errorf("expected 1 skip note after fallback to auto, got %d in %q", got, stderr)
		}
		if posterHits.Load() != 0 {
			t.Errorf("poster URL should not be fetched, got %d requests", posterHits.Load())
		}
	})

	t.Run("NO_COLOR disables poster even when forced", func(t *testing.T) {
		clearTerminalEnv(t)
		posterHits.Store(0)
		posterModeFlag = "blocks"
		t.Setenv("NO_COLOR", "1")

		stdout, stderr, err := captureOutput(t, func() error {
			printMovieCard(movie)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" {
			t.Errorf("stdout should be empty, got %q", stdout)
		}
		if strings.Contains(stderr, "Poster:") || strings.Contains(stderr, "\x1b[") {
			t.Errorf("stderr should not contain poster output under NO_COLOR, got %q", stderr)
		}
		if posterHits.Load() != 0 {
			t.Errorf("poster URL should not be fetched, got %d requests", posterHits.Load())
		}
	})

	t.Run("explicit blocks renders to stderr and leaves stdout clean", func(t *testing.T) {
		clearTerminalEnv(t)
		posterHits.Store(0)
		posterModeFlag = "blocks"

		stdout, stderr, err := captureOutput(t, func() error {
			printMovieCard(movie)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if stdout != "" {
			t.Errorf("stdout should have no poster bytes, got %q", stdout)
		}
		if !strings.Contains(stderr, "Poster:") || !strings.Contains(stderr, "\x1b[") || !strings.Contains(stderr, "▀") {
			t.Errorf("stderr should contain rendered half-block poster, got %q", stderr)
		}
		if posterHits.Load() != 1 {
			t.Errorf("expected 1 poster fetch, got %d", posterHits.Load())
		}
	})
}

func TestPosterModeDoesNotAffectMangaOrMusicCoverConfig(t *testing.T) {
	cases := []struct {
		name          string
		env           map[string]string
		flagMode      string
		wantProto     goimg.Protocol
		wantMangaW    int
		wantMangaH    int
		wantCoverMaxW int
		wantCoverMaxH int
	}{
		{
			name: "GOIMG_PROTOCOL halfblock ignores none mode",
			env: map[string]string{
				"GOIMG_PROTOCOL":    "halfblock",
				"KAMUI_POSTER_MODE": "none",
			},
			flagMode:      "none",
			wantProto:     goimg.ProtocolHalfblock,
			wantMangaW:    98,
			wantMangaH:    50,
			wantCoverMaxW: 32,
			wantCoverMaxH: 72,
		},
		{
			name: "GOIMG_PROTOCOL kitty ignores blocks mode",
			env: map[string]string{
				"GOIMG_PROTOCOL":    "kitty",
				"KAMUI_POSTER_MODE": "blocks",
			},
			flagMode:      "blocks",
			wantProto:     goimg.ProtocolKitty,
			wantMangaW:    980,
			wantMangaH:    500,
			wantCoverMaxW: 0,
			wantCoverMaxH: 0,
		},
		{
			name: "WT_SESSION halfblock fallback ignores KAMUI_POSTER_MODE and flag",
			env: map[string]string{
				"WT_SESSION":        "session-id",
				"TERM":              "xterm-256color",
				"KAMUI_POSTER_MODE": "none",
			},
			flagMode:      "kitty",
			wantProto:     goimg.ProtocolHalfblock,
			wantMangaW:    98,
			wantMangaH:    50,
			wantCoverMaxW: 32,
			wantCoverMaxH: 72,
		},
		{
			name: "unforced terminal stays auto despite KAMUI_POSTER_MODE and flag",
			env: map[string]string{
				"TERM":              "xterm-256color",
				"KAMUI_POSTER_MODE": "blocks",
			},
			flagMode:      "none",
			wantProto:     goimg.ProtocolAuto,
			wantMangaW:    980,
			wantMangaH:    500,
			wantCoverMaxW: 0,
			wantCoverMaxH: 0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearTerminalEnv(t)
			for k, v := range tc.env {
				t.Setenv(k, v)
			}
			posterModeFlag = tc.flagMode

			mangaCfg := mangaImageConfig(100, 30, os.Stdout)
			if mangaCfg.Protocol != tc.wantProto || mangaCfg.MaxWidth != tc.wantMangaW || mangaCfg.MaxHeight != tc.wantMangaH || mangaCfg.Output != os.Stdout {
				t.Errorf("mangaImageConfig = %+v, want Protocol=%q %dx%d Output=stdout", mangaCfg, tc.wantProto, tc.wantMangaW, tc.wantMangaH)
			}

			coverCfg := posterConfig()
			if coverCfg.Protocol != tc.wantProto || coverCfg.MaxWidth != tc.wantCoverMaxW || coverCfg.MaxHeight != tc.wantCoverMaxH || coverCfg.Output != os.Stderr {
				t.Errorf("posterConfig (music cover) = %+v, want Protocol=%q %dx%d Output=stderr", coverCfg, tc.wantProto, tc.wantCoverMaxW, tc.wantCoverMaxH)
			}
		})
	}
}
