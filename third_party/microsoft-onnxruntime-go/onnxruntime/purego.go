package onnxruntime

// purego 后端通过 purego 直接调用 ONNX Runtime C API，无需 CGO。
//
// 绑定从共享库查找 OrtGetApiBase，再通过 GetApi(version) 取得 OrtApi 函数指针表。
// OrtApi 只追加新字段以保持 ABI 稳定，字段序号与 onnxruntime_c_api.h 中的声明顺序一致。
//
// apiBindings 声明使用的槽位、最低 API 版本及对应 Go 函数。
// TestAPIBindingsMatchHeader 直接从版本固定的 C 头文件校验槽位。
//
// Ort 句柄使用不同的不透明指针类型。数据指针和输出参数使用
// unsafe.Pointer。C int 与 enum 使用 int32，C size_t 使用 uintptr。

import (
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
)

// ── 不透明句柄类型 ──────────────────────────────────────────────
// 每个 ORT 句柄使用独立的指针类型，底层结构仅作为类型标记。
// 编译器据此拒绝把 session 传给需要 env 的调用、把 status 传给需要
// value 的调用。

type (
	cStatus                    struct{}
	cEnv                       struct{}
	cMemoryInfo                struct{}
	cSession                   struct{}
	cSessionOptions            struct{}
	cTypeInfo                  struct{}
	cTensorTypeAndShapeInfo    struct{}
	cValue                     struct{}
	cAllocator                 struct{}
	cRunOptions                struct{}
	cModelMetadata             struct{}
	cIoBinding                 struct{}
	cCUDAProviderOptionsV2     struct{}
	cTensorRTProviderOptionsV2 struct{}
)

type (
	ortStatus                    = *cStatus
	ortEnv                       = *cEnv
	ortMemoryInfo                = *cMemoryInfo
	ortSession                   = *cSession
	ortSessionOptions            = *cSessionOptions
	ortTypeInfo                  = *cTypeInfo
	ortTensorTypeAndShapeInfo    = *cTensorTypeAndShapeInfo
	ortValue                     = *cValue
	ortAllocator                 = *cAllocator
	ortRunOptions                = *cRunOptions
	ortModelMetadata             = *cModelMetadata
	ortIoBinding                 = *cIoBinding
	ortCUDAProviderOptionsV2     = *cCUDAProviderOptionsV2
	ortTensorRTProviderOptionsV2 = *cTensorRTProviderOptionsV2
)

// 数据指针对应 C 的 char*、char**、int64_t* 和 void*。
type (
	cCharPtr    = unsafe.Pointer
	cCharPtrPtr = unsafe.Pointer
	cInt64Ptr   = unsafe.Pointer
	cVoidPtr    = unsafe.Pointer
)

// ── ONNX Runtime C API 常量 ────────────────────────────────────

const (
	ortAPIVersionMax = 32
	ortAPIVersionMin = 17
)

// OrtAllocatorType / OrtMemType 枚举值。
const (
	ortDeviceAllocator = 0
	ortArenaAllocator  = 1
	ortMemTypeDefault  = 0
	ortMemoryDeviceCPU = 0
)

const ortLoggingLevelWarning = 2

// ONNXType 的枚举值与 C API 一致。
const (
	onnxTypeUnknown      = 0
	onnxTypeTensor       = 1
	onnxTypeSequence     = 2
	onnxTypeMap          = 3
	onnxTypeOpaque       = 4
	onnxTypeSparseTensor = 5
	onnxTypeOptional     = 6
)

// ── OrtApi 绑定 ────────────────────────────────────────────────

