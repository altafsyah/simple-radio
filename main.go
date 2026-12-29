package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"simple-radio/app"
	"simple-radio/app/helper"
)

const envFilePath = ".env"

func main() {
	if err := helper.LoadEnvFile(envFilePath); err != nil {
		log.Fatal(err)
	}
	mode := envValue("RADIO_SOURCE", "playlist")
	server, err := newServer(context.Background(), mode)
	if err != nil {
		log.Fatal(err)
	}
	log.Printf("Listening on %s in %s mode", server.Addr, mode)
	log.Fatal(server.ListenAndServe())
}

func newServer(ctx context.Context, mode string) (*http.Server, error) {
	port, err := strconv.Atoi(envValue("RADIO_PORT", "8448"))
	if err != nil || port < 1 || port > 65535 {
		return nil, errors.New("RADIO_PORT must be an integer between 1 and 65535")
	}
	readHeaderTimeout, err := envDuration("RADIO_READ_HEADER_TIMEOUT", "5s")
	if err != nil {
		return nil, err
	}
	idleTimeout, err := envDuration("RADIO_IDLE_TIMEOUT", "60s")
	if err != nil {
		return nil, err
	}

	handler, err := newRadioHandler(ctx, mode)
	if err != nil {
		return nil, err
	}
	return &http.Server{
		Addr:              net.JoinHostPort(envValue("RADIO_HOST", ""), strconv.Itoa(port)),
		Handler:           handler,
		ReadHeaderTimeout: readHeaderTimeout,
		IdleTimeout:       idleTimeout,
	}, nil
}

func newRadioHandler(ctx context.Context, mode string) (http.Handler, error) {
	switch mode {
	case "playlist":
		sources, err := app.LoadPlaylist(envValue("RADIO_PLAYLIST_FILE", "app/files/playlist.json"))
		if err != nil {
			return nil, err
		}
		radio, err := app.NewRadio(sources)
		if err != nil {
			return nil, err
		}
		return radio.Handler(), nil
	case "upstream":
		upstream, err := app.NewUpstream(ctx, os.Getenv("RADIO_UPSTREAM_URL"))
		if err != nil {
			return nil, err
		}
		return upstream.Handler(), nil
	default:
		return nil, errors.New("RADIO_SOURCE must be playlist or upstream")
	}
}

func envValue(name, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(name)); value != "" {
		return value
	}
	return fallback
}

func envDuration(name, fallback string) (time.Duration, error) {
	value, err := time.ParseDuration(envValue(name, fallback))
	if err != nil || value <= 0 {
		return 0, fmt.Errorf("%s must be a positive Go duration such as 5s or 1m", name)
	}
	return value, nil
}
