package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	_ "embed"
	webview "github.com/jchv/go-webview2"
	"golang.org/x/sys/windows"
)

//go:embed ui/app.html
var page string

//go:embed ui/app.css
var stylesheet string

//go:embed ui/app.js
var frontend string

//go:embed ui/BeVietnamPro-Regular.ttf
var regularFont []byte

//go:embed ui/BeVietnamPro-SemiBold.ttf
var boldFont []byte

type Job struct {
	Link       string `json:"link"`
	ID         string `json:"id"`
	Status     string `json:"status"`
	Path       string `json:"path,omitempty"`
	Error      string `json:"error,omitempty"`
	Bytes      int64  `json:"bytes,omitempty"`
	TotalBytes int64  `json:"totalBytes,omitempty"`
	Source     string `json:"source,omitempty"`
	Quality    string `json:"quality,omitempty"`
}
type State struct {
	Jobs            []Job  `json:"jobs"`
	Folder          string `json:"folder"`
	Running         bool   `json:"running"`
	Revision        int    `json:"revision"`
	Theme           string `json:"theme"`
	Group           bool   `json:"group"`
	Busy            string `json:"busy"`
	Notice          string `json:"notice"`
	Warning         string `json:"warning"`
	LibraryRevision int    `json:"libraryRevision"`
	PlayerStatus    string `json:"-"`
	PlayerURL       string `json:"-"`
	PlayerError     string `json:"-"`
	Workers         int    `json:"workers"`
	DirectOnly      bool   `json:"directOnly"`
}
type App struct {
	mu       sync.Mutex
	state    State
	cancel   context.CancelFunc
	data     string
	media    *mediaServer
	finished chan struct{}
}

var idPath = regexp.MustCompile("^/[@][^/]+/video/([0-9]{15,22})/?$")
var fileID = regexp.MustCompile("_([0-9]{15,22})_(?:hd|sd|source)(?:_[0-9]+)?[.]mp4$")
var creatorName = regexp.MustCompile("^([A-Za-z0-9._]+)_\\d{4}-\\d{2}-\\d{2}_[0-9]{15,22}_")

const group = "Video-gop-chung"