// ortAPI 承载从 OrtApi 函数指针表解析出的全部 Go 函数。
type ortAPI struct {
	// 错误处理
	getErrorCode    func(ortStatus) int32
	getErrorMessage func(ortStatus) cCharPtr
	releaseStatus   func(ortStatus)

	// 运行环境
	createEnv              func(int32, cCharPtr, unsafe.Pointer) ortStatus
	enableTelemetryEvents  func(ortEnv) ortStatus
	disableTelemetryEvents func(ortEnv) ortStatus
	releaseEnv             func(ortEnv)

	// 会话
	createSession          func(ortEnv, cCharPtr, ortSessionOptions, unsafe.Pointer) ortStatus
	createSessionFromArray func(ortEnv, cVoidPtr, uintptr, ortSessionOptions, unsafe.Pointer) ortStatus
	run                    func(ortSession, ortRunOptions, cCharPtrPtr, unsafe.Pointer, uintptr, cCharPtrPtr, uintptr, unsafe.Pointer) ortStatus
	releaseSession         func(ortSession)

	// 会话选项
	createSessionOptions                  func(unsafe.Pointer) ortStatus
	setOptimizedModelFilePath             func(ortSessionOptions, cCharPtr) ortStatus
	cloneSessionOptions                   func(ortSessionOptions, unsafe.Pointer) ortStatus
	setSessionExecutionMode               func(ortSessionOptions, int32) ortStatus
	enableProfiling                       func(ortSessionOptions, cCharPtr) ortStatus
	disableProfiling                      func(ortSessionOptions) ortStatus
	enableMemPattern                      func(ortSessionOptions) ortStatus
	disableMemPattern                     func(ortSessionOptions) ortStatus
	enableCpuMemArena                     func(ortSessionOptions) ortStatus
	disableCpuMemArena                    func(ortSessionOptions) ortStatus
	setSessionGraphOptimizationLevel      func(ortSessionOptions, int32) ortStatus
	setIntraOpNumThreads                  func(ortSessionOptions, int32) ortStatus
	setInterOpNumThreads                  func(ortSessionOptions, int32) ortStatus
	addSessionConfigEntry                 func(ortSessionOptions, cCharPtr, cCharPtr) ortStatus
	addInitializer                        func(ortSessionOptions, cCharPtr, ortValue) ortStatus
	addFreeDimensionOverride              func(ortSessionOptions, cCharPtr, int64) ortStatus
	addFreeDimensionOverrideByName        func(ortSessionOptions, cCharPtr, int64) ortStatus
	sessionOptionsAppendExecutionProvider func(ortSessionOptions, cCharPtr, cCharPtrPtr, cCharPtrPtr, uintptr) ortStatus
	hasSessionConfigEntry                 func(ortSessionOptions, cCharPtr, unsafe.Pointer) ortStatus
	getSessionConfigEntry                 func(ortSessionOptions, cCharPtr, cCharPtr, unsafe.Pointer) ortStatus
	getMemPatternEnabled                  func(ortSessionOptions, unsafe.Pointer) ortStatus
	getSessionExecutionMode               func(ortSessionOptions, unsafe.Pointer) ortStatus
	releaseSessionOptions                 func(ortSessionOptions)

	// 会话输入、输出及元数据
	sessionGetInputCount     func(ortSession, unsafe.Pointer) ortStatus
	sessionGetOutputCount    func(ortSession, unsafe.Pointer) ortStatus
	sessionGetInputTypeInfo  func(ortSession, uintptr, unsafe.Pointer) ortStatus
	sessionGetOutputTypeInfo func(ortSession, uintptr, unsafe.Pointer) ortStatus
	sessionGetInputName      func(ortSession, uintptr, ortAllocator, unsafe.Pointer) ortStatus
	sessionGetOutputName     func(ortSession, uintptr, ortAllocator, unsafe.Pointer) ortStatus
	sessionEndProfiling      func(ortSession, ortAllocator, unsafe.Pointer) ortStatus
	sessionGetModelMetadata  func(ortSession, unsafe.Pointer) ortStatus

	// 推理选项
	createRunOptions                  func(unsafe.Pointer) ortStatus
	runOptionsSetRunLogVerbosityLevel func(ortRunOptions, int32) ortStatus
	runOptionsSetRunLogSeverityLevel  func(ortRunOptions, int32) ortStatus
	runOptionsSetRunTag               func(ortRunOptions, cCharPtr) ortStatus
	runOptionsSetTerminate            func(ortRunOptions) ortStatus
	runOptionsUnsetTerminate          func(ortRunOptions) ortStatus
	addRunConfigEntry                 func(ortRunOptions, cCharPtr, cCharPtr) ortStatus
	releaseRunOptions                 func(ortRunOptions)

	// 值与张量
	createTensorAsOrtValue         func(ortAllocator, cInt64Ptr, uintptr, int32, unsafe.Pointer) ortStatus
	createTensorWithDataAsOrtValue func(ortMemoryInfo, cVoidPtr, uintptr, cInt64Ptr, uintptr, int32, unsafe.Pointer) ortStatus
	isTensor                       func(ortValue, unsafe.Pointer) ortStatus
	getTensorMutableData           func(ortValue, unsafe.Pointer) ortStatus
	fillStringTensor               func(ortValue, cCharPtrPtr, uintptr) ortStatus
	getStringTensorDataLength      func(ortValue, unsafe.Pointer) ortStatus
	getStringTensorContent         func(ortValue, cVoidPtr, uintptr, unsafe.Pointer, uintptr) ortStatus
	getStringTensorElementLength   func(ortValue, uintptr, unsafe.Pointer) ortStatus
	getStringTensorElement         func(ortValue, uintptr, uintptr, cVoidPtr) ortStatus
	getTensorTypeAndShape          func(ortValue, unsafe.Pointer) ortStatus
	getValueType                   func(ortValue, unsafe.Pointer) ortStatus
	getValueCount                  func(ortValue, unsafe.Pointer) ortStatus
	getValue                       func(ortValue, int32, ortAllocator, unsafe.Pointer) ortStatus
	createValue                    func(unsafe.Pointer, uintptr, int32, unsafe.Pointer) ortStatus
	releaseValue                   func(ortValue)

	// 类型信息
	castTypeInfoToTensorInfo      func(ortTypeInfo, unsafe.Pointer) ortStatus
	getOnnxTypeFromTypeInfo       func(ortTypeInfo, unsafe.Pointer) ortStatus
	releaseTypeInfo               func(ortTypeInfo)
	getTensorElementType          func(ortTensorTypeAndShapeInfo, unsafe.Pointer) ortStatus
	getDimensionsCount            func(ortTensorTypeAndShapeInfo, unsafe.Pointer) ortStatus
	getDimensions                 func(ortTensorTypeAndShapeInfo, cInt64Ptr, uintptr) ortStatus
	getTensorShapeElementCount    func(ortTensorTypeAndShapeInfo, unsafe.Pointer) ortStatus
	releaseTensorTypeAndShapeInfo func(ortTensorTypeAndShapeInfo)

	// 内存与分配器
	getTensorMemoryInfo            func(ortValue, *ortMemoryInfo) ortStatus
	memoryInfoGetDeviceType        func(ortMemoryInfo, *int32)
	createMemoryInfo               func(cCharPtr, int32, int32, int32, unsafe.Pointer) ortStatus
	createCpuMemoryInfo            func(int32, int32, unsafe.Pointer) ortStatus
	releaseMemoryInfo              func(ortMemoryInfo)
	allocatorFree                  func(ortAllocator, cVoidPtr) ortStatus
	getAllocatorWithDefaultOptions func(unsafe.Pointer) ortStatus

	// 模型元数据
	modelMetadataGetProducerName          func(ortModelMetadata, ortAllocator, unsafe.Pointer) ortStatus
	modelMetadataGetGraphName             func(ortModelMetadata, ortAllocator, unsafe.Pointer) ortStatus
	modelMetadataGetDomain                func(ortModelMetadata, ortAllocator, unsafe.Pointer) ortStatus
	modelMetadataGetDescription           func(ortModelMetadata, ortAllocator, unsafe.Pointer) ortStatus
	modelMetadataLookupCustomMetadataMap  func(ortModelMetadata, ortAllocator, cCharPtr, unsafe.Pointer) ortStatus
	modelMetadataGetVersion               func(ortModelMetadata, unsafe.Pointer) ortStatus
	releaseModelMetadata                  func(ortModelMetadata)
	modelMetadataGetCustomMetadataMapKeys func(ortModelMetadata, ortAllocator, unsafe.Pointer, unsafe.Pointer) ortStatus
	modelMetadataGetGraphDescription      func(ortModelMetadata, ortAllocator, unsafe.Pointer) ortStatus

	// I/O 绑定
	createIoBinding      func(ortSession, unsafe.Pointer) ortStatus
	runWithBinding       func(ortSession, ortRunOptions, ortIoBinding) ortStatus
	bindInput            func(ortIoBinding, cCharPtr, ortValue) ortStatus
	bindOutput           func(ortIoBinding, cCharPtr, ortValue) ortStatus
	bindOutputToDevice   func(ortIoBinding, cCharPtr, ortMemoryInfo) ortStatus
	getBoundOutputNames  func(ortIoBinding, ortAllocator, unsafe.Pointer, unsafe.Pointer, unsafe.Pointer) ortStatus
	getBoundOutputValues func(ortIoBinding, ortAllocator, unsafe.Pointer, unsafe.Pointer) ortStatus
	clearBoundInputs     func(ortIoBinding)
	clearBoundOutputs    func(ortIoBinding)
	releaseIoBinding     func(ortIoBinding)

	// 执行提供程序选项
	sessionOptionsAppendExecutionProvider_TensorRT_V2 func(ortSessionOptions, ortTensorRTProviderOptionsV2) ortStatus
	createTensorRTProviderOptions                     func(unsafe.Pointer) ortStatus
	updateTensorRTProviderOptions                     func(ortTensorRTProviderOptionsV2, cCharPtrPtr, cCharPtrPtr, uintptr) ortStatus
	releaseTensorRTProviderOptions                    func(ortTensorRTProviderOptionsV2)
	sessionOptionsAppendExecutionProvider_CUDA_V2     func(ortSessionOptions, ortCUDAProviderOptionsV2) ortStatus
	createCUDAProviderOptions                         func(unsafe.Pointer) ortStatus
	updateCUDAProviderOptions                         func(ortCUDAProviderOptionsV2, cCharPtrPtr, cCharPtrPtr, uintptr) ortStatus
	releaseCUDAProviderOptions                        func(ortCUDAProviderOptionsV2)

	// 执行提供程序枚举
	getAvailableProviders     func(unsafe.Pointer, unsafe.Pointer) ortStatus
	releaseAvailableProviders func(cCharPtrPtr, int32) ortStatus

	// 自定义算子库
	registerCustomOpsLibraryV2 func(ortSessionOptions, cCharPtr) ortStatus
}

