package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// LoadPlaylist resolves relative audio paths from the playlist file's directory.
func LoadPlaylist(path string) ([]AudioSource, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read playlist: %w", err)
	}

	var sources []AudioSource
	if err := json.Unmarshal(data, &sources); err != nil {
		return nil, fmt.Errorf("parse playlist %q: %w", path, err)
	}
	if len(sources) == 0 {
		return nil, fmt.Errorf("playlist %q must contain at least one track", path)
	}

	for i := range sources {
		source := &sources[i]
		if strings.TrimSpace(source.Title) == "" || strings.TrimSpace(source.FilePath) == "" {
			return nil, fmt.Errorf("playlist %q track %d requires title and filePath", path, i+1)
		}
		if !filepath.IsAbs(source.FilePath) {
			source.FilePath = filepath.Join(filepath.Dir(path), source.FilePath)
		}
	}
	return sources, nil
}
