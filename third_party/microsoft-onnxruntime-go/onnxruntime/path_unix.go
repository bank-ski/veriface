//go:build !windows

package onnxruntime

// ortPath 将路径转换为 C API 所用的、以 NUL 结尾的 ORTCHAR_T*。
// C 调用返回后，调用方须调用返回的释放函数。
//
// 在 POSIX 平台上，ORTCHAR_T 是 char，路径按 UTF-8 传递。
func ortPath(path string) (cCharPtr, func(), error) {
	if err := rejectNUL(path, "path"); err != nil {
		return nil, func() {}, err
	}
	p, free := cString(path)
	return p, free, nil
}
