//go:build !windows

package onnxruntime

import (
	"fmt"
	"runtime"

	"github.com/ebitengine/purego"
)

func platformLibraryName() string {
	if runtime.GOOS == "darwin" {
		return "libonnxruntime.dylib"
	}
	return "libonnxruntime.so"
}

// libHandle 表示已加载共享库的平台句柄。
type libHandle uintptr

// loadLibrary 从指定路径加载共享库并解析 OrtGetApiBase。
// 加载成功后，句柄由调用方持有，卸载时须调用 closeLibrary。
func loadLibrary(path string) (uintptr, libHandle, error) {
	if err := rejectNUL(path, "shared library path"); err != nil {
		return 0, 0, err
	}
	handle, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return 0, 0, fmt.Errorf("dlopen %s: %w", path, err)
	}
	sym, err := purego.Dlsym(handle, "OrtGetApiBase")
	if err != nil {
		_ = purego.Dlclose(handle)
		return 0, 0, fmt.Errorf("dlsym OrtGetApiBase: %s: %w", path, err)
	}
	return sym, libHandle(handle), nil
}

// closeLibrary 卸载 loadLibrary 加载的共享库。
func closeLibrary(h libHandle) {
	if h != 0 {
		_ = purego.Dlclose(uintptr(h))
	}
}