var api ortAPI

type apiBinding struct {
	idx   int
	name  string
	since int
	bind  func(uintptr)
}

func bindSlot[F any](idx int, name string, since int, target *F) apiBinding {
	return apiBinding{idx, name, since, func(address uintptr) {
		purego.RegisterFunc(target, address)
	}}
}

func apiBindings(target *ortAPI) []apiBinding {
	return []apiBinding{
		bindSlot(2, "GetErrorCode", 17, &target.getErrorCode),
		bindSlot(3, "GetErrorMessage", 17, &target.getErrorMessage),
		bindSlot(4, "CreateEnv", 17, &target.createEnv),
		bindSlot(6, "EnableTelemetryEvents", 17, &target.enableTelemetryEvents),
		bindSlot(7, "DisableTelemetryEvents", 17, &target.disableTelemetryEvents),
		bindSlot(8, "CreateSession", 17, &target.createSession),
		bindSlot(9, "CreateSessionFromArray", 17, &target.createSessionFromArray),
		bindSlot(10, "Run", 17, &target.run),
		bindSlot(11, "CreateSessionOptions", 17, &target.createSessionOptions),
		bindSlot(12, "SetOptimizedModelFilePath", 17, &target.setOptimizedModelFilePath),
		bindSlot(13, "CloneSessionOptions", 17, &target.cloneSessionOptions),
		bindSlot(14, "SetSessionExecutionMode", 17, &target.setSessionExecutionMode),
		bindSlot(15, "EnableProfiling", 17, &target.enableProfiling),
		bindSlot(16, "DisableProfiling", 17, &target.disableProfiling),
		bindSlot(17, "EnableMemPattern", 17, &target.enableMemPattern),
		bindSlot(18, "DisableMemPattern", 17, &target.disableMemPattern),
		bindSlot(19, "EnableCpuMemArena", 17, &target.enableCpuMemArena),
		bindSlot(20, "DisableCpuMemArena", 17, &target.disableCpuMemArena),
		bindSlot(24, "SetSessionGraphOptimizationLevel", 17, &target.setSessionGraphOptimizationLevel),
		bindSlot(25, "SetIntraOpNumThreads", 17, &target.setIntraOpNumThreads),
		bindSlot(26, "SetInterOpNumThreads", 17, &target.setInterOpNumThreads),
		bindSlot(31, "SessionGetInputCount", 17, &target.sessionGetInputCount),
		bindSlot(32, "SessionGetOutputCount", 17, &target.sessionGetOutputCount),
		bindSlot(34, "SessionGetInputTypeInfo", 17, &target.sessionGetInputTypeInfo),
		bindSlot(35, "SessionGetOutputTypeInfo", 17, &target.sessionGetOutputTypeInfo),
		bindSlot(37, "SessionGetInputName", 17, &target.sessionGetInputName),
		bindSlot(38, "SessionGetOutputName", 17, &target.sessionGetOutputName),
		bindSlot(40, "CreateRunOptions", 17, &target.createRunOptions),
		bindSlot(41, "RunOptionsSetRunLogVerbosityLevel", 17, &target.runOptionsSetRunLogVerbosityLevel),
		bindSlot(42, "RunOptionsSetRunLogSeverityLevel", 17, &target.runOptionsSetRunLogSeverityLevel),
		bindSlot(43, "RunOptionsSetRunTag", 17, &target.runOptionsSetRunTag),
		bindSlot(47, "RunOptionsSetTerminate", 17, &target.runOptionsSetTerminate),
		bindSlot(48, "RunOptionsUnsetTerminate", 17, &target.runOptionsUnsetTerminate),
		bindSlot(49, "CreateTensorAsOrtValue", 17, &target.createTensorAsOrtValue),
		bindSlot(50, "CreateTensorWithDataAsOrtValue", 17, &target.createTensorWithDataAsOrtValue),
		bindSlot(51, "IsTensor", 17, &target.isTensor),
		bindSlot(52, "GetTensorMutableData", 17, &target.getTensorMutableData),
		bindSlot(53, "FillStringTensor", 17, &target.fillStringTensor),
		bindSlot(54, "GetStringTensorDataLength", 17, &target.getStringTensorDataLength),
		bindSlot(55, "GetStringTensorContent", 17, &target.getStringTensorContent),
		bindSlot(56, "CastTypeInfoToTensorInfo", 17, &target.castTypeInfoToTensorInfo),
		bindSlot(57, "GetOnnxTypeFromTypeInfo", 17, &target.getOnnxTypeFromTypeInfo),
		bindSlot(61, "GetTensorElementType", 17, &target.getTensorElementType),
		bindSlot(62, "GetDimensionsCount", 17, &target.getDimensionsCount),
		bindSlot(63, "GetDimensions", 17, &target.getDimensions),
		bindSlot(65, "GetTensorShapeElementCount", 17, &target.getTensorShapeElementCount),
		bindSlot(66, "GetTensorTypeAndShape", 17, &target.getTensorTypeAndShape),
		bindSlot(68, "GetValueType", 17, &target.getValueType),
		bindSlot(69, "CreateMemoryInfo", 17, &target.createMemoryInfo),
		bindSlot(70, "CreateCpuMemoryInfo", 17, &target.createCpuMemoryInfo),
		bindSlot(77, "AllocatorFree", 17, &target.allocatorFree),
		bindSlot(79, "GetAllocatorWithDefaultOptions", 17, &target.getAllocatorWithDefaultOptions),
		bindSlot(80, "AddFreeDimensionOverride", 17, &target.addFreeDimensionOverride),
		bindSlot(81, "GetValue", 17, &target.getValue),
		bindSlot(82, "GetValueCount", 17, &target.getValueCount),
		bindSlot(83, "CreateValue", 17, &target.createValue),
		bindSlot(93, "ReleaseEnv", 17, &target.releaseEnv),
		bindSlot(94, "ReleaseStatus", 17, &target.releaseStatus),
		bindSlot(95, "ReleaseMemoryInfo", 17, &target.releaseMemoryInfo),
		bindSlot(96, "ReleaseSession", 17, &target.releaseSession),
		bindSlot(97, "ReleaseValue", 17, &target.releaseValue),
		bindSlot(98, "ReleaseRunOptions", 17, &target.releaseRunOptions),
		bindSlot(99, "ReleaseTypeInfo", 17, &target.releaseTypeInfo),
		bindSlot(100, "ReleaseTensorTypeAndShapeInfo", 17, &target.releaseTensorTypeAndShapeInfo),
		bindSlot(101, "ReleaseSessionOptions", 17, &target.releaseSessionOptions),
		bindSlot(111, "SessionEndProfiling", 17, &target.sessionEndProfiling),
		bindSlot(112, "SessionGetModelMetadata", 17, &target.sessionGetModelMetadata),
		bindSlot(113, "ModelMetadataGetProducerName", 17, &target.modelMetadataGetProducerName),
		bindSlot(114, "ModelMetadataGetGraphName", 17, &target.modelMetadataGetGraphName),
		bindSlot(115, "ModelMetadataGetDomain", 17, &target.modelMetadataGetDomain),
		bindSlot(116, "ModelMetadataGetDescription", 17, &target.modelMetadataGetDescription),
		bindSlot(117, "ModelMetadataLookupCustomMetadataMap", 17, &target.modelMetadataLookupCustomMetadataMap),
		bindSlot(118, "ModelMetadataGetVersion", 17, &target.modelMetadataGetVersion),
		bindSlot(119, "ReleaseModelMetadata", 17, &target.releaseModelMetadata),
		bindSlot(124, "ModelMetadataGetCustomMetadataMapKeys", 17, &target.modelMetadataGetCustomMetadataMapKeys),
		bindSlot(125, "AddFreeDimensionOverrideByName", 17, &target.addFreeDimensionOverrideByName),
		bindSlot(126, "GetAvailableProviders", 17, &target.getAvailableProviders),
		bindSlot(127, "ReleaseAvailableProviders", 17, &target.releaseAvailableProviders),
		bindSlot(128, "GetStringTensorElementLength", 17, &target.getStringTensorElementLength),
		bindSlot(129, "GetStringTensorElement", 17, &target.getStringTensorElement),
		bindSlot(131, "AddSessionConfigEntry", 17, &target.addSessionConfigEntry),
		bindSlot(134, "RunWithBinding", 17, &target.runWithBinding),
		bindSlot(135, "CreateIoBinding", 17, &target.createIoBinding),
		bindSlot(136, "ReleaseIoBinding", 17, &target.releaseIoBinding),
		bindSlot(137, "BindInput", 17, &target.bindInput),
		bindSlot(138, "BindOutput", 17, &target.bindOutput),
		bindSlot(139, "BindOutputToDevice", 17, &target.bindOutputToDevice),
		bindSlot(140, "GetBoundOutputNames", 17, &target.getBoundOutputNames),
		bindSlot(141, "GetBoundOutputValues", 17, &target.getBoundOutputValues),
		bindSlot(142, "ClearBoundInputs", 17, &target.clearBoundInputs),
		bindSlot(143, "ClearBoundOutputs", 17, &target.clearBoundOutputs),
		bindSlot(151, "AddInitializer", 17, &target.addInitializer),
		bindSlot(159, "ModelMetadataGetGraphDescription", 17, &target.modelMetadataGetGraphDescription),
		bindSlot(166, "AddRunConfigEntry", 17, &target.addRunConfigEntry),
		bindSlot(171, "SessionOptionsAppendExecutionProvider_TensorRT_V2", 17, &target.sessionOptionsAppendExecutionProvider_TensorRT_V2),
		bindSlot(172, "CreateTensorRTProviderOptions", 17, &target.createTensorRTProviderOptions),
		bindSlot(173, "UpdateTensorRTProviderOptions", 17, &target.updateTensorRTProviderOptions),
		bindSlot(175, "ReleaseTensorRTProviderOptions", 17, &target.releaseTensorRTProviderOptions),
		bindSlot(195, "GetTensorMemoryInfo", 17, &target.getTensorMemoryInfo),
		bindSlot(205, "SessionOptionsAppendExecutionProvider_CUDA_V2", 17, &target.sessionOptionsAppendExecutionProvider_CUDA_V2),
		bindSlot(206, "CreateCUDAProviderOptions", 17, &target.createCUDAProviderOptions),
		bindSlot(207, "UpdateCUDAProviderOptions", 17, &target.updateCUDAProviderOptions),
		bindSlot(209, "ReleaseCUDAProviderOptions", 17, &target.releaseCUDAProviderOptions),
		bindSlot(217, "SessionOptionsAppendExecutionProvider", 17, &target.sessionOptionsAppendExecutionProvider),
		bindSlot(226, "MemoryInfoGetDeviceType", 17, &target.memoryInfoGetDeviceType),
		bindSlot(229, "RegisterCustomOpsLibrary_V2", 17, &target.registerCustomOpsLibraryV2),
		bindSlot(238, "HasSessionConfigEntry", 17, &target.hasSessionConfigEntry),
		bindSlot(239, "GetSessionConfigEntry", 17, &target.getSessionConfigEntry),
		bindSlot(420, "GetMemPatternEnabled", 27, &target.getMemPatternEnabled),
		bindSlot(421, "GetSessionExecutionMode", 27, &target.getSessionExecutionMode),
	}
}

