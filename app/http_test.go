package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func playlistHTTPFixture() *Radio {
	first := bytes.Repeat(testFrame128, 5)
	second := bytes.Repeat(testFrame192, 5)
	return &Radio{
		tracks: []track{{
			AudioSource: AudioSource{Title: "Fixture", Artist: "Artist", Album: "Album", FilePath: "fixture.mp3"},
			data:        append(bytes.Clone(first), second...),
			chunks:      []audioChunk{{data: first}, {at: 120 * time.Millisecond, data: second}},
			duration:    240 * time.Millisecond,
		}},
		duration: 240 * time.Millisecond,
		started:  time.Now(),
	}
}

func TestPlaylistNowPlaying(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := playlistHTTPFixture()
		time.Sleep(48 * time.Millisecond)

		recorder := httptest.NewRecorder()
		radio.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/now-playing", nil))
		if recorder.Code != http.StatusOK ||
			recorder.Header().Get("Content-Type") != "application/json" ||
			recorder.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("unexpected now-playing response: status=%d headers=%v", recorder.Code, recorder.Header())
		}

		var body map[string]any
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		wantFields := map[string]any{
			"mode":       "playlist",
			"trackId":    float64(1),
			"trackUrl":   "/api/tracks/1",
			"title":      "Fixture",
			"artist":     "Artist",
			"album":      "Album",
			"startedAt":  radio.started.UTC().Format(time.RFC3339Nano),
			"serverTime": time.Now().UTC().Format(time.RFC3339Nano),
			"durationMs": float64(240),
			"positionMs": float64(48),
		}
		if !maps.Equal(body, wantFields) {
			t.Fatalf("now-playing response = %v, want %v", body, wantFields)
		}
	})
}

func TestPlaylistTrackRequests(t *testing.T) {
	radio := playlistHTTPFixture()
	handler := radio.Handler()
	data := radio.tracks[0].data
	size := len(data)

	for _, tc := range []struct {
		name         string
		method       string
		rangeHeader  string
		status       int
		contentRange string
		body         []byte
	}{
		{name: "full track", method: http.MethodGet, status: http.StatusOK, body: data},
		{name: "head", method: http.MethodHead, status: http.StatusOK},
		{
			name: "byte range", method: http.MethodGet, rangeHeader: "bytes=1-7", status: http.StatusPartialContent,
			contentRange: fmt.Sprintf("bytes 1-7/%d", size), body: data[1:8],
		},
		{
			name: "suffix range", method: http.MethodGet, rangeHeader: "bytes=-7", status: http.StatusPartialContent,
			contentRange: fmt.Sprintf("bytes %d-%d/%d", size-7, size-1, size), body: data[size-7:],
		},
		{
			name: "out of range", method: http.MethodGet, rangeHeader: fmt.Sprintf("bytes=%d-", size),
			status: http.StatusRequestedRangeNotSatisfiable, contentRange: fmt.Sprintf("bytes */%d", size),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/api/tracks/1", nil)
			if tc.rangeHeader != "" {
				req.Header.Set("Range", tc.rangeHeader)
			}
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, req)
			if recorder.Code != tc.status || recorder.Header().Get("Content-Range") != tc.contentRange {
				t.Fatalf("response = status %d, range %q, want %d, %q",
					recorder.Code, recorder.Header().Get("Content-Range"), tc.status, tc.contentRange)
			}
			if tc.status == http.StatusRequestedRangeNotSatisfiable {
				return
			}
			if recorder.Header().Get("Content-Type") != "audio/mpeg" || recorder.Header().Get("Accept-Ranges") != "bytes" {
				t.Fatalf("unexpected track headers: %v", recorder.Header())
			}
			if !bytes.Equal(recorder.Body.Bytes(), tc.body) {
				t.Fatalf("unexpected response body: got %d bytes, want %d", recorder.Body.Len(), len(tc.body))
			}
		})
	}
}

