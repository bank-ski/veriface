package onnxruntime

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"unsafe"
)

var (
	mu           sync.RWMutex
	libPath      string
	libModule    libHandle
	initialized  atomic.Bool
	shutdown     atomic.Bool
	apiVersion   int
	ortLibVerStr string
	env          ortEnv
	cpuMemInfo   ortMemoryInfo
	sessionCount atomic.Int64
)

// SetSharedLibraryPath 设置 ONNX Runtime 共享库路径。
// 须在 Init 前调用，Init 成功后设置将被忽略。
func SetSharedLibraryPath(path string) {
	mu.Lock()
	defer mu.Unlock()
	if !initialized.Load() {
		libPath = path
	}
}

// Init 初始化 ONNX Runtime 环境并在加载模型前关闭平台遥测。
// 初始化失败时可重试，成功后可重复调用。
func Init() error {
	mu.Lock()
	defer mu.Unlock()

	if shutdown.Load() {
		return errShutdown
	}
	if initialized.Load() {
		return nil
	}

	path := resolveLibPath()
	fn, handle, err := loadLibrary(path)
	if err != nil {
		return wrapErr("load library", err)
	}

	// 初始化失败时卸载共享库。仅在 initialized 为 true 后，其他调用才可使用 API 表。
	defer func() {
		if !initialized.Load() {
			api = ortAPI{}
			closeLibrary(handle)
		}
	}()
	resolved, version, libVersion, err := resolveAPI(fn)
	if err != nil {
		return wrapErr("init api", err)
	}
	api = resolved

	cLogID, freeLogID := cString("onnxruntime-go")
	defer freeLogID()

	var nativeEnv ortEnv
	if err := checkStatus(api.createEnv(ortLoggingLevelWarning, cLogID, unsafe.Pointer(&nativeEnv))); err != nil {
		return wrapErr("create env", err)
	}
	defer func() {
		if !initialized.Load() {
			api.releaseEnv(nativeEnv)
		}
	}()
	if err := checkStatus(api.disableTelemetryEvents(nativeEnv)); err != nil {
		return wrapErr("disable telemetry", err)
	}

	var memInfo ortMemoryInfo
	if err := checkStatus(api.createCpuMemoryInfo(ortDeviceAllocator, ortMemTypeDefault, unsafe.Pointer(&memInfo))); err != nil {
		return wrapErr("create cpu memory info", err)
	}

	apiVersion = version
	ortLibVerStr = libVersion
	env = nativeEnv
	cpuMemInfo = memInfo
	libModule = handle
	initialized.Store(true)
	return nil
}

// GetVersion 返回 ORT 共享库的版本字符串，例如 "1.27.0"。
// 须在 Init 成功后调用。
func GetVersion() (string, error) {
	mu.RLock()
	defer mu.RUnlock()
	if !initialized.Load() {
		return "", errNotInitialized
	}
	return ortLibVerStr, nil
}

// APIVersion 返回 Init 时协商出的 ORT API 版本。
func APIVersion() int {
	mu.RLock()
	defer mu.RUnlock()
	return apiVersion
}

// IsInitialized 报告 Init 是否已成功完成。
func IsInitialized() bool {
	mu.RLock()
	defer mu.RUnlock()
	return initialized.Load()
}

// Shutdown 释放 ONNX Runtime 环境。仍有未关闭或被 I/O 绑定持有的会话时返回错误。
// Shutdown 成功后无法再次调用 Init。共享库继续保留，供仍可独立关闭的句柄释放资源。
func Shutdown() error {
	mu.Lock()
	defer mu.Unlock()

	if shutdown.Load() {
		return nil
	}
	if !initialized.Load() {
		shutdown.Store(true)
		return nil
	}

	if n := sessionCount.Load(); n > 0 {
		return fmt.Errorf("ort: cannot shut down: %d session(s) still open", n)
	}

	shutdown.Store(true)
	initialized.Store(false)
	api.releaseMemoryInfo(cpuMemInfo)
	cpuMemInfo = nil
	api.releaseEnv(env)
	env = nil
	return nil
}

// EnableTelemetry 开启平台遥测。
func EnableTelemetry() error {
	mu.Lock()
	defer mu.Unlock()
	if !initialized.Load() {
		return errNotInitialized
	}
	return wrapErr("enable telemetry", checkStatus(api.enableTelemetryEvents(env)))
}

// DisableTelemetry 关闭平台遥测。
func DisableTelemetry() error {
	mu.Lock()
	defer mu.Unlock()
	if !initialized.Load() {
		return errNotInitialized
	}
	return wrapErr("disable telemetry", checkStatus(api.disableTelemetryEvents(env)))
}

// AvailableProviders 返回已加载 ORT 共享库中的可用执行提供程序。
func AvailableProviders() ([]string, error) {
	mu.Lock()
	if !initialized.Load() {
		mu.Unlock()
		return nil, errNotInitialized
	}
	mu.Unlock()

	var cProviders cCharPtrPtr
	var count int32
	if err := checkStatus(api.getAvailableProviders(unsafe.Pointer(&cProviders), unsafe.Pointer(&count))); err != nil {
		return nil, wrapErr("get available providers", err)
	}
	defer freeProviders(cProviders, count)

	if count < 0 || uint64(count) > uint64(math.MaxInt)/uint64(unsafe.Sizeof("")) {
		return nil, fmt.Errorf("ort: get available providers: count %d exceeds addressable range", int(count))
	}
	n := int(count)
	if n > 0 && cProviders == nil {
		return nil, fmt.Errorf("ort: get available providers: ORT returned nil providers for count %d", n)
	}
	providers := make([]string, n)
	ptrs := unsafe.Slice((*cCharPtr)(unsafe.Pointer(cProviders)), n)
	for i := range n {
		providers[i] = goString(ptrs[i])
	}
	return providers, nil
}

func resolveLibPath() string {
	if libPath != "" {
		return resolveDir(libPath)
	}
	if envPath := os.Getenv("ORT_LIB_PATH"); envPath != "" {
		return resolveDir(envPath)
	}
	return platformLibraryName()
}

func resolveDir(path string) string {
	info, err := os.Stat(path)
	if err == nil && info.IsDir() {
		return filepath.Join(path, platformLibraryName())
	}
	return path
}

func checkInit() error {
	if !initialized.Load() {
		if shutdown.Load() {
			return errShutdown
		}
		return errNotInitialized
	}
	return nil
}

// lockRuntime 在调用方使用共享环境和 CPU 内存信息期间保护这些资源。
func lockRuntime() error {
	mu.RLock()
	if err := checkInit(); err != nil {
		mu.RUnlock()
		return err
	}
	return nil
}
