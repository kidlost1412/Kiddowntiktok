package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const accountBox = "Thu-muc-tai-khoan"
const exportBox = "Tat-ca-MP4"

func (a *App) saveLocked() {
	if a.data == "" {
		return
	}
	raw, err := json.Marshal(a.state)
	if err != nil {
		return
	}
	temp, err := os.CreateTemp(a.data, "state-")
	if err != nil {
		a.state.Warning = "Không lưu được hàng đợi."
		return
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(raw)
	if e := temp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(temp.Name(), filepath.Join(a.data, "state.json"))
	}
	if err != nil {
		a.state.Warning = "Không lưu được hàng đợi."
	}
}
func (a *App) restore() {
	raw, e := os.ReadFile(filepath.Join(a.data, "state.json"))
	if e != nil {
		return
	}
	var state State
	if json.Unmarshal(raw, &state) != nil || !filepath.IsAbs(state.Folder) {
		return
	}
	state.Running = false
	state.Busy = ""
	state.Warning = ""
	for i := range state.Jobs {
		if state.Jobs[i].Status == "active" {
			state.Jobs[i].Status = "cancelled"
		}
	}
	a.state = state
}
func (a *App) groupSetting(enabled bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Hãy đợi thao tác đang chạy.")
	}
	a.state.Group = enabled
	a.state.Revision++
	a.saveLocked()
	return nil
}

func (a *App) resume(retry bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Đang xử lý dữ liệu.")
	}
	jobs := append([]Job{}, a.state.Jobs...)
	pending := 0
	for i := range jobs {
		if jobs[i].Status == "cancelled" || (retry && jobs[i].Status == "error") || jobs[i].Status == "waiting" {
			jobs[i].Status = "waiting"
			jobs[i].Error = ""
			pending++
		}
	}
	if pending == 0 {
		return fmt.Errorf("Không còn link cần xử lý.")
	}
	return a.launchLocked(jobs)
}

type LibraryVideo struct {
	Path   string `json:"path"`
	Name   string `json:"name"`
	Folder string `json:"folder"`
	Size   int64  `json:"size"`
}

func allVideos(root string, includeExports bool) []LibraryVideo {
	result := []LibraryVideo{}
	filepath.WalkDir(root, func(path string, d fs.DirEntry, e error) error {
		if e != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && strings.EqualFold(d.Name(), trashBox) {
				return filepath.SkipDir
			}
			if path != root && !includeExports && strings.EqualFold(d.Name(), exportBox) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(path), ".mp4") || !d.Type().IsRegular() {
			return nil
		}
		info, e := d.Info()
		if e != nil || info.Size() == 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		result = append(result, LibraryVideo{path, d.Name(), rel, info.Size()})
		return nil
	})
	sort.Slice(result, func(i, j int) bool { return strings.ToLower(result[i].Name) < strings.ToLower(result[j].Name) })
	return result
}
func (a *App) library() []LibraryVideo { return allVideos(a.snapshot().Folder, true) }

func childFolder(base, name string) (string, error) {
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}
	realBase, e := filepath.EvalSymlinks(base)
	if e != nil {
		return "", e
	}
	realDir, e := filepath.EvalSymlinks(dir)
	if e != nil {
		return "", e
	}
	if !strings.EqualFold(realDir, filepath.Join(realBase, name)) {
		return "", fmt.Errorf("Thư mục đích là liên kết. Hãy chọn vị trí khác.")
	}
	return dir, nil
}
func creatorFor(name string) string {
	m := creatorName.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	user := m[1]
	if user == "." || user == ".." || strings.EqualFold(user, group) || strings.EqualFold(user, accountBox) || strings.EqualFold(user, exportBox) {
		return ""
	}
	return user
}
func creatorDir(root, user string) (string, error) {
	archived := filepath.Join(root, accountBox)
	if st, e := os.Stat(archived); e == nil && st.IsDir() {
		parent, err := childFolder(root, accountBox)
		if err != nil {
			return "", err
		}
		return childFolder(parent, user)
	}
	return childFolder(root, user)
}
func sameFileContent(left, right string) bool {
	l, e := os.Stat(left)
	if e != nil {
		return false
	}
	r, e := os.Stat(right)
	if e != nil || l.Size() != r.Size() {
		return false
	}
	hash := func(path string) ([]byte, error) {
		file, e := os.Open(path)
		if e != nil {
			return nil, e
		}
		defer file.Close()
		h := sha256.New()
		if _, e = io.Copy(h, file); e != nil {
			return nil, e
		}
		return h.Sum(nil), nil
	}
	x, e := hash(left)
	if e != nil {
		return false
	}
	y, e := hash(right)
	return e == nil && string(x) == string(y)
}
func safeTarget(source, folder string) (string, bool, error) {
	name := filepath.Base(source)
	ext := filepath.Ext(name)
	for i := 1; i < 10000; i++ {
		target := filepath.Join(folder, name)
		if i > 1 {
			target = filepath.Join(folder, strings.TrimSuffix(name, ext)+fmt.Sprintf("_%d", i)+ext)
		}
		if strings.EqualFold(source, target) {
			return target, true, nil
		}
		if _, err := os.Lstat(target); os.IsNotExist(err) {
			return target, false, nil
		} else if err != nil {
			return "", false, err
		}
		if sameFileContent(source, target) {
			return target, true, nil
		}
	}
	return "", false, fmt.Errorf("Quá nhiều file trùng tên.")
}

