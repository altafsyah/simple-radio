package app

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var (
	testFrame128 = append([]byte{0xff, 0xfb, 0x94, 0}, make([]byte, 380)...)
	testFrame192 = append([]byte{0xff, 0xfb, 0xb4, 0}, make([]byte, 572)...)
)

func TestMP3Frame(t *testing.T) {
	for _, tc := range []struct {
		name     string
		header   []byte
		size     int
		duration time.Duration
	}{
		{"MPEG-1", testFrame128[:4], 384, 24 * time.Millisecond},
		{"MPEG-1 with padding", []byte{0xff, 0xfb, 0x96, 0}, 385, 24 * time.Millisecond},
		{"MPEG-2", []byte{0xff, 0xf3, 0x84, 0}, 192, 24 * time.Millisecond},
		{"MPEG-2.5", []byte{0xff, 0xe3, 0x84, 0}, 384, 48 * time.Millisecond},
		{"short header", []byte{0xff, 0xfb, 0x94}, 0, 0},
		{"invalid sync bits", []byte{0xff, 0x1b, 0x94, 0}, 0, 0},
		{"different layer", []byte{0xff, 0xfd, 0x94, 0}, 0, 0},
		{"reserved version", []byte{0xff, 0xeb, 0x94, 0}, 0, 0},
		{"reserved sample rate", []byte{0xff, 0xfb, 0x9c, 0}, 0, 0},
		{"unsupported free bitrate", []byte{0xff, 0xfb, 0x04, 0}, 0, 0},
		{"invalid bitrate", []byte{0xff, 0xfb, 0xf4, 0}, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size, duration := mp3Frame(tc.header)
			if size != tc.size || duration != tc.duration {
				t.Fatalf("frame = (%d bytes, %v), want (%d bytes, %v)", size, duration, tc.size, tc.duration)
			}
		})
	}
}

func TestIndexMP3GroupsWholeFrames(t *testing.T) {
	firstChunk := append(bytes.Repeat(testFrame128, 4), testFrame192...)
	id3v2 := []byte{'I', 'D', '3', 4, 0, 0x10, 0, 0, 0, 2}
	id3v2 = append(id3v2, 0, 0) // Tag padding
	id3v2 = append(id3v2, '3', 'D', 'I', 4, 0, 0x10, 0, 0, 0, 2)
	id3v1 := append([]byte("TAG"), make([]byte, 125)...)
	file := bytes.Join([][]byte{id3v2, firstChunk, testFrame128, id3v1}, nil)

	chunks, duration, err := indexMP3(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || duration != 144*time.Millisecond {
		t.Fatalf("got %d chunks and %v, want 2 chunks and 144ms", len(chunks), duration)
	}
	if chunks[0].at != 0 || chunks[1].at != 120*time.Millisecond {
		t.Fatalf("unexpected chunk offsets: %v and %v", chunks[0].at, chunks[1].at)
	}
	if !bytes.Equal(chunks[0].data, firstChunk) || !bytes.Equal(chunks[1].data, testFrame128) {
		t.Fatal("chunk boundaries or audio bytes changed")
	}
}

func TestIndexMP3RejectsInvalidFiles(t *testing.T) {
	for _, tc := range []struct {
		name string
		data []byte
		want string
	}{
		{"empty file", nil, "no MP3 audio frames"},
		{"truncated tag", []byte("ID3"), "invalid ID3v2 header"},
		{"invalid tag size", []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0x80}, "invalid ID3v2 header"},
		{"tag without audio", []byte{'I', 'D', '3', 4, 0, 0, 0, 0, 0, 0}, "no MP3 audio frames"},
		{"invalid frame", []byte("not MP3"), "invalid or truncated MP3 frame"},
		{"truncated frame", testFrame128[:len(testFrame128)-1], "invalid or truncated MP3 frame"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			chunks, duration, err := indexMP3(tc.data)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("indexMP3 error = %v, want %q", err, tc.want)
			}
			if len(chunks) != 0 || duration != 0 {
				t.Fatalf("invalid file returned %d chunks and duration %v", len(chunks), duration)
			}
		})
	}
}

func TestLoadTrack(t *testing.T) {
	source := AudioSource{Title: "Track", Artist: "Artist", Album: "Album", FilePath: filepath.Join(t.TempDir(), "track.mp3")}
	data := bytes.Repeat(testFrame128, 6)
	if err := os.WriteFile(source.FilePath, data, 0600); err != nil {
		t.Fatal(err)
	}

	track, err := loadTrack(source)
	if err != nil {
		t.Fatal(err)
	}
	if track.AudioSource != source || !bytes.Equal(track.data, data) || track.duration != 144*time.Millisecond || len(track.chunks) != 2 {
		t.Fatalf("loaded unexpected track: source=%+v, bytes=%d, duration=%v, chunks=%d",
			track.AudioSource, len(track.data), track.duration, len(track.chunks))
	}
}

func TestLoadTrackReportsFileErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "track.mp3")
	source := AudioSource{FilePath: path}
	if _, err := loadTrack(source); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("missing file error = %v, want os.ErrNotExist", err)
	}
	if err := os.WriteFile(path, []byte("invalid MP3"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadTrack(source); err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "invalid or truncated MP3 frame") {
		t.Fatalf("invalid file error does not identify the path and problem: %v", err)
	}
}
