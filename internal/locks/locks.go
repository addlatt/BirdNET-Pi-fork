// Package locks stores which recordings are protected from automatic cleanup.
//
// The list is data/disk_check_exclude.txt, one path per line relative to
// By_Date, such as 2026-01-06/American_Robin/American_Robin-88-....mp3.
package locks

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

const (
	fileName    = "disk_check_exclude.txt"
	startMarker = "##start"
	endMarker   = "##end"
)

var mu sync.Mutex

// Load returns the locked recordings. A missing list means nothing is locked.
// A list without its start marker is treated as damaged, so that cleanup never
// deletes recordings it should have protected.
func Load(dataDir string) (map[string]bool, error) {
	return read(filepath.Join(dataDir, fileName))
}

// Set locks or unlocks a recording.
func Set(dataDir, recording string, locked bool) error {
	return update(dataDir, func(list map[string]bool) {
		if locked {
			list[recording] = true
		} else {
			delete(list, recording)
		}
	})
}

// Rename keeps a recording's lock when its file is renamed.
func Rename(dataDir, from, to string) error {
	return update(dataDir, func(list map[string]bool) {
		if list[from] {
			delete(list, from)
			list[to] = true
		}
	})
}

// Migrate moves a list from its old location in the scripts directory, where
// cleanup never looked for it.
func Migrate(scriptsDir, dataDir string) error {
	oldPath := filepath.Join(scriptsDir, fileName)
	if _, err := os.Stat(oldPath); os.IsNotExist(err) {
		return nil
	}
	old, err := read(oldPath)
	if err != nil {
		return err
	}
	if err := update(dataDir, func(list map[string]bool) {
		for recording := range old {
			list[recording] = true
		}
	}); err != nil {
		return err
	}
	return os.Remove(oldPath)
}

func read(path string) (map[string]bool, error) {
	list := make(map[string]bool)
	content, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return list, nil
	}
	if err != nil {
		return nil, err
	}
	started := false
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		if line == startMarker {
			started = true
		}
		if line != "" && !strings.HasPrefix(line, "#") {
			// Older lists also name each spectrogram
			list[strings.TrimSuffix(line, ".png")] = true
		}
	}
	if !started {
		return nil, fmt.Errorf("lock list %s is damaged: missing %s", path, startMarker)
	}
	return list, nil
}

func update(dataDir string, change func(map[string]bool)) error {
	mu.Lock()
	defer mu.Unlock()

	path := filepath.Join(dataDir, fileName)
	list, err := read(path)
	if err != nil {
		return err
	}
	change(list)

	recordings := make([]string, 0, len(list))
	for recording := range list {
		recordings = append(recordings, recording)
	}
	sort.Strings(recordings)
	lines := append([]string{startMarker}, recordings...)
	lines = append(lines, endMarker, "")

	// Replace the file in one step so a crash cannot leave half a list
	if err := os.WriteFile(path+".tmp", []byte(strings.Join(lines, "\n")), 0644); err != nil {
		return err
	}
	return os.Rename(path+".tmp", path)
}