func main() {
	runtime.LockOSThread()
	mutexName, _ := windows.UTF16PtrFromString("Local\\ClipDesk.Studio")
	lock, mutexErr := windows.CreateMutex(nil, false, mutexName)
	if lock != 0 {
		defer windows.CloseHandle(lock)
	}
	if mutexErr == windows.ERROR_ALREADY_EXISTS {
		message("Kiddowntiktok đang mở. Anh có thể chuyển sang cửa sổ đang dùng.")
		return
	}
	if mutexErr != nil {
		message(mutexErr.Error())
		return
	}
	root, err := os.UserConfigDir()
	if err != nil {
		message(err.Error())
		return
	}
	data := filepath.Join(root, "ClipDesk")
	if err := os.MkdirAll(data, 0700); err != nil {
		message(err.Error())
		return
	}
	home, _ := os.UserHomeDir()
	folder := filepath.Join(home, "Videos", "TikTok")
	for _, candidate := range []string{
		filepath.Join(home, "Desktop", "TikTok-Batch", "videos"),
		filepath.Join(home, "Documents", "Codex", "2026-11-17", "c-v-i-c-i-repo", "outputs", "TikTok-Batch", "videos"),
	} {
		if st, e := os.Stat(candidate); e == nil && st.IsDir() {
			folder = candidate
			break
		}
	}
	if config, e := os.ReadFile(filepath.Join(data, "folder.json")); e == nil {
		var saved string
		if json.Unmarshal(config, &saved) == nil && filepath.IsAbs(saved) {
			folder = saved
		}
	}
	app := &App{data: data, state: State{Folder: folder, Jobs: []Job{}}}
	app.restore()
	app.state.Workers = workerCount(app.state.Workers)
	app.media, err = newMedia()
	if err != nil {
		message("Không khởi động được trình xem video.")
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--smoke" {
		fmt.Println(app.snapshot())
		return
	}
	view := webview.NewWithOptions(webview.WebViewOptions{DataPath: filepath.Join(data, "WebView"), WindowOptions: webview.WindowOptions{Title: "Kiddowntiktok", Width: 1280, Height: 850, Center: true}})
	if view == nil {
		message("Kiddowntiktok cần Microsoft Edge WebView2 Runtime.")
		return
	}
	defer view.Destroy()
	view.SetSize(760, 590, webview.HintMin)
	bindings := map[string]any{"snapshot": app.snapshot, "startBatch": app.start, "stopBatch": app.stop, "chooseFolder": func() error {
		return app.chooseFolder(view.Dispatch, func(current string) (string, error) { return pickWindowsFolder(view.Window(), current) })
	},
		"openFolder": app.openFolder, "resumeBatch": app.resume, "groupSetting": app.groupSetting, "themeSetting": app.themeSetting, "retryOne": app.retryOne, "transferSettings": app.transferSettings,
		"library": app.library, "thumbnail": app.thumbnail, "listTrash": app.listTrash, "trashVideo": app.trashVideo, "restoreVideo": app.restoreVideo, "organize": app.organize, "play": app.play, "compatiblePlayback": app.compatiblePlayback,
		"stopPlayback": app.stopPlayback, "playerState": func() map[string]string {
			s := app.snapshot()
			return map[string]string{"status": s.PlayerStatus, "url": s.PlayerURL, "error": s.PlayerError}
		}}
	for name, action := range bindings {
		if err := view.Bind(name, action); err != nil {
			message(err.Error())
			return
		}
	}
	markup := strings.NewReplacer("__STYLE__", stylesheet, "__SCRIPT__", frontend).Replace(page)
	rendered := strings.NewReplacer("__BE_REGULAR__", base64.StdEncoding.EncodeToString(regularFont), "__BE_SEMIBOLD__", base64.StdEncoding.EncodeToString(boldFont)).Replace(markup)
	view.SetHtml(rendered)
	view.Run()
	app.stop()
	app.stopPlayback()
	app.mu.Lock()
	done := app.finished
	app.mu.Unlock()
	if done != nil {
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
}

func message(s string) {
	user := syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW")
	title, _ := syscall.UTF16PtrFromString("Kiddowntiktok")
	body, _ := syscall.UTF16PtrFromString(s)
	user.Call(0, uintptr(unsafe.Pointer(body)), uintptr(unsafe.Pointer(title)), 0x10)
}

func (a *App) snapshot() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.state
	s.Jobs = append([]Job{}, a.state.Jobs...)
	return s
}

func hidden(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return cmd
}

