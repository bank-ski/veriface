// Package onnxruntime 提供 ONNX Runtime C API 的 Go 绑定。
//
// 使用绑定前先调用 Init。如需指定共享库路径，请在 Init 前调用 SetSharedLibraryPath。
// 会话、I/O 绑定和张量都需要显式关闭。使用完毕后调用 Shutdown 释放进程级环境。
// 原生库路径和模型须由可信的部署环境提供。
//
// 同一个 Session 支持多个 goroutine 并发调用 Run。Tensor、SessionOptions
// 和其他未明确声明支持并发的句柄须串行使用。
package onnxruntime
