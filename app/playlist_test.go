package app

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadPlaylistResolvesAudioPaths(t *testing.T) {
	dir := t.TempDir()
	manifest := filepath.Join(dir, "playlist.json")
	data := []byte(`[
		{"title": "First", "artist": "Artist", "album": "Album", "filePath": "audio/first.mp3"},
		{"title": "Second", "filePath": "audio/second.mp3"}
	]`)
	if err := os.WriteFile(manifest, data, 0600); err != nil {
		t.Fatal(err)
	}

	sources, err := LoadPlaylist(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if len(sources) != 2 {
		t.Fatalf("got %d sources, want 2", len(sources))
	}
	first := AudioSource{
		Title:    "First",
		Artist:   "Artist",
		Album:    "Album",
		FilePath: filepath.Join(dir, "audio", "first.mp3"),
	}
	if sources[0] != first || sources[1].FilePath != filepath.Join(dir, "audio", "second.mp3") {
		t.Fatalf("unexpected sources: %+v", sources)
	}
}

func TestLoadPlaylistRejectsInvalidEntries(t *testing.T) {
	for _, tc := range []struct {
		name string
		data string
	}{
		{"malformed JSON", `[`},
		{"empty playlist", `[]`},
		{"missing path", `[{"title": "First"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			manifest := filepath.Join(t.TempDir(), "playlist.json")
			if err := os.WriteFile(manifest, []byte(tc.data), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadPlaylist(manifest); err == nil {
				t.Fatal("expected invalid playlist to be rejected")
			}
		})
	}
}
