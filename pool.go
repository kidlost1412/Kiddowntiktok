package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
)

func workerCount(n int) int {
	switch n {
	case 1, 2, 5, 10:
		return n
	default:
		return 2
	}
}
func (a *App) transferSettings(workers int, directOnly bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Hãy dừng lượt tải trước khi thay đổi cài đặt.")
	}
	a.state.Workers = workerCount(workers)
	a.state.DirectOnly = directOnly
	a.state.Revision++
	a.saveLocked()
	return nil
}

func (a *App) retryOne(index int) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return fmt.Errorf("Hãy dừng lượt tải trước khi thử lại link này.")
	}
	if index < 0 || index >= len(a.state.Jobs) || a.state.Jobs[index].Status != "error" {
		return fmt.Errorf("Link này không ở trạng thái lỗi.")
	}
	jobs := append([]Job(nil), a.state.Jobs...)
	jobs[index].Status = "waiting"
	jobs[index].Error = ""
	jobs[index].Bytes = 0
	jobs[index].TotalBytes = 0
	return a.launchJobsLocked(jobs, []int{index})
}

func (a *App) progress(index int, written, total int64, source string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	job := &a.state.Jobs[index]
	job.Bytes = written
	job.TotalBytes = total
	job.Source = source
	a.state.Revision++
}

type batchClaim struct {
	done chan struct{}
	path string
	err  error
}

func (a *App) process(ctx context.Context, folder string, jobs []Job, indices []int, grouped bool, workers int, directOnly bool, cancel context.CancelFunc) {
	defer func() {
		cancel()
		a.mu.Lock()
		defer a.mu.Unlock()
		a.cancel = nil
		a.state.Running = false
		a.state.Revision++
		a.saveLocked()
		if a.finished != nil {
			close(a.finished)
			a.finished = nil
		}
	}()
	found := scan(folder)
	directGate, fallbackGate := newGate(workers), newGate(workers)
	client := transferClient()
	defer client.CloseIdleConnections()
	claims := map[string]*batchClaim{}
	var claimsMu sync.Mutex
	queue := make(chan int)
	go func() {
		defer close(queue)
		for _, i := range indices {
			select {
			case <-ctx.Done():
				return
			case queue <- i:
			}
		}
	}()
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Go(func() {
			for index := range queue {
				if ctx.Err() != nil {
					return
				}
				job := jobs[index]
				id, link, err := resolve(ctx, job.Link)
				job.ID = id
				if err != nil {
					if ctx.Err() == nil {
						job.Status = "error"
						job.Error = err.Error()
						a.set(index, job)
					}
					continue
				}
				if path := found[id]; path != "" {
					job.Status = "skipped"
					job.Path = path
					a.set(index, job)
					continue
				}
				claimsMu.Lock()
				claim, exists := claims[id]
				if !exists {
					claim = &batchClaim{done: make(chan struct{})}
					claims[id] = claim
				}
				claimsMu.Unlock()
				if exists {
					select {
					case <-ctx.Done():
						return
					case <-claim.done:
					}
					if claim.err == nil {
						job.Status = "skipped"
						job.Path = claim.path
					} else {
						job.Status = "error"
						job.Error = claim.err.Error()
					}
					a.set(index, job)
					continue
				}

				var path, source string
				for attempt := 0; attempt < 2; attempt++ {
					if err = ctx.Err(); err != nil {
						break
					}
					job.Status = "active"
					job.Error = ""
					job.Bytes, job.TotalBytes = 0, 0
					job.Source = ""
					a.set(index, job)
					path, source, err = a.download(ctx, client, directGate, fallbackGate, folder, id, link, grouped, directOnly, func(n, total int64, via string) { a.progress(index, n, total, via) })
					var retry *transferError
					transient := errors.As(err, &retry)
					if transient && retry.cooldown > 0 {
						a.mu.Lock()
						a.state.Notice = fmt.Sprintf("%s đang giới hạn truy cập. Kiddowntiktok giảm riêng nguồn này về 1 luồng và chờ trước khi thử lại.", source)
						a.state.Revision++
						a.mu.Unlock()
					}
					if !transient || !retry.retry || attempt == 1 || ctx.Err() != nil {
						break
					}
					job.Status = "waiting"
					job.Error = "Đang chờ thử lại."
					a.set(index, job)
					delay := time.NewTimer(2 * time.Second)
					select {
					case <-ctx.Done():
						delay.Stop()
					case <-delay.C:
					}
				}
				claim.path, claim.err = path, err
				close(claim.done)
				latest := a.jobProgress(index)
				job.Bytes, job.TotalBytes = latest.Bytes, latest.TotalBytes
				job.Source = source
				if err == nil {
					job.Status = "done"
					job.Quality = probeQuality(ctx, path)
					job.Path = path
					job.Error = ""
				} else if ctx.Err() != nil {
					job.Status = "cancelled"
					job.Error = ""
				} else {
					job.Status = "error"
					job.Error = err.Error()
				}
				a.set(index, job)
			}
		})
	}
	wg.Wait()
}
func (a *App) jobProgress(index int) Job {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state.Jobs[index]
}

func probeQuality(ctx context.Context, path string) string {
	ffprobe, err := exec.LookPath("ffprobe.exe")
	if err != nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	out, err := hidden(ctx, ffprobe, "-v", "error", "-select_streams", "v:0", "-show_entries", "stream=width,height,codec_name", "-of", "json", path).Output()
	if err != nil {
		return ""
	}
	var probe struct {
		Streams []struct {
			Width, Height int
			Codec         string `json:"codec_name"`
		}
	}
	if json.Unmarshal(out, &probe) != nil || len(probe.Streams) == 0 {
		return ""
	}
	info := probe.Streams[0]
	if info.Width <= 0 || info.Height <= 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d · %s", info.Width, info.Height, info.Codec)
}
