package main

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStudioWorkflow(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "videos")
	if err := os.MkdirAll(filepath.Join(root, group), 0755); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(root, group, "test.kenh_2026-11-23_7704269286369512711_hd.mp4")
	cmd := hidden(t.Context(), "ffmpeg.exe", "-v", "error", "-f", "lavfi", "-i", "color=c=purple:s=128x160:r=15", "-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", source)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("fixture: %s %v", out, e)
	}
	media, e := newMedia()
	if e != nil {
		t.Fatal(e)
	}
	a := &App{data: base, media: media, state: State{Folder: root}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	wait := func() State {
		t.Helper()
		for i := 0; i < 600; i++ {
			s := a.snapshot()
			if !s.Running && s.Busy == "" {
				return s
			}
			time.Sleep(40 * time.Millisecond)
		}
		t.Fatal("timeout")
		return State{}
	}
	must(a.groupSetting(true))
	a.themeSetting("dark")
	const link = "https://www.tiktok.com/@test.kenh/video/7704269286369512711"
	a.mu.Lock()
	a.state.Jobs = []Job{{Link: link, Status: "active"}, {Link: link + "?variant=1", Status: "waiting"}, {Link: "https://example.com/failed", Status: "error"}}
	a.saveLocked()
	a.mu.Unlock()
	a = &App{data: base, media: media}
	a.restore()
	if !a.state.Group || a.state.Theme != "dark" || a.state.Jobs[0].Status != "cancelled" {
		t.Fatalf("restore: %+v", a.state)
	}
	must(a.resume(false))
	s := wait()
	if s.Jobs[0].Status != "skipped" || s.Jobs[1].Status != "skipped" || s.Jobs[2].Status != "error" {
		t.Fatalf("resume: %+v", s.Jobs)
	}
	must(a.organize("accounts"))
	s = wait()
	grouped := filepath.Join(root, "test.kenh", filepath.Base(source))
	if s.Jobs[0].Path != grouped || !isMP4(grouped) {
		t.Fatalf("group: %+v", s)
	}
	must(a.organize("collect"))
	s = wait()
	moved := filepath.Join(root, accountBox, "test.kenh", filepath.Base(source))
	if s.Jobs[0].Path != moved || !isMP4(moved) {
		t.Fatalf("collect: %+v", s)
	}
	must(a.organize("export"))
	wait()
	must(a.organize("export"))
	wait()
	if len(allVideos(filepath.Join(root, exportBox), true)) != 1 || !isMP4(moved) {
		t.Fatal("copy must preserve the original and skip repeated copies")
	}
	must(a.play(moved))
	p := a.snapshot()
	req, e := http.NewRequestWithContext(context.Background(), "GET", p.PlayerURL, nil)
	must(e)
	req.Header.Set("Range", "bytes=0-31")
	resp, e := http.DefaultClient.Do(req)
	must(e)
	resp.Body.Close()
	if resp.StatusCode != 206 {
		t.Fatalf("seek returned %d", resp.StatusCode)
	}
	if a.play(filepath.Join(base, "outside.mp4")) == nil {
		t.Fatal("outside playback accepted")
	}
	must(a.compatiblePlayback(moved))
	deadline := time.Now().Add(20 * time.Second)
	for a.snapshot().PlayerStatus == "encoding" && time.Now().Before(deadline) {
		time.Sleep(40 * time.Millisecond)
	}
	if p = a.snapshot(); p.PlayerStatus != "converted" || !strings.HasSuffix(p.PlayerURL, ".mp4") {
		t.Fatalf("preview %+v", p)
	}
	preview := a.media.file
	a.stopPlayback()
	if _, e = os.Stat(preview); !os.IsNotExist(e) {
		t.Fatal("temporary preview not cleaned")
	}
	t.Log("restore, resume, duplicate detection, folder moves, MP4 export, seek and conversion verified")
}
