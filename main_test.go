package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"simple-radio/app/helper"
)

func TestNewServerPlaylist(t *testing.T) {
	for _, tc := range []struct {
		name              string
		playlist          string
		env               map[string]string
		addr              string
		readHeaderTimeout time.Duration
		idleTimeout       time.Duration
	}{
		{
			name:              "defaults",
			playlist:          "app/files/playlist.json",
			addr:              ":8448",
			readHeaderTimeout: 5 * time.Second,
			idleTimeout:       time.Minute,
		},
		{
			name:     "custom environment",
			playlist: "custom/station.json",
			env: map[string]string{
				"RADIO_SOURCE":              " playlist ",
				"RADIO_HOST":                " ::1 ",
				"RADIO_PORT":                " 10000 ",
				"RADIO_PLAYLIST_FILE":       " custom/station.json ",
				"RADIO_READ_HEADER_TIMEOUT": " 250ms ",
				"RADIO_IDLE_TIMEOUT":        " 90s ",
				"RADIO_UPSTREAM_URL":        "ignored in playlist mode",
			},
			addr:              "[::1]:10000",
			readHeaderTimeout: 250 * time.Millisecond,
			idleTimeout:       90 * time.Second,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearRadioEnv(t)
			t.Chdir(t.TempDir())
			writePlaylistFixture(t, tc.playlist)
			for key, value := range tc.env {
				t.Setenv(key, value)
			}

			server, err := newServer(t.Context(), envValue("RADIO_SOURCE", "playlist"))
			if err != nil {
				t.Fatal(err)
			}
			if server.Addr != tc.addr || server.ReadHeaderTimeout != tc.readHeaderTimeout || server.IdleTimeout != tc.idleTimeout {
				t.Fatalf("server address and timeouts = %q, %v, %v, want %q, %v, %v",
					server.Addr, server.ReadHeaderTimeout, server.IdleTimeout, tc.addr, tc.readHeaderTimeout, tc.idleTimeout)
			}
			playing := readStationStatus(t, server.Handler)
			if playing.Mode != "playlist" || playing.Title != "Test Track" || playing.TrackURL != "/api/tracks/1" {
				t.Fatalf("unexpected playlist response: %+v", playing)
			}
		})
	}
}

func TestNewServerUpstream(t *testing.T) {
	clearRadioEnv(t)
	t.Setenv("RADIO_SOURCE", "upstream")
	t.Setenv("RADIO_UPSTREAM_URL", " https://radio.example.test/live.mp3 ")
	t.Setenv("RADIO_PLAYLIST_FILE", filepath.Join(t.TempDir(), "missing.json"))

	// Keep the handler in its initial state so testing mode selection needs no network.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	server, err := newServer(ctx, envValue("RADIO_SOURCE", "playlist"))
	if err != nil {
		t.Fatal(err)
	}
	playing := readStationStatus(t, server.Handler)
	if playing.Mode != "live" || playing.Status != "connecting" || playing.TrackURL != "" {
		t.Fatalf("unexpected upstream response: %+v", playing)
	}

	recorder := httptest.NewRecorder()
	server.Handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/tracks/1", nil))
	if recorder.Code != http.StatusNotFound {
		t.Fatalf("upstream track endpoint status = %d, want 404", recorder.Code)
	}
}

