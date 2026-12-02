package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"
)

type thumbRef struct{ root, path string }

func (a *App) thumbnail(path string) (string, error) {
	root := a.snapshot().Folder
	file, ok := withinRoot(root, path)
	if !ok {
		return "", fmt.Errorf("Không tìm thấy video.")
	}
	st, err := os.Stat(file)
	if err != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("Không tìm thấy video.")
	}
	if a.media == nil {
		return "", fmt.Errorf("Trình xem chưa sẵn sàng.")
	}
	m := a.media
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%s|%d|%d", m.secret, file, st.Size(), st.ModTime().UnixNano())))
	key := hex.EncodeToString(sum[:16])
	m.mu.Lock()
	if len(m.thumbs) >= 4096 {
		m.thumbs = map[string]thumbRef{}
	}
	m.thumbs[key] = thumbRef{root, file}
	m.mu.Unlock()
	return m.url + "/" + m.secret + "/thumb/" + key + ".jpg", nil
}

func (m *mediaServer) serveThumbnail(w http.ResponseWriter, r *http.Request, key string) {
	if r.Method != "GET" {
		http.NotFound(w, r)
		return
	}
	m.mu.Lock()
	ref, ok := m.thumbs[strings.TrimSuffix(key, ".jpg")]
	m.mu.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	file, valid := withinRoot(ref.root, ref.path)
	if !valid || file != ref.path {
		http.NotFound(w, r)
		return
	}
	ffmpeg, err := exec.LookPath("ffmpeg.exe")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	select {
	case m.thumbSlots <- struct{}{}:
		defer func() { <-m.thumbSlots }()
	case <-ctx.Done():
		return
	}
	cmd := hidden(ctx, ffmpeg, "-nostdin", "-v", "error", "-ss", "0.15", "-i", file, "-map", "0:v:0", "-threads", "1", "-vf", "scale=360:320:force_original_aspect_ratio=decrease", "-frames:v", "1", "-f", "image2pipe", "-c:v", "mjpeg", "-")
	img, err := cmd.Output()
	if err != nil || len(img) < 3 {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(img)
}
