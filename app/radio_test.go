package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestNewRadioLoadsPlaylist(t *testing.T) {
	dir := t.TempDir()
	sources := []AudioSource{
		{Title: "First", FilePath: filepath.Join(dir, "first.mp3")},
		{Title: "Second", FilePath: filepath.Join(dir, "second.mp3")},
	}
	if err := os.WriteFile(sources[0].FilePath, testFrame128, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sources[1].FilePath, bytes.Repeat(testFrame192, 2), 0600); err != nil {
		t.Fatal(err)
	}

	radio, err := NewRadio(sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(radio.tracks) != 2 || radio.tracks[0].AudioSource != sources[0] || radio.tracks[1].AudioSource != sources[1] {
		t.Fatal("loaded tracks do not match playlist order")
	}
	if radio.duration != 72*time.Millisecond || radio.started.IsZero() {
		t.Fatalf("unexpected playlist schedule: duration=%v, started=%v", radio.duration, radio.started)
	}
}

func TestNewRadioRejectsInvalidPlaylist(t *testing.T) {
	if radio, err := NewRadio(nil); err == nil || radio != nil {
		t.Fatalf("empty playlist: radio=%v err=%v", radio, err)
	}
	sources := []AudioSource{{FilePath: filepath.Join(t.TempDir(), "missing.mp3")}}
	if radio, err := NewRadio(sources); !errors.Is(err, os.ErrNotExist) || radio != nil {
		t.Fatalf("playlist with missing file: radio=%v err=%v", radio, err)
	}
}

func TestPlaybackAndStreamUseTheSameSchedule(t *testing.T) {
	start := time.Now()
	radio := &Radio{
		tracks: []track{
			{duration: 250 * time.Millisecond, chunks: []audioChunk{{at: 0}, {at: 120 * time.Millisecond}}},
			{duration: 200 * time.Millisecond, chunks: []audioChunk{{at: 0}, {at: 120 * time.Millisecond}}},
		},
		duration: 450 * time.Millisecond,
		started:  start,
	}

	for _, tc := range []struct {
		elapsed   time.Duration
		track     int
		startedAt time.Duration
		chunk     int
	}{
		{0, 0, 0, 0},
		{120 * time.Millisecond, 0, 0, 1},
		{250 * time.Millisecond, 1, 250 * time.Millisecond, 0},
		{410 * time.Millisecond, 1, 250 * time.Millisecond, 1},
		{450 * time.Millisecond, 0, 450 * time.Millisecond, 0},
	} {
		t.Run(tc.elapsed.String(), func(t *testing.T) {
			now := start.Add(tc.elapsed)
			expectedStart := start.Add(tc.startedAt)
			current := radio.playbackAt(now)
			cursor := radio.cursorAt(now)
			if current.trackIndex != tc.track || !current.startedAt.Equal(expectedStart) {
				t.Fatalf("got track %d beginning at %v, want track %d at %v", current.trackIndex, current.startedAt.Sub(start), tc.track, tc.startedAt)
			}
			if cursor.playback != current || cursor.chunkIndex != tc.chunk {
				t.Fatalf("unexpected stream cursor: %+v", cursor)
			}
		})
	}

	cursor := radio.cursorAt(start.Add(410 * time.Millisecond))
	cursor.advance(radio)
	_, sendAt := cursor.chunk(radio)
	if cursor.trackIndex != 0 || cursor.chunkIndex != 0 || !sendAt.Equal(start.Add(450*time.Millisecond)) {
		t.Fatalf("unexpected cursor after playlist rollover: %+v", cursor)
	}
}
