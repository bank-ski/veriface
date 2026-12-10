package onnxruntime

import (
	"fmt"
	"maps"
	"math"
	"runtime"
	"slices"
	"sync"
	"unsafe"
)

const useModelBytesDirectly = "session.use_ort_model_bytes_directly"

// SessionOptions 保存创建 Session 时使用的配置。
type SessionOptions struct {
	handle        ortSessionOptions
	mu            sync.Mutex
	initializers  []*Tensor
	useModelBytes bool
}

// NewSessionOptions 使用默认值创建会话选项。
func NewSessionOptions() (*SessionOptions, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	var opts ortSessionOptions
	if err := checkStatus(api.createSessionOptions(unsafe.Pointer(&opts))); err != nil {
		return nil, wrapErr("create session options", err)
	}
	return &SessionOptions{handle: opts}, nil
}

// SetIntraOpNumThreads 设置单个算子内部使用的线程数，0 表示采用默认值。
func (o *SessionOptions) SetIntraOpNumThreads(n int) error {
	if n < 0 {
		return fmt.Errorf("ort: set intra op threads: thread count must be non-negative, got %d", n)
	}
	if n > math.MaxInt32 {
		return fmt.Errorf("ort: set intra op threads: %d does not fit in C int", n)
	}
	if err := o.lockUsable("set intra op threads"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("set intra op threads", checkStatus(api.setIntraOpNumThreads(o.handle, int32(n))))
}

// SetInterOpNumThreads 设置并行执行独立算子时的线程数，0 表示采用默认值。
func (o *SessionOptions) SetInterOpNumThreads(n int) error {
	if n < 0 {
		return fmt.Errorf("ort: set inter op threads: thread count must be non-negative, got %d", n)
	}
	if n > math.MaxInt32 {
		return fmt.Errorf("ort: set inter op threads: %d does not fit in C int", n)
	}
	if err := o.lockUsable("set inter op threads"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("set inter op threads", checkStatus(api.setInterOpNumThreads(o.handle, int32(n))))
}

// SetGraphOptimizationLevel 设置计算图优化级别。
func (o *SessionOptions) SetGraphOptimizationLevel(level GraphOptimizationLevel) error {
	if level < GraphOptimizationLevel(math.MinInt32) || level > GraphOptimizationLevel(math.MaxInt32) {
		return fmt.Errorf("ort: set graph optimization level: %d does not fit in C enum", level)
	}
	if err := o.lockUsable("set graph optimization level"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("set graph optimization level",
		checkStatus(api.setSessionGraphOptimizationLevel(o.handle, int32(level))))
}

// AddConfigEntry 设置指定的会话配置键值对。
func (o *SessionOptions) AddConfigEntry(key, value string) error {
	if err := rejectNUL(key, "session config key"); err != nil {
		return err
	}
	if err := rejectNUL(value, "session config value"); err != nil {
		return err
	}
	if err := o.lockUsable("add config entry"); err != nil {
		return err
	}
	defer o.unlock()
	cKey, freeKey := cString(key)
	defer freeKey()
	cVal, freeVal := cString(value)
	defer freeVal()
	if err := checkStatus(api.addSessionConfigEntry(o.handle, cKey, cVal)); err != nil {
		return wrapErr("add config entry", err)
	}
	if key == useModelBytesDirectly {
		o.useModelBytes = value == "1"
	}
	return nil
}

// AppendExecutionProvider 添加执行提供程序。CUDA 和 TensorRT 使用各自的 V2 API，
// 其余提供程序使用通用的字符串键值对 API。
func (o *SessionOptions) AppendExecutionProvider(name string, options map[string]string) error {
	if err := rejectNUL(name, "execution provider name"); err != nil {
		return err
	}
	if err := validateStringMap(options, "execution provider option"); err != nil {
		return err
	}
	if err := o.lockUsable("append execution provider"); err != nil {
		return err
	}
	defer o.unlock()
	switch name {
	case "CUDA", "CUDAExecutionProvider":
		return o.appendCUDA(options)
	case "TensorRT", "TensorrtExecutionProvider":
		return o.appendTensorRT(options)
	default:
		return o.appendGenericProvider(name, options)
	}
}

// Clone 创建会话选项的副本。
func (o *SessionOptions) Clone() (*SessionOptions, error) {
	if err := o.lockUsable("clone session options"); err != nil {
		return nil, err
	}
	defer o.unlock()
	var out ortSessionOptions
	if err := checkStatus(api.cloneSessionOptions(o.handle, unsafe.Pointer(&out))); err != nil {
		return nil, wrapErr("clone session options", err)
	}
	return &SessionOptions{
		handle:        out,
		initializers:  slices.Clone(o.initializers),
		useModelBytes: o.useModelBytes,
	}, nil
}

// DisableMemPattern 关闭内存模式优化。
func (o *SessionOptions) DisableMemPattern() error {
	if err := o.lockUsable("disable mem pattern"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("disable mem pattern", checkStatus(api.disableMemPattern(o.handle)))
}

// EnableMemPattern 开启内存模式优化，默认已开启。
func (o *SessionOptions) EnableMemPattern() error {
	if err := o.lockUsable("enable mem pattern"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("enable mem pattern", checkStatus(api.enableMemPattern(o.handle)))
}

// EnableCpuMemArena 启用 CPU 内存池。
func (o *SessionOptions) EnableCpuMemArena() error {
	if err := o.lockUsable("enable cpu mem arena"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("enable cpu mem arena", checkStatus(api.enableCpuMemArena(o.handle)))
}

// DisableCpuMemArena 停用 CPU 内存池。
func (o *SessionOptions) DisableCpuMemArena() error {
	if err := o.lockUsable("disable cpu mem arena"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("disable cpu mem arena", checkStatus(api.disableCpuMemArena(o.handle)))
}

// EnableProfiling 开启性能分析，并设置分析文件的路径前缀。
func (o *SessionOptions) EnableProfiling(profileFilePrefix string) error {
	if err := o.lockUsable("enable profiling"); err != nil {
		return err
	}
	defer o.unlock()
	cPrefix, freePrefix, err := ortPath(profileFilePrefix)
	if err != nil {
		return err
	}
	defer freePrefix()
	return wrapErr("enable profiling", checkStatus(api.enableProfiling(o.handle, cPrefix)))
}

// DisableProfiling 关闭性能分析。
func (o *SessionOptions) DisableProfiling() error {
	if err := o.lockUsable("disable profiling"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("disable profiling", checkStatus(api.disableProfiling(o.handle)))
}

// AddFreeDimensionOverride 按维度的语义标记固定动态维度的值。
func (o *SessionOptions) AddFreeDimensionOverride(dimDenotation string, dimValue int64) error {
	if err := rejectNUL(dimDenotation, "dimension denotation"); err != nil {
		return err
	}
	if err := o.lockUsable("add free dimension override"); err != nil {
		return err
	}
	defer o.unlock()
	cDim, freeDim := cString(dimDenotation)
	defer freeDim()
	return wrapErr("add free dimension override",
		checkStatus(api.addFreeDimensionOverride(o.handle, cDim, dimValue)))
}

// AddFreeDimensionOverrideByName 按名称固定动态维度的值。
func (o *SessionOptions) AddFreeDimensionOverrideByName(dimName string, dimValue int64) error {
	if err := rejectNUL(dimName, "dimension name"); err != nil {
		return err
	}
	if err := o.lockUsable("add free dimension override by name"); err != nil {
		return err
	}
	defer o.unlock()
	cDim, freeDim := cString(dimName)
	defer freeDim()
	return wrapErr("add free dimension override by name",
		checkStatus(api.addFreeDimensionOverrideByName(o.handle, cDim, dimValue)))
}

// SetExecutionMode 设置顺序或并行执行模式。
func (o *SessionOptions) SetExecutionMode(mode ExecutionMode) error {
	if mode < ExecutionMode(math.MinInt32) || mode > ExecutionMode(math.MaxInt32) {
		return fmt.Errorf("ort: set execution mode: %d does not fit in C enum", mode)
	}
	if err := o.lockUsable("set execution mode"); err != nil {
		return err
	}
	defer o.unlock()
	return wrapErr("set execution mode",
		checkStatus(api.setSessionExecutionMode(o.handle, int32(mode))))
}

// GetExecutionMode 返回当前执行模式，要求 ORT 1.27 或更高版本。
func (o *SessionOptions) GetExecutionMode() (ExecutionMode, error) {
	if err := o.lockUsable("get execution mode"); err != nil {
		return 0, err
	}
	defer o.unlock()
	if apiVersion < 27 {
		return 0, fmt.Errorf("ort: GetExecutionMode requires ORT >= 1.27 (have API version %d)", apiVersion)
	}
	var mode int32
	if err := checkStatus(api.getSessionExecutionMode(o.handle, unsafe.Pointer(&mode))); err != nil {
		return 0, wrapErr("get execution mode", err)
	}
	return ExecutionMode(mode), nil
}

// IsMemPatternEnabled 报告内存模式优化是否开启，要求 ORT 1.27 或更高版本。
func (o *SessionOptions) IsMemPatternEnabled() (bool, error) {
	if err := o.lockUsable("get mem pattern enabled"); err != nil {
		return false, err
	}
	defer o.unlock()
	if apiVersion < 27 {
		return false, fmt.Errorf("ort: IsMemPatternEnabled requires ORT >= 1.27 (have API version %d)", apiVersion)
	}
	var out int32
	if err := checkStatus(api.getMemPatternEnabled(o.handle, unsafe.Pointer(&out))); err != nil {
		return false, wrapErr("get mem pattern enabled", err)
	}
	return out != 0, nil
}

// AddInitializer 用给定张量覆盖模型的初始化值。
// 在这些选项、选项副本或由它们创建的会话仍在使用期间，调用方须保持张量打开。
func (o *SessionOptions) AddInitializer(name string, value *Tensor) error {
	if err := rejectNUL(name, "initializer name"); err != nil {
		return err
	}
	if err := o.lockUsable("add initializer"); err != nil {
		return err
	}
	defer o.unlock()
	if err := value.checkUsable("add initializer"); err != nil {
		return err
	}
	cName, freeName := cString(name)
	defer freeName()
	if err := checkStatus(api.addInitializer(o.handle, cName, value.value)); err != nil {
		return wrapErr("add initializer", err)
	}
	o.initializers = append(o.initializers, value)
	return nil
}

// SetOptimizedModelFilePath 设置优化后模型的保存路径。
func (o *SessionOptions) SetOptimizedModelFilePath(path string) error {
	if err := o.lockUsable("set optimized model path"); err != nil {
		return err
	}
	defer o.unlock()
	cPath, freePath, err := ortPath(path)
	if err != nil {
		return err
	}
	defer freePath()
	return wrapErr("set optimized model path",
		checkStatus(api.setOptimizedModelFilePath(o.handle, cPath)))
}

// RegisterCustomOpsLibrary 加载包含自定义算子的共享库。
func (o *SessionOptions) RegisterCustomOpsLibrary(libraryPath string) error {
	if err := o.lockUsable("register custom ops library"); err != nil {
		return err
	}
	defer o.unlock()
	cPath, freePath, err := ortPath(libraryPath)
	if err != nil {
		return err
	}
	defer freePath()
	return wrapErr("register custom ops library",
		checkStatus(api.registerCustomOpsLibraryV2(o.handle, cPath)))
}

// HasSessionConfigEntry 报告会话配置中是否存在指定键。
func (o *SessionOptions) HasSessionConfigEntry(key string) (bool, error) {
	if err := rejectNUL(key, "session config key"); err != nil {
		return false, err
	}
	if err := o.lockUsable("has session config entry"); err != nil {
		return false, err
	}
	defer o.unlock()
	cKey, freeKey := cString(key)
	defer freeKey()
	var out int32
	if err := checkStatus(api.hasSessionConfigEntry(o.handle, cKey, unsafe.Pointer(&out))); err != nil {
		return false, wrapErr("has session config entry", err)
	}
	return out != 0, nil
}

// GetSessionConfigEntry 返回指定会话配置键的值。
func (o *SessionOptions) GetSessionConfigEntry(key string) (string, error) {
	if err := rejectNUL(key, "session config key"); err != nil {
		return "", err
	}
	if err := o.lockUsable("get session config entry"); err != nil {
		return "", err
	}
	defer o.unlock()
	cKey, freeKey := cString(key)
	defer freeKey()
	var size uintptr
	if err := checkStatus(api.getSessionConfigEntry(o.handle, cKey, nil, unsafe.Pointer(&size))); err != nil {
		return "", wrapErr("get session config entry size", err)
	}
	if size == 0 {
		return "", nil
	}
	if size > uintptr(math.MaxInt) {
		return "", fmt.Errorf("ort: get session config entry: value size %d exceeds addressable range", size)
	}
	buf := make([]byte, size)
	if err := checkStatus(api.getSessionConfigEntry(o.handle, cKey, unsafe.Pointer(unsafe.SliceData(buf)), unsafe.Pointer(&size))); err != nil {
		return "", wrapErr("get session config entry", err)
	}
	runtime.KeepAlive(buf)
	return goString(unsafe.Pointer(unsafe.SliceData(buf))), nil
}

// Close 释放会话选项，可重复调用。
func (o *SessionOptions) Close() error {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.handle != nil {
		api.releaseSessionOptions(o.handle)
		o.handle = nil
		o.initializers = nil
	}
	return nil
}

func (o *SessionOptions) lockUsable(op string) error {
	if o == nil {
		return fmt.Errorf("ort: %s: session options are nil or closed", op)
	}
	o.mu.Lock()
	if o.handle == nil {
		o.mu.Unlock()
		return fmt.Errorf("ort: %s: session options are nil or closed", op)
	}
	return nil
}

func (o *SessionOptions) unlock() {
	o.mu.Unlock()
}

func (o *SessionOptions) appendCUDA(opts map[string]string) error {
	var cudaOpts ortCUDAProviderOptionsV2
	if err := checkStatus(api.createCUDAProviderOptions(unsafe.Pointer(&cudaOpts))); err != nil {
		return wrapErr("create cuda options", err)
	}
	defer api.releaseCUDAProviderOptions(cudaOpts)

	if len(opts) > 0 {
		keys, values, hold := sortedKV(opts)
		defer func() { runtime.KeepAlive(hold) }()
		if err := checkStatus(api.updateCUDAProviderOptions(
			cudaOpts, unsafe.Pointer(unsafe.SliceData(keys)), unsafe.Pointer(unsafe.SliceData(values)), uintptr(len(opts)))); err != nil {
			return wrapErr("update cuda options", err)
		}
	}

	return wrapErr("append cuda provider",
		checkStatus(api.sessionOptionsAppendExecutionProvider_CUDA_V2(o.handle, cudaOpts)))
}

func (o *SessionOptions) appendTensorRT(opts map[string]string) error {
	var trtOpts ortTensorRTProviderOptionsV2
	if err := checkStatus(api.createTensorRTProviderOptions(unsafe.Pointer(&trtOpts))); err != nil {
		return wrapErr("create tensorrt options", err)
	}
	defer api.releaseTensorRTProviderOptions(trtOpts)

	if len(opts) > 0 {
		keys, values, hold := sortedKV(opts)
		defer func() { runtime.KeepAlive(hold) }()
		if err := checkStatus(api.updateTensorRTProviderOptions(
			trtOpts, unsafe.Pointer(unsafe.SliceData(keys)), unsafe.Pointer(unsafe.SliceData(values)), uintptr(len(opts)))); err != nil {
			return wrapErr("update tensorrt options", err)
		}
	}

	return wrapErr("append tensorrt provider",
		checkStatus(api.sessionOptionsAppendExecutionProvider_TensorRT_V2(o.handle, trtOpts)))
}

func (o *SessionOptions) appendGenericProvider(name string, opts map[string]string) error {
	cName, freeName := cString(name)
	defer freeName()

	if len(opts) == 0 {
		return wrapErr("append provider",
			checkStatus(api.sessionOptionsAppendExecutionProvider(o.handle, cName, nil, nil, 0)))
	}

	keys, values, hold := sortedKV(opts)
	defer func() { runtime.KeepAlive(hold) }()
	return wrapErr("append provider",
		checkStatus(api.sessionOptionsAppendExecutionProvider(
			o.handle, cName,
			unsafe.Pointer(unsafe.SliceData(keys)), unsafe.Pointer(unsafe.SliceData(values)), uintptr(len(opts)))))
}

// sortedKV 返回按键排序的 C 字符串指针数组。hold 保持底层数据可达，
// 调用方须在 C 调用返回后执行 runtime.KeepAlive(hold)。
func sortedKV(m map[string]string) (keys, values []cCharPtr, hold [][]byte) {
	sorted := slices.Sorted(maps.Keys(m))

	keys = make([]cCharPtr, len(sorted))
	values = make([]cCharPtr, len(sorted))
	hold = make([][]byte, 0, 2*len(sorted))
	for i, k := range sorted {
		kb := append([]byte(k), 0)
		vb := append([]byte(m[k]), 0)
		hold = append(hold, kb, vb)
		keys[i] = unsafe.Pointer(unsafe.SliceData(kb))
		values[i] = unsafe.Pointer(unsafe.SliceData(vb))
	}
	return keys, values, hold
}

func validateStringMap(values map[string]string, context string) error {
	for key, value := range values {
		if err := rejectNUL(key, context+" key"); err != nil {
			return err
		}
		if err := rejectNUL(value, context+" value"); err != nil {
			return err
		}
	}
	return nil
}
