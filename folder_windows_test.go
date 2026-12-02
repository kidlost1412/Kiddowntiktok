package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestFolderPickerLifecycle(t *testing.T) {
	base := t.TempDir()
	first := filepath.Join(base, "ban-dau")
	next := filepath.Join(base, "Video Cà phê")
	for _, dir := range []string{first, next} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	a := &App{data: base, state: State{Folder: first}}
	var pending func()
	dispatch := func(f func()) { pending = f }
	cases := []struct {
		name, path, expected string
		err                  error
		revision             int
	}{
		{"cancel", "", first, nil, 0},
		{"select", next, next, nil, 1},
		{"invalid", filepath.Join(base, "missing"), next, nil, 1},
		{"native error", "", next, fmt.Errorf("Windows picker error"), 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called := false
			if err := a.chooseFolder(dispatch, func(current string) (string, error) { called = true; _ = a.snapshot(); return tc.path, tc.err }); err != nil {
				t.Fatal(err)
			}
			if called || a.snapshot().Busy != "folder" {
				t.Fatal("picker should be scheduled outside the binding and released mutex")
			}
			if err := a.chooseFolder(dispatch, nil); err == nil {
				t.Fatal("concurrent picker accepted")
			}
			pending()
			s := a.snapshot()
			if !called || s.Folder != tc.expected || s.LibraryRevision != tc.revision || s.Busy != "" {
				t.Fatalf("state after picker: %+v", s)
			}
			if (tc.name == "invalid" || tc.err != nil) && s.Warning == "" {
				t.Fatal("missing user-facing error")
			}
		})
	}
	recovered := &App{data: base}
	recovered.restore()
	if recovered.snapshot().Folder != next {
		t.Fatal("selected folder did not survive restart")
	}
}
