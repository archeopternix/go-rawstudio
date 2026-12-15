package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func systemDark() bool {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer key.Close()
	value, _, err := key.GetIntegerValue("AppsUseLightTheme")
	return err == nil && value == 0
}

func chooseMultiple() ([]string, error) {
	// OPENFILENAMEW uses UTF-16 paths and returns a directory followed by
	// filenames when more than one file is selected.
	type openFilename struct {
		size                        uint32
		owner, instance             uintptr
		filter, customFilter        *uint16
		maxFilter, filterIndex      uint32
		file                        *uint16
		maxFile                     uint32
		fileTitle                   *uint16
		maxTitle                    uint32
		initialDir, title           *uint16
		flags                       uint32
		fileOffset, extensionOffset uint16
		defaultExt                  *uint16
		customData, hook            uintptr
		template                    *uint16
		reserved                    uintptr
		reservedFlags, flagsEx      uint32
	}
	const (
		noChangeDir      = 0x00000008
		allowMultiSelect = 0x00000200
		fileMustExist    = 0x00001000
		explorer         = 0x00080000
	)
	buffer := make([]uint16, 65536)
	title, err := windows.UTF16PtrFromString("Open photos")
	if err != nil {
		return nil, err
	}
	owner, _, _ := windows.NewLazySystemDLL("user32.dll").NewProc("GetActiveWindow").Call()
	dialog := windows.NewLazySystemDLL("comdlg32.dll")
	var request openFilename
	request.size, request.owner = uint32(unsafe.Sizeof(request)), owner
	request.file, request.maxFile, request.title = &buffer[0], uint32(len(buffer)), title
	request.flags = noChangeDir | allowMultiSelect | fileMustExist | explorer
	ok, _, _ := dialog.NewProc("GetOpenFileNameW").Call(uintptr(unsafe.Pointer(&request)))
	runtime.KeepAlive(request)
	if ok == 0 {
		code, _, _ := dialog.NewProc("CommDlgExtendedError").Call()
		if code != 0 {
			return nil, fmt.Errorf("Windows file picker error %#x", code)
		}
		return nil, nil
	}
	var paths []string
	start := 0
	for i, unit := range buffer {
		if unit != 0 {
			continue
		}
		if i == start {
			break
		}
		paths = append(paths, string(utf16.Decode(buffer[start:i])))
		start = i + 1
	}
	if len(paths) < 2 {
		return paths, nil
	}
	dir := paths[0]
	paths = paths[1:]
	for i, name := range paths {
		paths[i] = filepath.Join(dir, name)
	}
	return paths, nil
}
