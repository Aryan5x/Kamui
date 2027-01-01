package cmd

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/cozykun/goimg"
	"github.com/sakshamcozykun/kamui/internal/imdb"
	"golang.org/x/term"
)

type posterMode string

const (
	posterModeAuto   posterMode = "auto"
	posterModeBlocks posterMode = "blocks"
	posterModeSixel  posterMode = "sixel"
	posterModeKitty  posterMode = "kitty"
	posterModeITerm  posterMode = "iterm"
	posterModeNone   posterMode = "none"
)

type posterDecision struct {
	Mode     posterMode
	Protocol goimg.Protocol
	Render   bool
	Warning  string
	SkipNote string
}

var (
	posterSkipNoted   bool
	posterLastWarning string
)

func resetPosterNotices() {
	posterSkipNoted = false
	posterLastWarning = ""
}

func warnPosterOnce(msg string) {
	if msg == "" || posterLastWarning == msg {
		return
	}
	posterLastWarning = msg
	fmt.Fprintln(os.Stderr, msg)
}

func skipPosterOnce(note string) {
	if note == "" || posterSkipNoted {
		return
	}
	posterSkipNoted = true
	fmt.Fprintln(os.Stderr, note)
}

func printMovieCard(movie imdb.Movie) {
	fmt.Fprintf(os.Stderr, "\n%s (%d)\n", movie.Title, movie.Year)
	if movie.Rating > 0 {
		fmt.Fprintf(os.Stderr, "IMDb rating: %.1f/10\n", movie.Rating)
	} else {
		fmt.Fprintln(os.Stderr, "IMDb rating: unavailable")
	}
	if movie.Runtime != "" {
		fmt.Fprintf(os.Stderr, "Runtime: %s\n", movie.Runtime)
	}
	if movie.Genre != "" {
		fmt.Fprintf(os.Stderr, "Genre: %s\n", movie.Genre)
	}
	if movie.Plot != "" {
		fmt.Fprintf(os.Stderr, "Plot: %s\n", movie.Plot)
	}
	if movie.Poster == "" {
		return
	}
	if err := printPoster(movie.Poster); err != nil {
		fmt.Fprintf(os.Stderr, "Could not render poster: %v\n", err)
	}
}

// printPoster renders a poster image using goimg, which supports sixel,
// kitty, iTerm2 and a portable half-block renderer. The image goes to stderr
// so it stays with the movie card and out of piped search results.
func printPoster(posterURL string) error {
	envGoimg := os.Getenv("GOIMG_PROTOCOL")
	decision := resolvePosterMode(
		posterModeFlag,
		os.Getenv("KAMUI_POSTER_MODE"),
		envGoimg,
		term.IsTerminal(int(os.Stderr.Fd())),
	)
	if decision.Warning != "" {
		warnPosterOnce(decision.Warning)
	}
	if os.Getenv("NO_COLOR") != "" {
		return nil
	}
	if !decision.Render {
		skipPosterOnce(decision.SkipNote)
		return nil
	}
	fmt.Fprintln(os.Stderr, "Poster:")
	player := goimg.New(posterConfigFor(decision, envGoimg))
	err := player.ViewImage(posterURL)
	if isSyncError(err) {
		// The poster bytes were already written; flushing a terminal buffer is
		// best-effort and can fail on Windows handles.
		return nil
	}
	return err
}

// isSyncError reports whether err is only a failed os.File.Sync after output
// was written. Some terminals reject FlushFileBuffers on Windows shells.
func isSyncError(err error) bool {
	var pathErr *os.PathError
	return errors.As(err, &pathErr) && pathErr.Op == "sync"
}

func parsePosterMode(raw string) (posterMode, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "auto":
		return posterModeAuto, true
	case "blocks", "halfblock":
		return posterModeBlocks, true
	case "sixel":
		return posterModeSixel, true
	case "kitty":
		return posterModeKitty, true
	case "iterm", "iterm2":
		return posterModeITerm, true
	case "none":
		return posterModeNone, true
	default:
		return posterModeAuto, false
	}
}

