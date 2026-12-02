package main

import (
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	ole32         = windows.NewLazySystemDLL("ole32.dll")
	shell32       = windows.NewLazySystemDLL("shell32.dll")
	fileOpenClass = windows.GUID{Data1: 0xdc1c5a9c, Data2: 0xe88a, Data3: 0x4dde, Data4: [8]byte{0xa5, 0xa1, 0x60, 0xf8, 0x2a, 0x20, 0xae, 0xf7}}
	fileOpenIID   = windows.GUID{Data1: 0xd57c7288, Data2: 0xd4ad, Data3: 0x4768, Data4: [8]byte{0xbe, 0x02, 0x9d, 0x96, 0x95, 0x32, 0xd9, 0x60}}
	shellItemIID  = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

type shellObject struct{ methods *[21]uintptr }

func (o *shellObject) invoke(index int, args ...uintptr) uint32 {
	result, _, _ := syscall.SyscallN(o.methods[index], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return uint32(result)
}

func checkHR(code uintptr, label string) error {
	if int32(code) >= 0 {
		return nil
	}
	return fmt.Errorf("%s (0x%08X)", label, uint32(code))
}

// pickWindowsFolder runs on the app's STA thread, after the WebView message callback.
func pickWindowsFolder(owner unsafe.Pointer, current string) (string, error) {
	code, _, _ := ole32.NewProc("CoInitializeEx").Call(0, 2)
	if err := checkHR(code, "Không khởi tạo được hộp thoại Windows"); err != nil {
		return "", err
	}
	defer ole32.NewProc("CoUninitialize").Call()
	var dlg *shellObject
	code, _, _ = ole32.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&fileOpenClass)), 0, 1,
		uintptr(unsafe.Pointer(&fileOpenIID)), uintptr(unsafe.Pointer(&dlg)))
	if err := checkHR(code, "Không mở được hộp chọn thư mục"); err != nil {
		return "", err
	}
	if dlg == nil {
		return "", fmt.Errorf("Windows không trả về hộp chọn thư mục.")
	}
	defer dlg.invoke(2) // IUnknown::Release
	const pickFolders = 0x20
	const filesystemOnly = 0x40
	const noChangeDir = 0x8
	const pathMustExist = 0x800
	if err := checkHR(uintptr(dlg.invoke(9, pickFolders|filesystemOnly|noChangeDir|pathMustExist)), "Không cấu hình được hộp chọn thư mục"); err != nil {
		return "", err
	}
	title, _ := windows.UTF16PtrFromString("Chọn thư mục lưu MP4")
	dlg.invoke(17, uintptr(unsafe.Pointer(title))) // SetTitle
	if name, e := windows.UTF16PtrFromString(current); e == nil && current != "" {
		var initial *shellObject
		h, _, _ := shell32.NewProc("SHCreateItemFromParsingName").Call(uintptr(unsafe.Pointer(name)), 0, uintptr(unsafe.Pointer(&shellItemIID)), uintptr(unsafe.Pointer(&initial)))
		if int32(h) >= 0 && initial != nil {
			dlg.invoke(12, uintptr(unsafe.Pointer(initial))) // SetFolder
			initial.invoke(2)
		}
	}
	code = uintptr(dlg.invoke(3, uintptr(owner))) // Show
	if uint32(code) == 0x800704c7 {
		return "", nil
	} // Cancel
	if err := checkHR(code, "Hộp chọn thư mục gặp lỗi"); err != nil {
		return "", err
	}
	var item *shellObject
	if err := checkHR(uintptr(dlg.invoke(20, uintptr(unsafe.Pointer(&item)))), "Không đọc được thư mục đã chọn"); err != nil {
		return "", err
	}
	if item == nil {
		return "", fmt.Errorf("Windows không trả về thư mục đã chọn.")
	}
	defer item.invoke(2)
	var path *uint16
	const filesystemPath = 0x80058000 // SIGDN_FILESYSPATH
	if err := checkHR(uintptr(item.invoke(5, filesystemPath, uintptr(unsafe.Pointer(&path)))), "Không đọc được đường dẫn thư mục"); err != nil {
		return "", err
	}
	if path == nil {
		return "", fmt.Errorf("Đường dẫn trống.")
	}
	defer ole32.NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(path)))
	return windows.UTF16PtrToString(path), nil
}

func (a *App) chooseFolder(dispatch func(func()), pick func(string) (string, error)) error {
	a.mu.Lock()
	if a.state.Running || a.state.Busy != "" {
		a.mu.Unlock()
		return fmt.Errorf("Hãy đợi thao tác đang chạy trước khi đổi thư mục.")
	}
	previous := a.state.Folder
	a.state.Busy = "folder"
	a.state.Warning = ""
	a.state.Notice = ""
	a.state.Revision++
	a.mu.Unlock()

	dispatch(func() {
		folder, err := pick(previous)
		if err == nil && folder != "" {
			if !filepath.IsAbs(folder) {
				err = fmt.Errorf("Đường dẫn thư mục không hợp lệ.")
			} else if info, e := os.Stat(folder); e != nil || !info.IsDir() {
				err = fmt.Errorf("Không truy cập được thư mục đã chọn.")
			}
		}
		a.mu.Lock()
		defer a.mu.Unlock()
		a.state.Busy = ""
		a.state.Revision++
		if err != nil {
			a.state.Warning = err.Error()
			return
		}
		if folder == "" || folder == previous {
			return
		}
		a.state.Folder = folder
		a.state.LibraryRevision++
		a.state.Notice = "Đã đổi thư mục lưu MP4."
		a.saveLocked()
	})
	return nil
}