func resolveAPI(getApiBaseFn uintptr) (ortAPI, int, string, error) {
	var result ortAPI
	var getApiBase func() unsafe.Pointer
	purego.RegisterFunc(&getApiBase, getApiBaseFn)
	base := getApiBase()
	if base == nil {
		return result, 0, "", errors.New("OrtGetApiBase returned NULL")
	}

	// OrtApiBase 按顺序包含 GetApi 和 GetVersionString 两个函数指针。
	baseFields := (*[2]uintptr)(base)
	if baseFields[0] == 0 || baseFields[1] == 0 {
		return result, 0, "", errors.New("OrtApiBase contains a null function pointer")
	}
	var getApi func(uint32) unsafe.Pointer
	purego.RegisterFunc(&getApi, baseFields[0])
	var getVersionString func() cCharPtr
	purego.RegisterFunc(&getVersionString, baseFields[1])
	libVersion := goString(getVersionString())

	maxVersion := ortAPIVersionMax
	// 官方 1.x 发行包的次版本号对应 C API 版本。以此为协商上限，避免向旧运行时请求更高版本。
	if major, rest, ok := strings.Cut(libVersion, "."); ok && major == "1" {
		minor, _, _ := strings.Cut(rest, ".")
		if v, err := strconv.Atoi(minor); err == nil {
			maxVersion = min(maxVersion, v)
		}
	}
	for version := maxVersion; version >= ortAPIVersionMin; version-- {
		table := getApi(uint32(version))
		if table == nil {
			continue
		}
		for _, binding := range apiBindings(&result) {
			if version < binding.since {
				continue
			}
			slot := unsafe.Add(table, uintptr(binding.idx-1)*unsafe.Sizeof(uintptr(0)))
			address := *(*uintptr)(slot)
			if address == 0 {
				return ortAPI{}, 0, libVersion, fmt.Errorf("OrtApi %d: %s is NULL", version, binding.name)
			}
			binding.bind(address)
		}
		return result, version, libVersion, nil
	}
	return result, 0, libVersion, fmt.Errorf("GetApi failed for ORT %q (need API >= %d)", libVersion, ortAPIVersionMin)
}

