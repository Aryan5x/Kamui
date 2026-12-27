package cmd

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSubtitleFlagsRegistered(t *testing.T) {
	if playCmd.Flags().Lookup("subtitle") == nil {
		t.Error("play command has no --subtitle flag")
	}
	if streamCmd.Flags().Lookup("subtitle") == nil {
		t.Error("stream command has no --subtitle flag")
	}
	var libraryPlayFound bool
	for _, c := range libraryCmd.Commands() {
		if strings.HasPrefix(c.Use, "play") {
			libraryPlayFound = true
			if c.Flags().Lookup("subtitle") == nil {
				t.Error("library play command has no --subtitle flag")
			}
		}
	}
	if !libraryPlayFound {
		t.Error("library play command not found")
	}
}

func TestPlayQueryRejectsMissingSubtitle(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.srt")
	err := playQuery("Dune", missing)
	if err == nil || !strings.Contains(err.Error(), "subtitle file") {
		t.Fatalf("playQuery with missing subtitle error = %v", err)
	}
}
