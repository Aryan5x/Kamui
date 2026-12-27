package cmd

import "testing"

func TestTrackLabel(t *testing.T) {
	tests := []struct {
		name  string
		track musicTrack
		want  string
	}{
		{"artist and title", musicTrack{Title: "Time", Artist: "Pink Floyd"}, "Pink Floyd - Time"},
		{"title names the artist", musicTrack{Title: "PINK FLOYD - Time (Live)", Artist: "Pink Floyd"}, "PINK FLOYD - Time (Live)"},
		{"uploaded by somebody else", musicTrack{Title: "Pink Floyd - Time", Artist: "Music Archive"}, "Pink Floyd - Time"},
		{"uploader as artist", musicTrack{Title: "Time", Uploader: "Pink Floyd - Topic"}, "Pink Floyd - Time"},
		{"channel as artist", musicTrack{Title: "Time", Channel: "Pink Floyd"}, "Pink Floyd - Time"},
		{"title only", musicTrack{Title: " Time "}, "Time"},
		{"nothing known", musicTrack{ID: "abc"}, "Kamui Radio"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := trackLabel(tc.track); got != tc.want {
				t.Fatalf("trackLabel = %q, want %q", got, tc.want)
			}
		})
	}
}
