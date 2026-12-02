package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const lookupURL = "https://www.tikwm.com/api/"

var errNoMP4 = errors.New("Nguồn tải không trả về MP4 cho link này.")

type transferError struct {
	message  string
	retry    bool
	cooldown time.Duration
}

func (e *transferError) Error() string { return e.message }
func httpFailure(resp *http.Response) error {
	switch {
	case resp.StatusCode == 429:
		delay := 20 * time.Second
		value := resp.Header.Get("Retry-After")
		if seconds, e := strconv.Atoi(value); e == nil && seconds > 20 {
			if seconds > 86400 {
				seconds = 86400
			}
			delay = time.Duration(seconds) * time.Second
		} else if until, e := http.ParseTime(value); e == nil && time.Until(until) > delay {
			delay = time.Until(until)
		}
		return &transferError{"Nguồn đang giới hạn lượt tải.", delay <= 3*time.Minute, delay}
	case resp.StatusCode >= 500:
		return &transferError{fmt.Sprintf("Máy chủ tải tạm lỗi (HTTP %d).", resp.StatusCode), true, 0}
	default:
		return fmt.Errorf("Máy chủ từ chối yêu cầu (HTTP %d).", resp.StatusCode)
	}
}

type batchGate struct {
	mu                   sync.Mutex
	limit, active        int
	nextLookup, cooldown time.Time
	changed              chan struct{}
}

