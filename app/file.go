package app

import (
	"bytes"
	"fmt"
	"os"
	"time"
)

const chunkDuration = 100 * time.Millisecond

type AudioSource struct {
	Title    string `json:"title"`
	Artist   string `json:"artist"`
	Album    string `json:"album"`
	FilePath string `json:"filePath"`
}

type audioChunk struct {
	at   time.Duration
	data []byte
}

type track struct {
	AudioSource
	data     []byte
	chunks   []audioChunk
	duration time.Duration
}

func loadTrack(source AudioSource) (track, error) {
	data, err := os.ReadFile(source.FilePath)
	if err != nil {
		return track{}, err
	}
	chunks, duration, err := indexMP3(data)
	if err != nil {
		return track{}, fmt.Errorf("%s: %w", source.FilePath, err)
	}
	return track{AudioSource: source, data: data, chunks: chunks, duration: duration}, nil
}

func indexMP3(data []byte) ([]audioChunk, time.Duration, error) {
	offset := 0
	if bytes.HasPrefix(data, []byte("ID3")) {
		if len(data) < 10 || (data[6]|data[7]|data[8]|data[9])&0x80 != 0 {
			return nil, 0, fmt.Errorf("invalid ID3v2 header")
		}
		tagSize := int(data[6])<<21 | int(data[7])<<14 | int(data[8])<<7 | int(data[9])
		offset = 10 + tagSize
		if data[3] == 4 && data[5]&0x10 != 0 {
			offset += 10 // ID3v2.4 footer
		}
	}

	var (
		chunks     []audioChunk
		duration   time.Duration
		chunkStart time.Duration
		chunkByte  = offset
	)
	for offset < len(data) {
		remaining := data[offset:]
		if len(remaining) == 128 && bytes.HasPrefix(remaining, []byte("TAG")) {
			break // ID3v1 tag
		}
		frameSize, frameDuration := mp3Frame(remaining)
		if frameSize == 0 || frameSize > len(remaining) {
			return nil, 0, fmt.Errorf("invalid or truncated MP3 frame at byte %d", offset)
		}
		offset += frameSize
		duration += frameDuration
		if duration-chunkStart >= chunkDuration {
			chunks = append(chunks, audioChunk{at: chunkStart, data: data[chunkByte:offset]})
			chunkByte, chunkStart = offset, duration
		}
	}
	if duration == 0 {
		return nil, 0, fmt.Errorf("no MP3 audio frames found")
	}
	if chunkByte < offset {
		chunks = append(chunks, audioChunk{at: chunkStart, data: data[chunkByte:offset]})
	}
	return chunks, duration, nil
}

var (
	mpeg1Bitrates = [...]int{0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 0}
	mpeg2Bitrates = [...]int{0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160, 0}
	sampleRates   = [...]int{44100, 48000, 32000}
)

func mp3Frame(data []byte) (size int, duration time.Duration) {
	if len(data) < 4 || data[0] != 0xff || data[1]&0xe0 != 0xe0 || data[1]>>1&3 != 1 {
		return 0, 0
	}
	rateIndex := data[2] >> 2 & 3
	if rateIndex >= uint8(len(sampleRates)) {
		return 0, 0
	}

	bitrateIndex := data[2] >> 4
	sampleRate := sampleRates[rateIndex]
	samples, bitrate := 576, mpeg2Bitrates[bitrateIndex]
	switch data[1] >> 3 & 3 {
	case 0: // MPEG-2.5
		sampleRate /= 4
	case 1: // Reserved
		return 0, 0
	case 2: // MPEG-2
		sampleRate /= 2
	case 3: // MPEG-1
		samples, bitrate = 1152, mpeg1Bitrates[bitrateIndex]
	}
	if bitrate == 0 {
		return 0, 0
	}
	padding := int(data[2] >> 1 & 1)
	return (samples/8)*bitrate*1000/sampleRate + padding, time.Duration(samples) * time.Second / time.Duration(sampleRate)
}
