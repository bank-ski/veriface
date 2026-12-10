package onnxruntime

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"sync"
	"sync/atomic"
	"unsafe"
)

// IOInfo 描述模型的一个输入或输出。
type IOInfo struct {
	Name     string
	DataType TensorElementDataType
	Shape    []int64 // 动态维度用 -1 表示
}

// cachedName 是可跨调用使用的 C 字符串。data 保持以 NUL 结尾的 Go 堆内存可达，
// ptr 供 ORT 在调用期间读取。
type cachedName struct {
	data []byte
	ptr  cCharPtr
}

func newCachedName(s string) cachedName {
	data := append([]byte(s), 0)
	return cachedName{data: data, ptr: unsafe.Pointer(unsafe.SliceData(data))}
}

// Session 封装一个 ORT 推理会话，支持多个 goroutine 并发调用 Run。
type Session struct {
	mu           sync.RWMutex
	handle       ortSession
	inputs       []IOInfo
	outputs      []IOInfo
	nameCache    map[string]cachedName
	bindings     int
	initializers []*Tensor
	modelBuffer  *pinnedBuffer
	closed       bool
}

// NewSession 从 ONNX 模型文件创建会话。opts 为 nil 时使用默认选项。
func NewSession(modelPath string, opts *SessionOptions) (*Session, error) {
	if err := lockRuntime(); err != nil {
		return nil, err
	}
	defer mu.RUnlock()

	ownOpts, opts, err := ensureOpts(opts)
	if err != nil {
		return nil, err
	}
	if ownOpts {
		defer func() { _ = opts.Close() }()
	}

	cPath, freePath, err := ortPath(modelPath)
	if err != nil {
		return nil, err
	}
	defer freePath()

	if err := opts.lockUsable("create session"); err != nil {
		return nil, err
	}
	var handle ortSession
	createErr := checkStatus(api.createSession(env, cPath, opts.handle, unsafe.Pointer(&handle)))
	initializers := slices.Clone(opts.initializers)
	opts.unlock()
	if createErr != nil {
		return nil, wrapErr("create session", createErr)
	}

	return finalizeSession(handle, initializers, nil)
}

// NewSessionFromBytes 从内存中的模型数据创建会话。opts 为 nil 时使用默认选项。
// 启用直接访问模型字节后，模型数据须保持不变，直至会话及其绑定全部关闭。
func NewSessionFromBytes(model []byte, opts *SessionOptions) (*Session, error) {
	if err := lockRuntime(); err != nil {
		return nil, err
	}
	defer mu.RUnlock()
	if len(model) == 0 {
		return nil, fmt.Errorf("ort: create session: empty model data")
	}

	ownOpts, opts, err := ensureOpts(opts)
	if err != nil {
		return nil, err
	}
	if ownOpts {
		defer func() { _ = opts.Close() }()
	}

	if err := opts.lockUsable("create session from bytes"); err != nil {
		return nil, err
	}
	modelPtr := unsafe.Pointer(unsafe.SliceData(model))
	var buffer *pinnedBuffer
	if opts.useModelBytes {
		buffer = pinData(modelPtr)
	}
	var handle ortSession
	createErr := checkStatus(api.createSessionFromArray(
		env, modelPtr, uintptr(len(model)), opts.handle, unsafe.Pointer(&handle)))
	runtime.KeepAlive(model)
	initializers := slices.Clone(opts.initializers)
	opts.unlock()
	if createErr != nil {
		if buffer != nil {
			releaseBuffers([]*pinnedBuffer{buffer})
		}
		return nil, wrapErr("create session from bytes", createErr)
	}

	return finalizeSession(handle, initializers, buffer)
}

// Inputs 返回模型所有输入的元数据。
func (s *Session) Inputs() []IOInfo {
	return copyIOInfo(s.inputs)
}

// Outputs 返回模型所有输出的元数据。
func (s *Session) Outputs() []IOInfo {
	return copyIOInfo(s.outputs)
}

