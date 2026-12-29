package app

import (
	"errors"
	"sort"
	"time"
)

type Radio struct {
	tracks   []track
	duration time.Duration
	started  time.Time
}

func NewRadio(sources []AudioSource) (*Radio, error) {
	if len(sources) == 0 {
		return nil, errors.New("radio requires at least one audio source")
	}
	radio := &Radio{tracks: make([]track, 0, len(sources))}
	for _, source := range sources {
		track, err := loadTrack(source)
		if err != nil {
			return nil, err
		}
		radio.tracks = append(radio.tracks, track)
		radio.duration += track.duration
	}
	radio.started = time.Now()
	return radio, nil
}

type playback struct {
	trackIndex int
	startedAt  time.Time
}

func (r *Radio) playbackAt(now time.Time) playback {
	elapsed := max(now.Sub(r.started), 0)
	offset := elapsed % r.duration
	trackIndex := 0
	for offset >= r.tracks[trackIndex].duration {
		offset -= r.tracks[trackIndex].duration
		trackIndex++
	}
	return playback{trackIndex: trackIndex, startedAt: r.started.Add(elapsed - offset)}
}

type streamCursor struct {
	playback
	chunkIndex int
}

func (r *Radio) cursorAt(now time.Time) streamCursor {
	current := r.playbackAt(now)
	chunks := r.tracks[current.trackIndex].chunks
	elapsed := now.Sub(current.startedAt)
	next := sort.Search(len(chunks), func(i int) bool {
		return chunks[i].at > elapsed
	})
	return streamCursor{playback: current, chunkIndex: max(next-1, 0)}
}

func (c *streamCursor) chunk(r *Radio) (audioChunk, time.Time) {
	chunk := r.tracks[c.trackIndex].chunks[c.chunkIndex]
	return chunk, c.startedAt.Add(chunk.at)
}

func (c *streamCursor) advance(r *Radio) {
	track := r.tracks[c.trackIndex]
	c.chunkIndex++
	if c.chunkIndex == len(track.chunks) {
		c.startedAt = c.startedAt.Add(track.duration)
		c.trackIndex = (c.trackIndex + 1) % len(r.tracks)
		c.chunkIndex = 0
	}
}
