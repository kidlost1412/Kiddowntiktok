package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

const trashBox = ".clipdesk-trash"

var trashID = regexp.MustCompile("^clip-[0-9]+$")

type TrashedVideo struct {
	ID       string    `json:"id"`
	Original string    `json:"original"`
	Name     string    `json:"name"`
	Removed  time.Time `json:"removed"`
	Size     int64     `json:"size"`
}

func trashedPath(relative string) bool {
	for _, component := range strings.FieldsFunc(relative, func(r rune) bool { return r == '\\' || r == '/' }) {
		if strings.EqualFold(component, trashBox) {
			return true
		}
	}
	return false
}
func trashEntry(box, id string) (TrashedVideo, string, error) {
	if !trashID.MatchString(id) {
		return TrashedVideo{}, "", fmt.Errorf("Mục thùng rác không hợp lệ.")
	}
	dir := filepath.Join(box, id)
	real, e := filepath.EvalSymlinks(dir)
	if e != nil || !strings.EqualFold(real, dir) {
		return TrashedVideo{}, "", fmt.Errorf("Không tìm thấy mục trong thùng rác.")
	}
	raw, e := os.ReadFile(filepath.Join(dir, "entry.json"))
	if e != nil {
		return TrashedVideo{}, "", e
	}
	var entry TrashedVideo
	if json.Unmarshal(raw, &entry) != nil || entry.ID != id || !filepath.IsLocal(entry.Original) || trashedPath(entry.Original) || !strings.EqualFold(filepath.Ext(entry.Original), ".mp4") {
		return TrashedVideo{}, "", fmt.Errorf("Thông tin khôi phục không hợp lệ.")
	}
	stored := filepath.Join(dir, "video.mp4")
	st, e := os.Lstat(stored)
	if e != nil || !st.Mode().IsRegular() {
		return TrashedVideo{}, "", fmt.Errorf("Không tìm thấy file MP4 trong thùng rác.")
	}
	entry.Name = filepath.Base(entry.Original)
	entry.Size = st.Size()
	return entry, stored, nil
}

func (a *App) listTrash() []TrashedVideo {
	root := a.snapshot().Folder
	list := []TrashedVideo{}
	real, e := filepath.EvalSymlinks(root)
	if e != nil {
		return list
	}
	box := filepath.Join(real, trashBox)
	if resolved, e := filepath.EvalSymlinks(box); e != nil || !strings.EqualFold(resolved, box) {
		return list
	}
	entries, _ := os.ReadDir(box)
	for _, candidate := range entries {
		if entry, _, e := trashEntry(box, candidate.Name()); e == nil {
			list = append(list, entry)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Removed.After(list[j].Removed) })
	return list
}

func (a *App) trashVideo(path string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return "", fmt.Errorf("Hãy đợi thao tác đang chạy trước khi xóa video.")
	}
	root, e := filepath.EvalSymlinks(a.state.Folder)
	if e != nil {
		return "", e
	}
	source, valid := withinRoot(root, path)
	if !valid {
		return "", fmt.Errorf("Không tìm thấy MP4 trong thư viện.")
	}
	rel, e := filepath.Rel(root, source)
	if e != nil || !filepath.IsLocal(rel) || trashedPath(rel) {
		return "", fmt.Errorf("Đường dẫn video không hợp lệ.")
	}
	st, e := os.Lstat(source)
	if e != nil || !st.Mode().IsRegular() {
		return "", fmt.Errorf("Không tìm thấy file video.")
	}
	box, e := childFolder(root, trashBox)
	if e != nil {
		return "", e
	}
	dir, e := os.MkdirTemp(box, "clip-")
	if e != nil {
		return "", e
	}
	id := filepath.Base(dir)
	entry := TrashedVideo{ID: id, Original: rel, Name: st.Name(), Removed: time.Now(), Size: st.Size()}
	raw, e := json.Marshal(entry)
	meta := filepath.Join(dir, "entry.json")
	if e == nil {
		e = os.WriteFile(meta, raw, 0600)
	}
	if e == nil {
		e = moveNoReplace(source, filepath.Join(dir, "video.mp4"))
	}
	if e != nil {
		os.Remove(meta)
		os.Remove(dir)
		return "", e
	}
	for i, job := range a.state.Jobs {
		if strings.EqualFold(job.Path, source) || strings.EqualFold(job.Path, path) {
			a.state.Jobs[i].Path = ""
		}
	}
	a.state.LibraryRevision++
	a.state.Revision++
	a.saveLocked()
	return id, nil
}

func (a *App) restoreVideo(id string) (string, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.Running || a.state.Busy != "" {
		return "", fmt.Errorf("Hãy đợi thao tác đang chạy trước khi khôi phục.")
	}
	root, e := filepath.EvalSymlinks(a.state.Folder)
	if e != nil {
		return "", e
	}
	box, e := childFolder(root, trashBox)
	if e != nil {
		return "", e
	}
	entry, source, e := trashEntry(box, id)
	if e != nil {
		return "", e
	}
	dir := root
	components := strings.Split(filepath.Dir(entry.Original), string(os.PathSeparator))
	for _, component := range components {
		if component == "." {
			continue
		}
		dir, e = childFolder(dir, component)
		if e != nil {
			return "", e
		}
	}
	base, ext := strings.TrimSuffix(entry.Name, filepath.Ext(entry.Name)), filepath.Ext(entry.Name)
	dest := filepath.Join(dir, entry.Name)
	for i := 2; ; i++ {
		if _, e = os.Lstat(dest); os.IsNotExist(e) {
			break
		} else if e != nil {
			return "", e
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s_%d%s", base, i, ext))
	}
	if e = moveNoReplace(source, dest); e != nil {
		return "", e
	}
	metaDir := filepath.Dir(source)
	os.Remove(filepath.Join(metaDir, "entry.json"))
	os.Remove(metaDir)
	if match := fileID.FindStringSubmatch(entry.Name); match != nil {
		for i, job := range a.state.Jobs {
			if job.ID == match[1] && (job.Status == "done" || job.Status == "skipped") && job.Path == "" {
				a.state.Jobs[i].Path = dest
			}
		}
	}
	a.state.LibraryRevision++
	a.state.Revision++
	a.saveLocked()
	return dest, nil
}
