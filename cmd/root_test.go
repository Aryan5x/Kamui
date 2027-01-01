package cmd

import (
	"bytes"
	"strings"
	"testing"
)

func TestExecuteRouting(t *testing.T) {
	var output bytes.Buffer
	rootCmd.SetOut(&output)
	original := runTitle
	oldRefresh := playRefresh
	oldPosterMode := posterModeFlag
	t.Cleanup(func() {
		rootCmd.SetOut(nil)
		rootCmd.SetArgs(nil)
		runTitle = original
		playRefresh = oldRefresh
		posterModeFlag = oldPosterMode
		resetPosterNotices()
	})

	for _, tt := range []struct {
		name           string
		args           []string
		wantOutput     string
		wantTitle      string
		wantRefresh    bool
		wantPosterMode string
	}{
		{"welcome", nil, "Run 'kamui help' for all flags and examples.", "", false, ""},
		{"help", []string{"help"}, rootCmd.Long, "", false, ""},
		{"play help", []string{"help", "play"}, playCmd.Long, "", false, ""},
		{"long flag", []string{"--help"}, rootCmd.Long, "", false, ""},
		{"short flag", []string{"-h"}, rootCmd.Long, "", false, ""},
		{"title", []string{"example", "title"}, "", "example title", false, ""},
		{"refresh title", []string{"--refresh", "example", "title"}, "", "example title", true, ""},
		{"poster mode space", []string{"--poster-mode", "none", "example", "title"}, "", "example title", false, "none"},
		{"poster mode equals", []string{"--poster-mode=kitty", "example", "title"}, "", "example title", false, "kitty"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output.Reset()
			playRefresh = false
			posterModeFlag = ""
			var title string
			runTitle = func(query string) error {
				title = query
				return nil
			}
			if err := execute(tt.args); err != nil {
				t.Fatal(err)
			}
			if title != tt.wantTitle {
				t.Errorf("searched for %q, want %q", title, tt.wantTitle)
			}
			if playRefresh != tt.wantRefresh {
				t.Errorf("playRefresh = %v, want %v", playRefresh, tt.wantRefresh)
			}
			if posterModeFlag != tt.wantPosterMode {
				t.Errorf("posterModeFlag = %q, want %q", posterModeFlag, tt.wantPosterMode)
			}
			got := output.String()
			if tt.wantTitle != "" && got != "" {
				t.Errorf("unexpected output for title: %q", got)
			} else if !strings.Contains(got, tt.wantOutput) {
				t.Errorf("missing %q in %q", tt.wantOutput, got)
			}
		})
	}
}