// ── 辅助 ───────────────────────────────────────────────────────

// goString 读取 C 风格 NUL 结尾字符串。
func goString(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	var length int
	for *(*byte)(unsafe.Add(p, uintptr(length))) != 0 {
		length++
	}
	return string(unsafe.Slice((*byte)(p), length))
}

// cString 分配以 NUL 结尾的字节串供 C 侧同步读取，并返回释放函数。
// ONNX Runtime 会在调用期间复制这类参数。闭包保持底层数组可达，防止其被 GC 回收。
func cString(s string) (cCharPtr, func()) {
	b := append([]byte(s), 0)
	return unsafe.Pointer(unsafe.SliceData(b)), func() { runtime.KeepAlive(b) }
}

// freeAllocated 释放 ORT 分配器返回的内存。AllocatorFree 返回错误时，
// 此处负责释放状态对象。
func freeAllocated(alloc ortAllocator, p cVoidPtr) {
	if st := api.allocatorFree(alloc, p); st != nil {
		api.releaseStatus(st)
	}
}

// freeProviders 释放 GetAvailableProviders 返回的数组。释放失败时，
// 此处负责释放状态对象。
func freeProviders(p cCharPtrPtr, count int32) {
	if st := api.releaseAvailableProviders(p, count); st != nil {
		api.releaseStatus(st)
	}
}
