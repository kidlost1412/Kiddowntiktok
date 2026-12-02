package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveBatchTen(t *testing.T) {
	if os.Getenv("CLIPDESK_LIVE_QA") != "1" {
		t.Skip("opt-in live test")
	}
	root := t.TempDir()
	input, e := os.ReadFile("qa-links.txt")
	if e != nil {
		t.Fatal(e)
	}
	a := &App{data: root, state: State{Folder: filepath.Join(root, "videos"), Workers: 10, Group: true}}
	started := time.Now()
	if e := a.start(string(input)); e != nil {
		t.Fatal(e)
	}
	peak := 0
	for a.snapshot().Running {
		active := 0
		for _, job := range a.snapshot().Jobs {
			if job.Status == "active" {
				active++
			}
		}
		if active > peak {
			peak = active
		}
		if time.Since(started) > 4*time.Minute {
			a.stop()
			t.Fatal("batch deadline")
		}
		time.Sleep(35 * time.Millisecond)
	}
	final := a.snapshot()
	if peak != 10 {
		t.Errorf("Wanted 10 simultaneous jobs, observed %d", peak)
	}
	playable := 0
	for _, job := range final.Jobs {
		if job.Status != "done" {
			continue
		}
		cmd := hidden(t.Context(), "ffprobe.exe", "-v", "error", "-show_entries", "stream=codec_type", "-of", "csv=p=0", job.Path)
		res, e := cmd.Output()
		if e != nil || !strings.Contains(string(res), "video") || !strings.Contains(string(res), "audio") {
			t.Errorf("%s streams: %s %v", job.ID, res, e)
			continue
		}
		playable++
	}
	t.Logf("LIVE peak tasks=%d, playable=%d/%d, elapsed=%v", peak, playable, len(final.Jobs), time.Since(started).Round(time.Second))
	for _, job := range final.Jobs {
		t.Logf("LIVE id=%s status=%s via=%s bytes=%d error=%s", job.ID, job.Status, job.Source, job.Bytes, job.Error)
	}
	raw, _ := json.MarshalIndent(final.Jobs, "", "  ")
	if e = os.WriteFile("../batch-comparison.json", raw, 0600); e != nil {
		t.Fatal(e)
	}
	if playable != len(final.Jobs) {
		t.Fail()
	}
}
