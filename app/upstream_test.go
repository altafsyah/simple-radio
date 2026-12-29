package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestUpstreamSharesConnectionAndReconnects(t *testing.T) {
	original := bytes.Repeat(testFrame128, 5)
	reconnected := bytes.Repeat(testFrame192, 5)
	disconnect := make(chan struct{})
	reconnectAudio := make(chan struct{})
	var connections atomic.Int32

	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Header.Get("Icy-MetaData") != "0" {
			t.Error("relay should request audio without interleaved ICY metadata")
		}
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("Icy-Name", "Test Studio")
		if connections.Add(1) == 1 {
			// Simulate joining the original broadcast partway through a frame.
			w.Write(append([]byte{0x41, 0x42, 0x43}, original...))
			http.NewResponseController(w).Flush()
			select {
			case <-disconnect:
			case <-req.Context().Done():
			}
			return
		}

		select {
		case <-reconnectAudio:
		case <-req.Context().Done():
			return
		}
		w.Write(reconnected)
		http.NewResponseController(w).Flush()
		<-req.Context().Done()
	}))
	defer upstream.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	source, err := NewUpstream(ctx, upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	radio := httptest.NewServer(source.Handler())
	defer radio.Close()
	client := radio.Client()
	client.Timeout = 5 * time.Second

	first := waitForLiveStatus(t, client, radio.URL, "on_air")
	if first.StationName != "Test Studio" || first.StartedAt == nil {
		t.Fatalf("unexpected on-air metadata: %+v", first)
	}

	listen := func(expected []byte) io.ReadCloser {
		t.Helper()
		res, err := client.Get(radio.URL + "/")
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != http.StatusOK || res.Header.Get("Content-Type") != "audio/mpeg" {
			res.Body.Close()
			t.Fatalf("unexpected live response: status=%d headers=%v", res.StatusCode, res.Header)
		}
		chunk := make([]byte, len(expected))
		if _, err := io.ReadFull(res.Body, chunk); err != nil || !bytes.Equal(chunk, expected) {
			res.Body.Close()
			t.Fatalf("listener did not get the expected MP3 frames: %v", err)
		}
		return res.Body
	}

	firstListener := listen(original)
	defer firstListener.Close()
	secondListener := listen(original)
	defer secondListener.Close()
	if count := connections.Load(); count != 1 {
		t.Fatalf("two listeners opened %d upstream connections, want one", count)
	}

	res, err := client.Get(radio.URL + "/api/tracks/1")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound {
		t.Fatalf("live mode returned %d for the file endpoint", res.StatusCode)
	}

	close(disconnect)
	waitForLiveStatus(t, client, radio.URL, "reconnecting")
	if _, err := firstListener.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected old live response to end at upstream disconnect, got %v", err)
	}
	res, err = client.Get(radio.URL + "/")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("offline stream status = %d, want 503", res.StatusCode)
	}
	close(reconnectAudio)
	second := waitForLiveStatus(t, client, radio.URL, "on_air")
	if second.StartedAt == nil || !second.StartedAt.After(*first.StartedAt) {
		t.Fatalf("reconnected stream did not get a new start time: %+v", second)
	}
	listener := listen(reconnected)
	listener.Close()
	if count := connections.Load(); count != 2 {
		t.Fatalf("expected exactly one reconnect, got %d total upstream connections", count)
	}
}

func waitForLiveStatus(t *testing.T, client *http.Client, address, expected string) liveNowPlaying {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var playing liveNowPlaying
	for time.Now().Before(deadline) {
		res, err := client.Get(address + "/api/now-playing")
		if err != nil {
			t.Fatal(err)
		}
		playing = liveNowPlaying{}
		err = json.NewDecoder(res.Body).Decode(&playing)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || playing.Mode != "live" || playing.ServerTime.IsZero() {
			t.Fatalf("invalid live status: status=%d body=%+v err=%v", res.StatusCode, playing, err)
		}
		if playing.Status == expected {
			return playing
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("live status = %q, want %q", playing.Status, expected)
	return liveNowPlaying{}
}