func (a *App) organize(mode string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Hãy đợi thao tác đang chạy.")
	}
	if mode != "accounts" && mode != "collect" && mode != "export" {
		return fmt.Errorf("Thao tác không hợp lệ.")
	}
	a.state.Busy = mode
	a.state.Notice = ""
	a.state.Warning = ""
	a.state.Revision++
	root := a.state.Folder
	go a.runOrganize(root, mode)
	return nil
}

func (a *App) runOrganize(root, mode string) {
	changes, skips, failures := 0, 0, 0
	affected := map[string]string{}
	if err := os.MkdirAll(root, 0755); err != nil {
		failures++
	} else if mode == "collect" {
		dir, err := childFolder(root, accountBox)
		if err != nil {
			failures++
		} else {
			entries, _ := os.ReadDir(root)
			for _, entry := range entries {
				if !entry.IsDir() || strings.EqualFold(entry.Name(), accountBox) || strings.EqualFold(entry.Name(), exportBox) || strings.EqualFold(entry.Name(), trashBox) {
					continue
				}
				old := filepath.Join(root, entry.Name())
				videos := allVideos(old, false)
				if len(videos) == 0 {
					continue
				}
				target := filepath.Join(dir, entry.Name())
				if _, err := os.Lstat(target); !os.IsNotExist(err) {
					skips++
					continue
				}
				if err := moveNoReplace(old, target); err != nil {
					failures++
					continue
				}
				for _, video := range videos {
					rel, _ := filepath.Rel(old, video.Path)
					affected[video.Path] = filepath.Join(target, rel)
				}
				changes++
			}
		}
	} else {
		dest := ""
		if mode == "export" {
			var err error
			dest, err = childFolder(root, exportBox)
			if err != nil {
				failures++
			}
		}
		if failures == 0 {
			for _, video := range allVideos(root, false) {
				folder := dest
				if mode == "accounts" {
					user := creatorFor(video.Name)
					if user == "" {
						skips++
						continue
					}
					var err error
					folder, err = creatorDir(root, user)
					if err != nil {
						failures++
						continue
					}
				}
				target, same, err := safeTarget(video.Path, folder)
				if err != nil {
					failures++
					continue
				}
				if same {
					skips++
					continue
				}
				if mode == "export" {
					err = commitFile(video.Path, target)
				} else {
					err = moveNoReplace(video.Path, target)
				}
				if err != nil {
					failures++
					continue
				}
				if mode == "accounts" {
					affected[video.Path] = target
					old := filepath.Dir(video.Path)
					if old != root && !strings.EqualFold(old, filepath.Join(root, accountBox)) {
						os.Remove(old)
					}
				}
				changes++
			}
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for i := range a.state.Jobs {
		if p := affected[a.state.Jobs[i].Path]; p != "" {
			a.state.Jobs[i].Path = p
		}
	}
	a.state.Busy = ""
	noun := "video"
	if mode == "collect" {
		noun = "thư mục"
	}
	a.state.Notice = fmt.Sprintf("Đã xử lý %d %s · Bỏ qua %d.", changes, noun, skips)
	if failures > 0 {
		a.state.Warning = fmt.Sprintf("%d mục gặp lỗi khi ghi hoặc di chuyển.", failures)
	}
	a.state.LibraryRevision++
	a.state.Revision++
	a.saveLocked()
}

type mediaServer struct {
	mu         sync.Mutex
	url        string
	secret     string
	file       string
	temp       string
	generation int
	cancel     context.CancelFunc
	thumbs     map[string]thumbRef
	thumbSlots chan struct{}
}

func newMedia() (*mediaServer, error) {
	l, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return nil, e
	}
	token := make([]byte, 24)
	if _, e = rand.Read(token); e != nil {
		l.Close()
		return nil, e
	}
	m := &mediaServer{url: "http://" + l.Addr().String(), secret: hex.EncodeToString(token), thumbs: make(map[string]thumbRef), thumbSlots: make(chan struct{}, 2)}
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(m.serve)}
	go server.Serve(l)
	return m, nil
}
func (m *mediaServer) serve(w http.ResponseWriter, r *http.Request) {
	if key, ok := strings.CutPrefix(r.URL.Path, "/"+m.secret+"/thumb/"); ok {
		m.serveThumbnail(w, r, key)
		return
	}
	m.mu.Lock()
	expected := fmt.Sprintf("/%s/%d.mp4", m.secret, m.generation)
	file := m.file
	m.mu.Unlock()
	if r.URL.Path != expected || file == "" || (r.Method != "GET" && r.Method != "HEAD") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	w.Header().Set("Cache-Control", "no-store")
	http.ServeFile(w, r, file)
}
func withinRoot(root, path string) (string, bool) {
	realRoot, e := filepath.EvalSymlinks(root)
	if e != nil {
		return "", false
	}
	realPath, e := filepath.EvalSymlinks(path)
	if e != nil {
		return "", false
	}
	rel, e := filepath.Rel(realRoot, realPath)
	return realPath, e == nil && filepath.IsLocal(rel) && rel != "." && !trashedPath(rel) && strings.EqualFold(filepath.Ext(realPath), ".mp4")
}
func (a *App) play(path string) error {
	root := a.snapshot().Folder
	source, ok := withinRoot(root, path)
	if !ok || !isMP4(source) {
		return fmt.Errorf("Không tìm thấy MP4 trong thư viện hiện tại.")
	}
	m := a.media
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	if m.temp != "" {
		os.Remove(m.temp)
		m.temp = ""
	}
	m.generation++
	m.file = source
	a.setPlayback("ready", fmt.Sprintf("%s/%s/%d.mp4", m.url, m.secret, m.generation), "")
	return nil
}
func (a *App) stopPlayback() {
	m := a.media
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.file = ""
	if m.temp != "" {
		os.Remove(m.temp)
		m.temp = ""
	}
	m.generation++
	a.setPlayback("", "", "")
}
func (a *App) setPlayback(status, url, detail string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.PlayerStatus = status
	a.state.PlayerURL = url
	a.state.PlayerError = detail
	a.state.Revision++
}
func (a *App) compatiblePlayback(path string) error {
	source, ok := withinRoot(a.snapshot().Folder, path)
	if !ok || !isMP4(source) {
		return fmt.Errorf("Không tìm thấy MP4 trong thư viện hiện tại.")
	}
	ffmpeg, e := exec.LookPath("ffmpeg.exe")
	if e != nil {
		return fmt.Errorf("Cần FFmpeg để xem video mã hóa HEVC trong app.")
	}
	m := a.media
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	m.cancel = cancel
	if m.temp != "" {
		os.Remove(m.temp)
		m.temp = ""
	}
	m.generation++
	generation := m.generation
	m.file = ""
	a.setPlayback("encoding", "", "")
	go func() {
		defer cancel()
		temp, e := os.CreateTemp(a.data, "preview-*.mp4")
		if e == nil {
			temp.Close()
			cmd := hidden(ctx, ffmpeg, "-nostdin", "-loglevel", "error", "-y", "-i", source, "-map", "0:v:0", "-map", "0:a:0?", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p", "-vf", "scale=-2:720", "-c:a", "aac", "-movflags", "+faststart", temp.Name())
			e = cmd.Run()
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.generation != generation || e != nil {
			if temp != nil {
				os.Remove(temp.Name())
			}
			if m.generation == generation {
				a.setPlayback("error", "", "Không tạo được bản xem tương thích.")
			}
			return
		}
		m.file = temp.Name()
		m.temp = m.file
		a.setPlayback("converted", fmt.Sprintf("%s/%s/%d.mp4", m.url, m.secret, generation), "")
	}()
	return nil
}

func (a *App) themeSetting(value string) {
	if value != "light" && value != "dark" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.Theme = value
	a.state.Revision++
	a.saveLocked()
}
