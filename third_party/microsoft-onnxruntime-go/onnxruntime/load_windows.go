//go:build windows

package onnxruntime

import (
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func platformLibraryName() string {
	return "onnxruntime.dll"
}

type libHandle = windows.Handle

// loadLibrary 从 Windows 受信的 DLL 搜索目录加载库并解析 OrtGetApiBase。
// 指定库路径时，Windows 也会在该库所在目录查找依赖项。
func loadLibrary(path string) (uintptr, libHandle, error) {
	if err := rejectNUL(path, "shared library path"); err != nil {
		return 0, 0, err
	}
	flags := uintptr(windows.LOAD_LIBRARY_SEARCH_DEFAULT_DIRS)
	if strings.ContainsAny(path, `/\`) || filepath.VolumeName(path) != "" {
		absolute, err := filepath.Abs(path)
		if err != nil {
			return 0, 0, fmt.Errorf("resolve shared library path %q: %w", path, err)
		}
		path = absolute
		flags |= windows.LOAD_LIBRARY_SEARCH_DLL_LOAD_DIR
	}
	handle, err := windows.LoadLibraryEx(path, 0, flags)
	if err != nil {
		return 0, 0, fmt.Errorf("LoadLibraryEx %s: %w", path, err)
	}

	sym, err := windows.GetProcAddress(handle, "OrtGetApiBase")
	if err != nil {
		closeLibrary(handle)
		return 0, 0, fmt.Errorf("GetProcAddress OrtGetApiBase: %w", err)
	}
	return sym, handle, nil
}

func closeLibrary(handle libHandle) {
	if handle != 0 {
		_ = windows.FreeLibrary(handle)
	}
}