func TestHealthCheck(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler http.Handler
	}{
		{"playlist", playlistHTTPFixture().Handler()},
		{"upstream reconnecting", (&Upstream{status: "reconnecting"}).Handler()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			tc.handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if response.Code != http.StatusOK || response.Body.String() != "ok\n" {
				t.Fatalf("health check returned HTTP %d with body %q", response.Code, response.Body.String())
			}
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Errorf("Cache-Control = %q, want no-store", got)
			}
			if got := response.Header().Get("Content-Type"); got != "text/plain; charset=utf-8" {
				t.Errorf("Content-Type = %q, want text/plain; charset=utf-8", got)
			}
		})
	}
}

func TestPlaylistRoutingAndCORS(t *testing.T) {
	handler := playlistHTTPFixture().Handler()
	for _, tc := range []struct {
		method string
		path   string
		status int
	}{
		{http.MethodHead, "/", http.StatusOK},
		{http.MethodPost, "/", http.StatusMethodNotAllowed},
		{http.MethodPost, "/api/now-playing", http.StatusMethodNotAllowed},
		{http.MethodGet, "/unknown", http.StatusNotFound},
		{http.MethodGet, "/api/tracks/abc", http.StatusNotFound},
		{http.MethodGet, "/api/tracks/0", http.StatusNotFound},
		{http.MethodGet, "/api/tracks/2", http.StatusNotFound},
	} {
		t.Run(tc.method+" "+tc.path, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			handler.ServeHTTP(recorder, httptest.NewRequest(tc.method, tc.path, nil))
			if recorder.Code != tc.status {
				t.Fatalf("status = %d, want %d", recorder.Code, tc.status)
			}
			if recorder.Header().Get("Access-Control-Allow-Origin") != "*" ||
				recorder.Header().Get("Access-Control-Expose-Headers") != "Accept-Ranges, Content-Range" {
				t.Fatalf("unexpected CORS headers: %v", recorder.Header())
			}
			if tc.method == http.MethodHead &&
				(recorder.Body.Len() != 0 || recorder.Header().Get("Content-Type") != "audio/mpeg" ||
					recorder.Header().Get("Cache-Control") != "no-store") {
				t.Fatalf("unexpected stream HEAD response: body length=%d headers=%v", recorder.Body.Len(), recorder.Header())
			}
		})
	}
}

func TestPlaylistStreamFlushesChunksUntilCanceled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		radio := playlistHTTPFixture()
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()

		response := &streamResponseRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
		request := httptest.NewRequestWithContext(ctx, http.MethodGet, "/", nil)
		radio.Handler().ServeHTTP(response, request)

		track := radio.tracks[0]
		if response.Code != http.StatusOK || !bytes.Equal(response.Body.Bytes(), track.data) {
			t.Fatalf("stream response = status %d and %d bytes, want 200 and %d bytes",
				response.Code, response.Body.Len(), len(track.data))
		}
		wantFlushes := []int{len(track.chunks[0].data), len(track.data)}
		if !slices.Equal(response.flushes, wantFlushes) {
			t.Fatalf("bytes written at each flush = %v, want %v", response.flushes, wantFlushes)
		}
		wantDeadlines := []time.Time{radio.started.Add(time.Second), radio.started.Add(1120 * time.Millisecond)}
		if !slices.EqualFunc(response.deadlines, wantDeadlines, time.Time.Equal) {
			t.Fatalf("write deadlines = %v, want %v", response.deadlines, wantDeadlines)
		}
	})
}

type streamResponseRecorder struct {
	*httptest.ResponseRecorder
	cancel    context.CancelFunc
	deadlines []time.Time
	flushes   []int
}

func (r *streamResponseRecorder) SetWriteDeadline(deadline time.Time) error {
	r.deadlines = append(r.deadlines, deadline)
	return nil
}

func (r *streamResponseRecorder) Flush() {
	r.ResponseRecorder.Flush()
	r.flushes = append(r.flushes, r.Body.Len())
	if len(r.flushes) == 2 {
		r.cancel()
	}
}
