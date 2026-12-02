package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDownloadAndSkip(t *testing.T) {
	root := t.TempDir()
	folder := filepath.Join(root, "videos")
	a := &App{data: root, state: State{Folder: folder}}
	const link = "https://www.tiktok.com/@pb.nguyen.nong.dan.81/video/7586264386902297863"
	run := func(input string) State {
		t.Helper()
		if err := a.start(input); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(190 * time.Second)
		for time.Now().Before(deadline) {
			s := a.snapshot()
			if !s.Running {
				return s
			}
			time.Sleep(100 * time.Millisecond)
		}
		a.stop()
		t.Fatal("timeout")
		return State{}
	}
	first := run(link + "\nhttps://example.com/test")
	if first.Jobs[0].Status != "done" || !isMP4(first.Jobs[0].Path) {
		t.Fatalf("download: %+v", first.Jobs[0])
	}
	if first.Jobs[1].Status != "error" {
		t.Fatalf("validation: %+v", first.Jobs[1])
	}
	probe := hidden(t.Context(), "ffprobe.exe", "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=codec_type", "-of", "csv=p=0", first.Jobs[0].Path)
	if result, e := probe.Output(); e != nil || string(result) != "video\r\n" && string(result) != "video\n" {
		t.Fatalf("video stream: %q %v", result, e)
	}
	file, err := os.Stat(first.Jobs[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	second := run(link + "?different=1\n" + link + "?different=2")
	for _, job := range second.Jobs {
		if job.Status != "skipped" {
			t.Fatalf("dedup: %+v", job)
		}
	}
	current, err := os.Stat(first.Jobs[0].Path)
	if err != nil || !current.ModTime().Equal(file.ModTime()) {
		t.Fatal("existing video changed")
	}
	t.Logf("download verified: %d bytes, repeated URLs skipped", file.Size())
}
