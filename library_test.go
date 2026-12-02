package main

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrashRestoreAndThumbnail(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "tai-khoan")
	if err := os.Mkdir(sourceDir, 0755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(sourceDir, "author_2026-09-27_7678285236383272210_hd.mp4")
	cmd := hidden(t.Context(), "ffmpeg.exe", "-v", "error", "-f", "lavfi", "-i", "color=c=purple:s=128x160:r=15", "-t", "1", "-c:v", "libx264", "-pix_fmt", "yuv420p", file)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatalf("fixture: %s %v", out, e)
	}
	media, e := newMedia()
	if e != nil {
		t.Fatal(e)
	}
	const id = "7678285236383272210"
	a := &App{media: media, state: State{Folder: root, Jobs: []Job{{ID: id, Path: file, Status: "done"}}}}
	url, e := a.thumbnail(file)
	if e != nil {
		t.Fatal(e)
	}
	resp, e := http.Get(url)
	if e != nil {
		t.Fatal(e)
	}
	data, e := io.ReadAll(resp.Body)
	resp.Body.Close()
	if e != nil || resp.StatusCode != 200 || len(data) < 3 || data[0] != 0xff || data[1] != 0xd8 {
		t.Fatalf("thumbnail status %d, bytes %d, err %v", resp.StatusCode, len(data), e)
	}
	item, e := a.trashVideo(file)
	if e != nil {
		t.Fatal(e)
	}
	if len(a.library()) != 0 || len(scan(root)) != 0 || a.snapshot().Jobs[0].Path != "" {
		t.Fatal("trashed video still visible")
	}
	trash := a.listTrash()
	if len(trash) != 1 || trash[0].ID != item || trash[0].Original != filepath.Join("tai-khoan", filepath.Base(file)) {
		t.Fatalf("trash: %+v", trash)
	}
	if _, e = a.thumbnail(filepath.Join(root, trashBox, item, "video.mp4")); e == nil {
		t.Fatal("trash thumbnail unexpectedly accessible")
	}
	if _, e = a.trashVideo(filepath.Join(root, trashBox, item, "video.mp4")); e == nil {
		t.Fatal("trashed video could be deleted again")
	}
	box := filepath.Join(root, trashBox)
	meta := filepath.Join(box, item, "entry.json")
	raw, e := os.ReadFile(meta)
	if e != nil {
		t.Fatal(e)
	}
	invalid := trash[0]
	invalid.Original = filepath.Join("..", "outside.mp4")
	data, _ = json.Marshal(invalid)
	if e = os.WriteFile(meta, data, 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = a.restoreVideo(item); e == nil {
		t.Fatal("path traversal accepted")
	}
	if e = os.WriteFile(meta, raw, 0600); e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(file, []byte("collision sentinel"), 0600); e != nil {
		t.Fatal(e)
	}
	result, e := a.restoreVideo(item)
	if e != nil {
		t.Fatal(e)
	}
	original, e := os.ReadFile(file)
	if e != nil || string(original) != "collision sentinel" || !isMP4(result) {
		t.Fatal("restore modified another file")
	}
	if !strings.HasSuffix(result, "_2.mp4") || a.snapshot().Jobs[0].Path != result || len(a.listTrash()) != 0 {
		t.Fatalf("unexpected restore: %s", result)
	}
	if _, e = a.restoreVideo(item); e == nil {
		t.Fatal("restored twice")
	}
}
