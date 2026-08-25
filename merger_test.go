package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writeVideo(t *testing.T, path string, size int, modTime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := make([]byte, size)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modTime, modTime); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoverDayGroupsSortsAndSkipsCurrentDay(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	old := now.Add(-48 * time.Hour)
	writeVideo(t, filepath.Join(root, "AA-BB-CC", "2026073002", "10_02.mp4"), 2, old)
	writeVideo(t, filepath.Join(root, "AA-BB-CC", "2026073001", "10_01.mp4"), 1, old)
	writeVideo(t, filepath.Join(root, "AA-BB-CC", "2026080101", "10_current.mp4"), 1, old)

	groups, err := DiscoverGroups(Config{Source: root, Mode: "day", Settle: 30 * time.Minute, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Key != "20260730" {
		t.Fatalf("unexpected groups: %#v", groups)
	}
	if got := filepath.Base(groups[0].Files[0].Path); got != "10_01.mp4" {
		t.Fatalf("files not sorted, first=%s", got)
	}
}

func TestDiscoverSkipsActiveHour(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local)
	writeVideo(t, filepath.Join(root, "MAC", "2026073010", "10_old.mp4"), 1, now.Add(-48*time.Hour))
	writeVideo(t, filepath.Join(root, "MAC", "2026073010", "10_active.mp4"), 1, now.Add(-5*time.Minute))

	groups, err := DiscoverGroups(Config{Source: root, Mode: "hour", Settle: 30 * time.Minute, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("active directory should be skipped: %#v", groups)
	}
}

func TestDiscoverDaySkipsWholeDayWhenOneHourIsActive(t *testing.T) {
	root := t.TempDir()
	now := time.Date(2026, 8, 1, 12, 0, 0, 0, time.Local)
	writeVideo(t, filepath.Join(root, "MAC", "2026073009", "10_old.mp4"), 1, now.Add(-48*time.Hour))
	writeVideo(t, filepath.Join(root, "MAC", "2026073010", "10_active.mp4"), 1, now.Add(-5*time.Minute))

	groups, err := DiscoverGroups(Config{Source: root, Mode: "day", Settle: 30 * time.Minute, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 0 {
		t.Fatalf("whole day should be skipped while any hour is active: %#v", groups)
	}
}

func TestOutputPath(t *testing.T) {
	group := MergeGroup{Date: "20260730", Hour: "09"}
	if got := outputPath("/out", "day", group); got != filepath.Join("/out", "2026", "07", "2026-07-30.mp4") {
		t.Fatal(got)
	}
	if got := outputPath("/out", "hour", group); got != filepath.Join("/out", "2026", "07", "30", "09.mp4") {
		t.Fatal(got)
	}
}