func shellOpen(path string) error {
	shell := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")
	verb, _ := syscall.UTF16PtrFromString("open")
	target, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	result, _, _ := shell.Call(0, uintptr(unsafe.Pointer(verb)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
	if result <= 32 {
		return fmt.Errorf("Windows không mở được đường dẫn này.")
	}
	return nil
}

func (a *App) openFolder() error {
	folder := a.snapshot().Folder
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	return shellOpen(folder)
}
func (a *App) stop() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cancel != nil {
		a.cancel()
	}
}

func (a *App) start(input string) error {
	if len(input) > 1000000 {
		return fmt.Errorf("Danh sách quá dài. Hãy chia thành nhiều lượt.")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Đang có một thao tác.")
	}
	var jobs []Job
	seen := map[string]bool{}
	for _, line := range strings.FieldsFunc(input, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || seen[line] {
			continue
		}
		seen[line] = true
		jobs = append(jobs, Job{Link: line, Status: "waiting"})
	}
	if len(jobs) == 0 {
		return fmt.Errorf("Dán ít nhất một đường dẫn video TikTok.")
	}
	if len(jobs) > 2500 {
		return fmt.Errorf("Mỗi lượt nhận tối đa 2.500 đường dẫn.")
	}
	return a.launchLocked(jobs)
}
func (a *App) launchLocked(jobs []Job) error {
	var indices []int
	for i, job := range jobs {
		if job.Status == "waiting" {
			indices = append(indices, i)
		}
	}
	return a.launchJobsLocked(jobs, indices)
}
func (a *App) launchJobsLocked(jobs []Job, indices []int) error {
	folder := a.state.Folder
	if err := os.MkdirAll(folder, 0755); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.finished = make(chan struct{})
	a.state.Jobs = jobs
	a.state.Notice = ""
	a.state.Warning = ""
	a.state.Running = true
	a.state.Revision++
	a.saveLocked()
	go a.process(ctx, folder, append([]Job(nil), jobs...), indices, a.state.Group, workerCount(a.state.Workers), a.state.DirectOnly, cancel)
	return nil
}
func (a *App) set(index int, job Job) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state.Jobs[index] = job
	if job.Status == "done" {
		a.state.LibraryRevision++
	}
	a.state.Revision++
	a.saveLocked()
}
func tiktokURL(u *url.URL) bool {
	h := strings.ToLower(u.Hostname())
	return u.Scheme == "https" && u.User == nil && u.Port() == "" && (h == "tiktok.com" || strings.HasSuffix(h, ".tiktok.com"))
}
func resolve(ctx context.Context, raw string) (string, string, error) {
	u, err := url.Parse(raw)
	if err != nil || !tiktokURL(u) {
		return "", "", fmt.Errorf("Đường dẫn TikTok HTTPS không hợp lệ.")
	}
	match := idPath.FindStringSubmatch(u.Path)
	if match == nil && (u.Hostname() == "vm.tiktok.com" || u.Hostname() == "vt.tiktok.com" || strings.HasPrefix(u.Path, "/t/")) {
		client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(r *http.Request, prev []*http.Request) error {
			if len(prev) > 6 || !tiktokURL(r.URL) {
				return fmt.Errorf("Chuyển hướng không hợp lệ.")
			}
			if idPath.MatchString(r.URL.Path) {
				return http.ErrUseLastResponse
			}
			return nil
		}}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
		if req == nil {
			return "", "", fmt.Errorf("Đường dẫn rút gọn không hợp lệ.")
		}
		resp, e := client.Do(req)
		if e != nil {
			return "", "", fmt.Errorf("Không mở được link TikTok rút gọn.")
		}
		resp.Body.Close()
		u = resp.Request.URL
		if location, e := resp.Location(); e == nil && tiktokURL(location) {
			u = location
		}
		match = idPath.FindStringSubmatch(u.Path)
	}
	if match == nil {
		return "", "", fmt.Errorf("Hãy dùng link bài đăng video TikTok.")
	}
	u.Host = "www.tiktok.com"
	u.RawQuery = ""
	u.Fragment = ""
	u.RawPath = ""
	u.ForceQuery = false
	return match[1], u.String(), nil
}

func scan(folder string) map[string]string {
	found := map[string]string{}
	filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != folder && strings.EqualFold(d.Name(), trashBox) {
				return filepath.SkipDir
			}
			return nil
		}
		match := fileID.FindStringSubmatch(d.Name())
		if match != nil && isMP4(path) {
			rel, _ := filepath.Rel(folder, path)
			exported := strings.EqualFold(strings.Split(rel, string(os.PathSeparator))[0], exportBox)
			if !exported || found[match[1]] == "" {
				found[match[1]] = path
			}
		}
		return nil
	})
	return found
}
func isMP4(path string) bool {
	f, e := os.Open(path)
	if e != nil {
		return false
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || info.Size() < 1024 {
		return false
	}
	var header [8]byte
	_, e = io.ReadFull(f, header[:])
	return e == nil && string(header[4:]) == "ftyp"
}

func commitFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(target), ".clipdesk-*.part")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = io.Copy(tmp, in)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return moveNoReplace(tmp.Name(), target)
}
func moveNoReplace(source, target string) error {
	from, err := syscall.UTF16PtrFromString(source)
	if err != nil {
		return err
	}
	to, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	move := syscall.NewLazyDLL("kernel32.dll").NewProc("MoveFileW")
	ok, _, callErr := move.Call(uintptr(unsafe.Pointer(from)), uintptr(unsafe.Pointer(to)))
	if ok == 0 {
		return callErr
	}
	return nil
}