// resolvePosterMode resolves the poster rendering mode using precedence
// flag > KAMUI_POSTER_MODE > GOIMG_PROTOCOL > auto, without reading env or
// touching a terminal. Invalid inputs warn and fall back to auto.
func resolvePosterMode(flagMode, envMode, goimgProtocol string, isTTY bool) posterDecision {
	raw := ""
	for _, candidate := range []string{flagMode, envMode, goimgProtocol} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			raw = trimmed
			break
		}
	}

	mode := posterModeAuto
	var warning string
	if raw != "" {
		parsed, ok := parsePosterMode(raw)
		if !ok {
			warning = fmt.Sprintf("kamui: unknown poster mode %q, falling back to auto", raw)
		}
		mode = parsed
	}

	switch mode {
	case posterModeNone:
		return posterDecision{Mode: posterModeNone, Warning: warning}
	case posterModeBlocks:
		return posterDecision{Mode: posterModeBlocks, Protocol: goimg.ProtocolHalfblock, Render: true, Warning: warning}
	case posterModeSixel:
		return posterDecision{Mode: posterModeSixel, Protocol: goimg.ProtocolSixel, Render: true, Warning: warning}
	case posterModeKitty:
		return posterDecision{Mode: posterModeKitty, Protocol: goimg.ProtocolKitty, Render: true, Warning: warning}
	case posterModeITerm:
		return posterDecision{Mode: posterModeITerm, Protocol: goimg.ProtocolITerm2, Render: true, Warning: warning}
	default:
		if !isTTY {
			return posterDecision{
				Mode:     posterModeAuto,
				Warning:  warning,
				SkipNote: "Poster skipped (stderr is not a terminal; use --poster-mode to force).",
			}
		}
		return posterDecision{
			Mode:     posterModeAuto,
			Protocol: goimg.ProtocolAuto,
			Render:   true,
			Warning:  warning,
		}
	}
}

func posterConfigFor(decision posterDecision, envGoimg string) goimg.Config {
	return posterConfigForProtocol(resolveAutoProtocol(decision.Protocol, envGoimg))
}

func posterConfigForProtocol(proto goimg.Protocol) goimg.Config {
	cfg := goimg.Config{
		Output:   os.Stderr,
		Protocol: proto,
	}
	if cfg.Protocol == goimg.ProtocolHalfblock {
		// For half-block output the bounds are in character cells/pixels.
		// Keep the poster compact instead of filling the whole terminal.
		cfg.MaxWidth, cfg.MaxHeight = 32, 72
	}
	return cfg
}

func resolveAutoProtocol(proto goimg.Protocol, envGoimg string) goimg.Protocol {
	if proto != goimg.ProtocolAuto {
		return proto
	}
	detected, hasHint := detectedGraphicsProtocol()
	if os.Getenv("WT_SESSION") != "" && !hasHint {
		return goimg.ProtocolHalfblock
	}
	// If GOIMG_PROTOCOL is set in the environment, goimg's own auto-detector
	// would re-read it. Resolve the terminal protocol here so an explicit
	// --poster-mode auto or KAMUI_POSTER_MODE=auto still wins.
	if strings.TrimSpace(envGoimg) != "" {
		return detected
	}
	return goimg.ProtocolAuto
}

// posterConfig returns the shared goimg configuration for non-movie callers
// (such as music cover art), preserving GOIMG_PROTOCOL and WT_SESSION behavior.
func posterConfig() goimg.Config {
	return posterConfigForProtocol(posterProtocol())
}

// posterProtocol resolves the terminal graphics protocol for non-movie callers
// (such as manga --terminal and music cover art), ignoring movie-card poster
// mode overrides (--poster-mode and KAMUI_POSTER_MODE).
//
// goimg treats WT_SESSION as a sixel hint, but Windows Terminal does not draw
// sixel by default, which leaves raw escape sequences on screen. Use the
// portable half-block renderer in that case unless the environment clearly
// belongs to a terminal with its own graphics protocol. GOIMG_PROTOCOL
// (sixel, kitty, iterm2, halfblock) always wins when set.
func posterProtocol() goimg.Protocol {
	if forced := goimg.Protocol(strings.ToLower(strings.TrimSpace(os.Getenv("GOIMG_PROTOCOL")))); forced != "" {
		switch forced {
		case goimg.ProtocolSixel, goimg.ProtocolKitty, goimg.ProtocolITerm2, goimg.ProtocolHalfblock:
			return forced
		}
	}
	if _, hasHint := detectedGraphicsProtocol(); os.Getenv("WT_SESSION") != "" && !hasHint {
		return goimg.ProtocolHalfblock
	}
	return goimg.ProtocolAuto
}

// detectedGraphicsProtocol checks terminal hints for native graphics support.
//
// goimg treats WT_SESSION as a sixel hint, but Windows Terminal does not draw
// sixel by default, which leaves raw escape sequences on screen.
func detectedGraphicsProtocol() (goimg.Protocol, bool) {
	termName := strings.ToLower(os.Getenv("TERM"))
	program := os.Getenv("TERM_PROGRAM")
	switch {
	case os.Getenv("KITTY_WINDOW_ID") != "" || strings.Contains(termName, "kitty") ||
		program == "ghostty" || os.Getenv("GHOSTTY_RESOURCES_DIR") != "":
		return goimg.ProtocolKitty, true
	case program == "iTerm.app" || os.Getenv("LC_TERMINAL") == "iTerm2" ||
		os.Getenv("WEZTERM_EXECUTABLE") != "" || program == "WezTerm":
		return goimg.ProtocolITerm2, true
	case strings.Contains(termName, "mlterm") || strings.Contains(termName, "foot") || strings.Contains(termName, "contour"):
		return goimg.ProtocolSixel, true
	default:
		return goimg.ProtocolHalfblock, false
	}
}
