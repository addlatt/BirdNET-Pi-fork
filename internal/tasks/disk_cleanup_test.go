package tasks

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/birdnet-pi/birdnet/internal/locks"
)

func TestPurgeRemovesOldestUnlockedRecordingsWithSpectrograms(t *testing.T) {
	birdsongs, data := t.TempDir(), t.TempDir()
	extracted := filepath.Join(birdsongs, "Extracted")
	processed := filepath.Join(birdsongs, "Processed")
	staleDate := filepath.Join(extracted, "By_Date", "2025-01-01")
	old := time.Now().AddDate(0, 0, -100)
	for _, dir := range []string{processed, staleDate} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(dir, old, old)
	}
	path := func(day int) string { return fmt.Sprintf("2026-01-0%d/Wren/w.mp3", day) }
	for day := 1; day <= 4; day++ {
		for _, suffix := range []string{"", ".png"} {
			file := filepath.Join(extracted, "By_Date", path(day)+suffix)
			os.MkdirAll(filepath.Dir(file), 0755)
			os.WriteFile(file, nil, 0644)
		}
	}
	// A second species makes one pass delete 5/2 = 2 recordings
	other := filepath.Join(extracted, "By_Date", "2026-01-09/Crow/c.mp3")
	os.MkdirAll(filepath.Dir(other), 0755)
	os.WriteFile(other, nil, 0644)

	if err := locks.Set(data, path(1), true); err != nil {
		t.Fatal(err)
	}
	task := NewDiskCleanupTask(nil, extracted, "", data)
	if err := task.purgeOldRecordings(context.Background()); err != nil {
		t.Fatal(err)
	}
	for day, want := range map[int]bool{1: true, 2: false, 3: false, 4: true} {
		for _, suffix := range []string{"", ".png"} {
			_, err := os.Stat(filepath.Join(extracted, "By_Date", path(day)+suffix))
			if (err == nil) != want {
				t.Errorf("day %d%s: exists should be %v", day, suffix, want)
			}
		}
	}

	if _, err := os.Stat(processed); err != nil {
		t.Error("the empty Processed folder must be kept")
	}
	if _, err := os.Stat(staleDate); err == nil {
		t.Error("old empty date folder should be removed")
	}

	os.WriteFile(filepath.Join(data, "disk_check_exclude.txt"), []byte("damaged"), 0644)
	if err := task.purgeOldRecordings(context.Background()); err == nil {
		t.Error("purge must refuse to run without a valid lock list")
	}
}