func newGate(limit int) *batchGate { return &batchGate{limit: limit, changed: make(chan struct{})} }
func (g *batchGate) signal() {
	close(g.changed)
	g.changed = make(chan struct{})
}
func (g *batchGate) take(ctx context.Context) error {
	for {
		g.mu.Lock()
		if ctx.Err() != nil {
			g.mu.Unlock()
			return ctx.Err()
		}
		delay := time.Until(g.cooldown)
		if delay > 3*time.Minute {
			g.mu.Unlock()
			return fmt.Errorf("Nguồn tải yêu cầu chờ lâu hơn. Hãy thử lại sau.")
		}
		if g.active < g.limit && delay <= 0 {
			g.active++
			g.mu.Unlock()
			return nil
		}
		wake := g.changed
		g.mu.Unlock()
		var wait <-chan time.Time
		var timer *time.Timer
		if delay > 0 {
			timer = time.NewTimer(delay)
			wait = timer.C
		}
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return ctx.Err()
		case <-wake:
		case <-wait:
		}
		if timer != nil {
			timer.Stop()
		}
	}
}
func (g *batchGate) release() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.active--
	g.signal()
}
func (g *batchGate) limitRate(cooldown time.Duration) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.limit = 1
	until := time.Now().Add(cooldown)
	if until.After(g.cooldown) {
		g.cooldown = until
	}
	g.signal()
}
func (g *batchGate) lookup(ctx context.Context) error {
	for {
		g.mu.Lock()
		if ctx.Err() != nil {
			g.mu.Unlock()
			return ctx.Err()
		}
		timeLimit := g.nextLookup
		if g.cooldown.After(timeLimit) {
			timeLimit = g.cooldown
		}
		delay := time.Until(timeLimit)
		failure := delay > 3*time.Minute
		if delay <= 0 {
			g.nextLookup = time.Now().Add(1100 * time.Millisecond)
			g.mu.Unlock()
			return nil
		}
		wake := g.changed
		g.mu.Unlock()
		if failure {
			return fmt.Errorf("TikWM yêu cầu chờ lâu hơn. Hãy thử lại sau.")
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

type mediaData struct {
	Variants []variant `json:"-"`
	ID       string    `json:"id"`
	Created  int64     `json:"create_time"`
	HD       string    `json:"hdplay"`
	SD       string    `json:"play"`
	HDSize   int64     `json:"hd_size"`
	SDSize   int64     `json:"size"`
	Author   struct {
		Username string `json:"unique_id"`
	} `json:"author"`
}
type mediaResponse struct {
	Code    int       `json:"code"`
	Message string    `json:"msg"`
	Data    mediaData `json:"data"`
}

func fetchMedia(ctx context.Context, client *http.Client, link, id string) (mediaData, error) {
	form := url.Values{"url": {link}, "hd": {"1"}}
	ctx, cancel := context.WithTimeout(ctx, 35*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, lookupURL, strings.NewReader(form.Encode()))
	if err != nil {
		return mediaData{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "Kiddowntiktok/2.1")
	resp, err := client.Do(req)
	if err != nil {
		return mediaData{}, &transferError{"Không kết nối được TikWM. Kiểm tra mạng rồi thử lại.", true, 0}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return mediaData{}, httpFailure(resp)
	}
	var result mediaResponse
	if err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return mediaData{}, &transferError{"TikWM trả phản hồi không hợp lệ.", true, 0}
	}
	msg := strings.ToLower(result.Message)
	if result.Code != 0 && (strings.Contains(msg, "limit") || strings.Contains(msg, "frequency") || strings.Contains(msg, "too many") || strings.Contains(msg, "per second") || strings.Contains(msg, "too fast")) {
		return mediaData{}, &transferError{"TikWM đang giới hạn lượt tải.", true, 20 * time.Second}
	}
	if result.Code != 0 || result.Data.ID != id || (result.Data.HD == "" && result.Data.SD == "") {
		return mediaData{}, errNoMP4
	}
	return result.Data, nil
}

func trustedMediaURL(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range []string{"tikwm.com", "tiktokcdn.com", "tiktokcdn-us.com", "tiktokv.com", "byteoversea.com", "ibytedtos.com", "bytecdn.cn", "tiktok.com", "muscdn.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}
func transferClient() *http.Client {
	return &http.Client{CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 5 || !trustedMediaURL(req.URL) {
			return fmt.Errorf("Địa chỉ chuyển hướng tải không hợp lệ.")
		}
		return nil
	}}
}

func runProvider(ctx context.Context, gate *batchGate, run func() (string, error)) (string, error) {
	if err := gate.take(ctx); err != nil {
		return "", err
	}
	defer gate.release()
	path, err := run()
	var failure *transferError
	if errors.As(err, &failure) && failure.cooldown > 0 {
		gate.limitRate(failure.cooldown)
	}
	return path, err
}
func (a *App) download(ctx context.Context, client *http.Client, directGate, fallbackGate *batchGate, folder, id, link string, grouped, directOnly bool, progress func(int64, int64, string)) (string, string, error) {
	path, err := runProvider(ctx, directGate, func() (string, error) {
		direct, err := directMedia(ctx, client, link, id)
		if err != nil {
			return "", err
		}
		return a.saveVideo(ctx, client, direct, folder, id, link, grouped, "TikTok", progress)
	})
	if err == nil {
		return path, "TikTok", nil
	}
	var limited *transferError
	if ctx.Err() != nil || directOnly || (errors.As(err, &limited) && limited.cooldown > 0) {
		if directOnly && errors.Is(err, errNoMP4) {
			err = fmt.Errorf("Trang TikTok không cung cấp MP4 cho link này.")
		}
		return "", "TikTok", err
	}
	path, err = runProvider(ctx, fallbackGate, func() (string, error) {
		if err := fallbackGate.lookup(ctx); err != nil {
			return "", err
		}
		data, err := fetchMedia(ctx, client, link, id)
		if err != nil {
			return "", err
		}
		return a.saveVideo(ctx, client, data, folder, id, link, grouped, "TikWM", progress)
	})
	return path, "TikWM", err
}

func (a *App) saveVideo(ctx context.Context, client *http.Client, data mediaData, folder, id, link string, grouped bool, source string, notify func(int64, int64, string)) (string, error) {
	var err error
	progress := func(done, total int64) { notify(done, total, source) }
	user := data.Author.Username
	if user == "" {
		if u, e := url.Parse(link); e == nil {
			user = strings.Split(strings.TrimPrefix(u.Path, "/@"), "/")[0]
		}
	}
	date := time.Unix(data.Created, 0).UTC().Format("2006-01-02")
	if data.Created <= 0 {
		date = "1970-01-01"
	}
	if creatorFor(user+"_"+date+"_"+id+"_hd.mp4") == "" {
		user = "tiktok"
	}
	dir := folder
	if grouped {
		dir, err = creatorDir(folder, user)
		if err != nil {
			return "", err
		}
	}
	candidate := data.Variants
	if len(candidate) == 0 {
		candidate = []variant{{Raw: data.HD, Label: "hd", Size: data.HDSize}, {Raw: data.SD, Label: "sd", Size: data.SDSize}}
	}
	err = errNoMP4
	for _, variant := range candidate {
		if variant.Raw == "" {
			continue
		}
		u, e := url.Parse(variant.Raw)
		if e != nil {
			continue
		}
		if !u.IsAbs() {
			base, _ := url.Parse(lookupURL)
			if source == "TikTok" {
				base, _ = url.Parse(link)
			}
			u = base.ResolveReference(u)
		}
		if !trustedMediaURL(u) {
			continue
		}
		dest := filepath.Join(dir, fmt.Sprintf("%s_%s_%s_%s.mp4", user, date, id, variant.Label))
		path, e := streamVideo(ctx, client, u.String(), dest, variant.Size, source, progress)
		if e == nil {
			return path, nil
		}
		err = e
		var retry *transferError
		if ctx.Err() != nil || errors.As(e, &retry) {
			break
		}
	}
	return "", err
}

func streamVideo(ctx context.Context, client *http.Client, remote, dest string, size int64, source string, notify func(int64, int64)) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, remote, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0")
	if source == "TikTok" {
		req.Header.Set("Referer", "https://www.tiktok.com/")
	} else {
		req.Header.Set("Referer", "https://www.tikwm.com/")
	}
	res, err := client.Do(req)
	if err != nil {
		return "", &transferError{"Mất kết nối tới máy chủ video.", true, 0}
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", httpFailure(res)
	}
	total := res.ContentLength
	if total <= 0 {
		total = size
	}
	tmp, err := os.CreateTemp(filepath.Dir(dest), ".clipdesk-*.part")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	meter := &progressWriter{file: tmp, total: total, notify: notify}
	written, copyErr := io.Copy(meter, res.Body)
	closeErr := tmp.Close()
	if copyErr != nil {
		if meter.writeError != nil {
			return "", meter.writeError
		}
		return "", &transferError{"Kết nối bị ngắt khi đang tải MP4.", true, 0}
	}
	if closeErr != nil {
		return "", closeErr
	}
	if res.ContentLength > 0 && written != res.ContentLength {
		return "", &transferError{"Video nhận về chưa đầy đủ.", true, 0}
	}
	if !isMP4(tmp.Name()) {
		return "", errNoMP4
	}
	if err = moveNoReplace(tmp.Name(), dest); err != nil {
		if isMP4(dest) {
			return dest, nil
		}
		return "", err
	}
	notify(written, written)
	return dest, nil
}

type progressWriter struct {
	file        io.Writer
	total, done int64
	last        time.Time
	notify      func(int64, int64)
	writeError  error
}

func (w *progressWriter) Write(p []byte) (int, error) {
	n, err := w.file.Write(p)
	if err != nil {
		w.writeError = err
	}
	w.done += int64(n)
	if time.Since(w.last) >= 300*time.Millisecond {
		w.notify(w.done, w.total)
		w.last = time.Now()
	}
	return n, err
}