// Run 执行推理。inputs 将输入名映射到张量，outputNames 指定要获取的输出。
// outputNames 为 nil 时返回全部输出张量，调用方须关闭返回的张量。
//
// 同一个会话支持并发调用 Run。
func (s *Session) Run(ctx context.Context, inputs map[string]*Tensor, outputNames []string) (map[string]*Tensor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.handle == nil || s.closed {
		return nil, fmt.Errorf("ort: run: session is closed")
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if outputNames == nil {
		outputNames = make([]string, len(s.outputs))
		for i, o := range s.outputs {
			outputNames[i] = o.Name
		}
	}

	if len(outputNames) == 0 {
		return nil, fmt.Errorf("ort: run: no output names specified")
	}

	return s.runInner(ctx, inputs, outputNames, nil)
}

// RunWithOptions 使用调用方提供的推理选项执行推理。
func (s *Session) RunWithOptions(ctx context.Context, opts *RunOptions, inputs map[string]*Tensor, outputNames []string) (map[string]*Tensor, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.handle == nil || s.closed {
		return nil, fmt.Errorf("ort: run: session is closed")
	}

	if ctx.Err() != nil {
		return nil, ctx.Err()
	}

	if outputNames == nil {
		outputNames = make([]string, len(s.outputs))
		for i, o := range s.outputs {
			outputNames[i] = o.Name
		}
	}

	if len(outputNames) == 0 {
		return nil, fmt.Errorf("ort: run: no output names specified")
	}

	return s.runInner(ctx, inputs, outputNames, opts)
}

func (s *Session) runInner(ctx context.Context, inputs map[string]*Tensor, outputNames []string, opts *RunOptions) (map[string]*Tensor, error) {
	nInputs := len(inputs)
	nOutputs := len(outputNames)
	cInputNames := make([]cCharPtr, nInputs)
	cInputValues := make([]ortValue, nInputs)
	var tempHolds [][]byte
	defer func() { runtime.KeepAlive(tempHolds) }()
	i := 0
	for name, tensor := range inputs {
		if err := rejectNUL(name, "run input name"); err != nil {
			return nil, err
		}
		if tensor == nil || tensor.value == nil {
			return nil, fmt.Errorf("ort: run: input %q: tensor is nil or closed", name)
		}
		if cached, ok := s.nameCache[name]; ok {
			cInputNames[i] = cached.ptr
		} else {
			temp := newCachedName(name)
			tempHolds = append(tempHolds, temp.data)
			cInputNames[i] = temp.ptr
		}
		cInputValues[i] = tensor.value
		i++
	}

	cOutputNames := make([]cCharPtr, nOutputs)
	seenOutputNames := make(map[string]struct{}, nOutputs)
	for i, name := range outputNames {
		if err := rejectNUL(name, "run output name"); err != nil {
			return nil, err
		}
		if _, exists := seenOutputNames[name]; exists {
			return nil, fmt.Errorf("ort: run: duplicate output name %q", name)
		}
		seenOutputNames[name] = struct{}{}
		if cached, ok := s.nameCache[name]; ok {
			cOutputNames[i] = cached.ptr
		} else {
			temp := newCachedName(name)
			tempHolds = append(tempHolds, temp.data)
			cOutputNames[i] = temp.ptr
		}
	}

	cOutputValues := make([]ortValue, nOutputs)

	var runOpts ortRunOptions
	if opts != nil {
		if ctx.Done() != nil {
			opts.runMu.Lock()
			defer opts.runMu.Unlock()
		} else {
			opts.runMu.RLock()
			defer opts.runMu.RUnlock()
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := opts.lockUsable("run"); err != nil {
			return nil, err
		}
		defer opts.unlock()
		runOpts = opts.handle
	}

	// 取消通过推理选项的终止标志传给 ORT。上下文可取消且调用方未提供选项时，
	// 这里会创建推理选项。
	if ctx.Done() != nil {
		callerOpts := opts != nil
		if !callerOpts {
			if err := checkStatus(api.createRunOptions(unsafe.Pointer(&runOpts))); err != nil {
				return nil, wrapErr("create run options", err)
			}
			// defer 按注册的逆序执行。先注册选项释放，确保取消回调停止或完成后才释放。
			defer api.releaseRunOptions(runOpts)
		}

		var terminated atomic.Bool
		watcherDone := make(chan struct{})
		stopWatcher := context.AfterFunc(ctx, func() {
			defer close(watcherDone)
			terminated.Store(checkStatus(api.runOptionsSetTerminate(runOpts)) == nil)
		})
		defer func() {
			if !stopWatcher() {
				<-watcherDone
			}
			// 终止标志会持续生效，须恢复原状态，以免中止复用这些选项的下一次推理。
			if callerOpts && terminated.Load() {
				opts.restoreTerminate(runOpts)
			}
		}()
	}

	var inNamesPtr cCharPtrPtr
	var inValuesPtr unsafe.Pointer
	if nInputs > 0 {
		inNamesPtr = unsafe.Pointer(unsafe.SliceData(cInputNames))
		inValuesPtr = unsafe.Pointer(unsafe.SliceData(cInputValues))
	}

	err := checkStatus(api.run(
		s.handle, runOpts,
		inNamesPtr,
		inValuesPtr, uintptr(nInputs),
		unsafe.Pointer(unsafe.SliceData(cOutputNames)), uintptr(nOutputs),
		unsafe.Pointer(unsafe.SliceData(cOutputValues)),
	))
	// ORT 在调用期间读取名称数组并写入输出数组。这些数组须保持可达直到调用返回。
	runtime.KeepAlive(cInputNames)
	runtime.KeepAlive(inputs)
	runtime.KeepAlive(cOutputNames)
	runtime.KeepAlive(cOutputValues)

	if err != nil {
		for _, v := range cOutputValues {
			if v != nil {
				api.releaseValue(v)
			}
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, wrapErr("run", err)
	}

	result := make(map[string]*Tensor, nOutputs)
	for i, name := range outputNames {
		t, err := wrapOutputTensor(cOutputValues[i])
		if err != nil {
			for _, v := range cOutputValues[i:] {
				if v != nil {
					api.releaseValue(v)
				}
			}
			for _, existing := range result {
				_ = existing.Close()
			}
			return nil, wrapErr("wrap output "+name, err)
		}
		t.buffers = s.retainModelBuffers(t.buffers)
		for _, input := range inputs {
			t.buffers = retainBuffers(t.buffers, input.buffers)
		}
		result[name] = t
	}

	return result, nil
}

// retainModelBuffers 保持原生输出可能引用的模型缓冲区有效。
func (s *Session) retainModelBuffers(dst []*pinnedBuffer) []*pinnedBuffer {
	if s.modelBuffer != nil {
		dst = retainBuffers(dst, []*pinnedBuffer{s.modelBuffer})
	}
	for _, value := range s.initializers {
		dst = retainBuffers(dst, value.buffers)
	}
	return dst
}

// EndProfiling 结束性能分析并返回分析文件的路径。
func (s *Session) EndProfiling() (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.handle == nil || s.closed {
		return "", fmt.Errorf("ort: end profiling: session is closed")
	}

	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return "", wrapErr("get allocator", err)
	}

	var cPath cCharPtr
	if err := checkStatus(api.sessionEndProfiling(s.handle, allocator, unsafe.Pointer(&cPath))); err != nil {
		return "", wrapErr("end profiling", err)
	}
	path := goString(cPath)
	freeAllocated(allocator, cPath)
	return path, nil
}

// Close 关闭会话并等待正在执行的 Run 调用结束，可重复调用。
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.handle == nil || s.closed {
		return nil
	}
	s.closed = true
	s.nameCache = nil
	s.releaseIfUnused()
	return nil
}

// 调用 releaseIfUnused 时须持有 s.mu。会话关闭后即停止接受新调用，
// 仍存活的 I/O 绑定会保留原生会话句柄，以便完成清理。
func (s *Session) releaseIfUnused() {
	if s.closed && s.bindings == 0 && s.handle != nil {
		api.releaseSession(s.handle)
		s.handle = nil
		s.initializers = nil
		if s.modelBuffer != nil {
			releaseBuffers([]*pinnedBuffer{s.modelBuffer})
			s.modelBuffer = nil
		}
		sessionCount.Add(-1)
	}
}

func ensureOpts(opts *SessionOptions) (bool, *SessionOptions, error) {
	if opts != nil {
		return false, opts, nil
	}
	o, err := NewSessionOptions()
	if err != nil {
		return false, nil, err
	}
	return true, o, nil
}

func finalizeSession(handle ortSession, initializers []*Tensor, buffer *pinnedBuffer) (*Session, error) {
	// Session 接管资源前，若读取元数据失败，须先释放原生句柄，再解除对模型缓冲区的固定。
	var success bool
	defer func() {
		if !success {
			api.releaseSession(handle)
			if buffer != nil {
				releaseBuffers([]*pinnedBuffer{buffer})
			}
		}
	}()
	inputs, err := introspectIO(handle, true)
	if err != nil {
		return nil, err
	}

	outputs, err := introspectIO(handle, false)
	if err != nil {
		return nil, err
	}

	cache := make(map[string]cachedName, len(inputs)+len(outputs))
	for _, info := range inputs {
		cache[info.Name] = newCachedName(info.Name)
	}
	for _, info := range outputs {
		if _, ok := cache[info.Name]; !ok {
			cache[info.Name] = newCachedName(info.Name)
		}
	}

	success = true
	sessionCount.Add(1)
	return &Session{
		handle:       handle,
		inputs:       inputs,
		outputs:      outputs,
		nameCache:    cache,
		initializers: initializers,
		modelBuffer:  buffer,
	}, nil
}

func introspectIO(session ortSession, isInput bool) ([]IOInfo, error) {
	var count uintptr
	var err error
	if isInput {
		err = checkStatus(api.sessionGetInputCount(session, unsafe.Pointer(&count)))
	} else {
		err = checkStatus(api.sessionGetOutputCount(session, unsafe.Pointer(&count)))
	}
	if err != nil {
		return nil, wrapErr("get io count", err)
	}
	if count > uintptr(math.MaxInt)/uintptr(unsafe.Sizeof(IOInfo{})) {
		return nil, fmt.Errorf("ort: get io count: count %d exceeds addressable range", count)
	}

	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return nil, wrapErr("get allocator", err)
	}

	infos := make([]IOInfo, int(count))
	for i := uintptr(0); i < count; i++ {
		var cName cCharPtr
		if isInput {
			err = checkStatus(api.sessionGetInputName(session, i, allocator, unsafe.Pointer(&cName)))
		} else {
			err = checkStatus(api.sessionGetOutputName(session, i, allocator, unsafe.Pointer(&cName)))
		}
		if err != nil {
			return nil, wrapErr("get io name", err)
		}
		infos[i].Name = goString(cName)
		freeAllocated(allocator, cName)

		var typeInfo ortTypeInfo
		if isInput {
			err = checkStatus(api.sessionGetInputTypeInfo(session, i, unsafe.Pointer(&typeInfo)))
		} else {
			err = checkStatus(api.sessionGetOutputTypeInfo(session, i, unsafe.Pointer(&typeInfo)))
		}
		if err != nil {
			return nil, wrapErr("get io type info", err)
		}

		var onnxType int32
		if err := checkStatus(api.getOnnxTypeFromTypeInfo(typeInfo, unsafe.Pointer(&onnxType))); err != nil {
			api.releaseTypeInfo(typeInfo)
			return nil, wrapErr("get onnx type", err)
		}

		if onnxType == onnxTypeTensor {
			var tensorInfo ortTensorTypeAndShapeInfo
			if err := checkStatus(api.castTypeInfoToTensorInfo(typeInfo, unsafe.Pointer(&tensorInfo))); err != nil {
				api.releaseTypeInfo(typeInfo)
				return nil, wrapErr("cast to tensor info", err)
			}

			var cDtype int32
			if err := checkStatus(api.getTensorElementType(tensorInfo, unsafe.Pointer(&cDtype))); err != nil {
				api.releaseTypeInfo(typeInfo)
				return nil, wrapErr("get element type", err)
			}
			infos[i].DataType = TensorElementDataType(cDtype)

			var ndims uintptr
			if err := checkStatus(api.getDimensionsCount(tensorInfo, unsafe.Pointer(&ndims))); err != nil {
				api.releaseTypeInfo(typeInfo)
				return nil, wrapErr("get dims count", err)
			}
			if ndims > uintptr(math.MaxInt/int(unsafe.Sizeof(int64(0)))) {
				api.releaseTypeInfo(typeInfo)
				return nil, fmt.Errorf("ort: get dims: dimension count %d exceeds addressable range", ndims)
			}

			shape := make([]int64, int(ndims))
			if ndims > 0 {
				if err := checkStatus(api.getDimensions(tensorInfo,
					unsafe.Pointer(unsafe.SliceData(shape)), ndims)); err != nil {
					api.releaseTypeInfo(typeInfo)
					return nil, wrapErr("get dims", err)
				}
			}
			infos[i].Shape = shape
		}

		api.releaseTypeInfo(typeInfo)
	}

	return infos, nil
}

func copyIOInfo(infos []IOInfo) []IOInfo {
	out := make([]IOInfo, len(infos))
	for i, info := range infos {
		out[i] = IOInfo{
			Name:     info.Name,
			DataType: info.DataType,
			Shape:    copyShape(info.Shape),
		}
	}
	return out
}
