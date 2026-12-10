//go:build windows

package onnxruntime

import (
	"fmt"
	"syscall"
	"unsafe"
)

// ortPath 将路径转换为 C API 所用的、以 NUL 结尾的 ORTCHAR_T*。
// C 调用返回后，调用方须调用返回的释放函数。
//
// 在 Windows 上，ORTCHAR_T 是 wchar_t，路径使用 UTF-16。
// UTF16PtrFromString 分配的切片不含 Go 指针，ORT 会在调用期间复制路径，
// 因此可以直接传入 Go 内存。
func ortPath(path string) (cCharPtr, func(), error) {
	if err := rejectNUL(path, "path"); err != nil {
		return nil, func() {}, err
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return nil, func() {}, fmt.Errorf("ort: invalid path %q: %w", path, err)
	}
	return unsafe.Pointer(p), func() {}, nil
}