func TestNewServerLoadsUpstreamFromEnvFile(t *testing.T) {
	clearRadioEnv(t)
	for _, key := range []string{"RADIO_SOURCE", "RADIO_PORT", "RADIO_UPSTREAM_URL"} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("RADIO_HOST", "127.0.0.1")
	t.Chdir(t.TempDir())
	config := "\ufeff# Test upstream\r\n\r\n" +
		"RADIO_HOST=0.0.0.0\r\nRADIO_PORT=8448\r\nRADIO_PORT=9448\r\n" +
		"RADIO_SOURCE = 'upstream'\r\nRADIO_UPSTREAM_URL=\"http://127.0.0.1:18888/live?token=a=b\"\r\n"
	if err := os.WriteFile(envFilePath, []byte(config), 0600); err != nil {
		t.Fatal(err)
	}
	if err := helper.LoadEnvFile(envFilePath); err != nil {
		t.Fatal(err)
	}
	if url := os.Getenv("RADIO_UPSTREAM_URL"); url != "http://127.0.0.1:18888/live?token=a=b" {
		t.Fatalf("unexpected upstream URL %q", url)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	server, err := newServer(ctx, envValue("RADIO_SOURCE", "playlist"))
	if err != nil {
		t.Fatal(err)
	}
	if server.Addr != "127.0.0.1:9448" {
		t.Fatalf("server address = %q, want 127.0.0.1:9448", server.Addr)
	}
	if status := readStationStatus(t, server.Handler); status.Mode != "live" {
		t.Fatalf("mode = %q, want live", status.Mode)
	}
}

func TestNewServerRejectsInvalidEnvironment(t *testing.T) {
	for _, tc := range []struct {
		name  string
		mode  string
		key   string
		value string
		want  string
	}{
		{"non-numeric port", "playlist", "RADIO_PORT", "abc", "RADIO_PORT"},
		{"zero port", "playlist", "RADIO_PORT", "0", "RADIO_PORT"},
		{"port above maximum", "playlist", "RADIO_PORT", "65536", "RADIO_PORT"},
		{"invalid header timeout", "playlist", "RADIO_READ_HEADER_TIMEOUT", "soon", "RADIO_READ_HEADER_TIMEOUT"},
		{"negative idle timeout", "playlist", "RADIO_IDLE_TIMEOUT", "-1s", "RADIO_IDLE_TIMEOUT"},
		{"zero idle timeout", "playlist", "RADIO_IDLE_TIMEOUT", "0s", "RADIO_IDLE_TIMEOUT"},
		{"unsupported mode", "archive", "", "", "RADIO_SOURCE"},
		{"missing upstream URL", "upstream", "RADIO_UPSTREAM_URL", "", "RADIO_UPSTREAM_URL"},
		{"invalid upstream URL", "upstream", "RADIO_UPSTREAM_URL", "ftp://radio.example.test/live.mp3", "RADIO_UPSTREAM_URL"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clearRadioEnv(t)
			t.Setenv("RADIO_SOURCE", tc.mode)
			if tc.key != "" {
				t.Setenv(tc.key, tc.value)
			}

			server, err := newServer(t.Context(), envValue("RADIO_SOURCE", "playlist"))
			if server != nil || err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("server=%v error=%v, want an error mentioning %q", server, err, tc.want)
			}
		})
	}
}

func TestNewServerReportsPlaylistErrors(t *testing.T) {
	clearRadioEnv(t)
	path := filepath.Join(t.TempDir(), "station.json")
	t.Setenv("RADIO_PLAYLIST_FILE", path)

	t.Run("missing manifest", func(t *testing.T) {
		server, err := newServer(t.Context(), "playlist")
		if server != nil || err == nil || !strings.Contains(err.Error(), "read playlist") {
			t.Fatalf("server=%v error=%v, want a playlist read error", server, err)
		}
	})

	t.Run("missing audio file", func(t *testing.T) {
		if err := os.WriteFile(path, []byte(`[{"title":"Missing","filePath":"missing.mp3"}]`), 0600); err != nil {
			t.Fatal(err)
		}
		server, err := newServer(t.Context(), "playlist")
		if server != nil || err == nil || !strings.Contains(err.Error(), "missing.mp3") {
			t.Fatalf("server=%v error=%v, want an error identifying the missing MP3", server, err)
		}
	})
}

func clearRadioEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"RADIO_SOURCE", "RADIO_HOST", "RADIO_PORT", "RADIO_READ_HEADER_TIMEOUT",
		"RADIO_IDLE_TIMEOUT", "RADIO_PLAYLIST_FILE", "RADIO_UPSTREAM_URL",
	} {
		t.Setenv(key, "")
	}
}

func writePlaylistFixture(t *testing.T, manifest string) {
	t.Helper()
	dir := filepath.Dir(manifest)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	frame := make([]byte, 384)
	copy(frame, []byte{0xff, 0xfb, 0x94, 0})
	if err := os.WriteFile(filepath.Join(dir, "track.mp3"), frame, 0600); err != nil {
		t.Fatal(err)
	}
	data := []byte(`[{"title":"Test Track","filePath":"track.mp3"}]`)
	if err := os.WriteFile(manifest, data, 0600); err != nil {
		t.Fatal(err)
	}
}

type stationStatus struct {
	Mode     string `json:"mode"`
	Status   string `json:"status"`
	Title    string `json:"title"`
	TrackURL string `json:"trackUrl"`
}

func readStationStatus(t *testing.T, handler http.Handler) stationStatus {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/now-playing", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("now-playing status = %d, want 200", recorder.Code)
	}
	var playing stationStatus
	if err := json.Unmarshal(recorder.Body.Bytes(), &playing); err != nil {
		t.Fatal(err)
	}
	return playing
}
