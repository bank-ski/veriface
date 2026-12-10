package onnxruntime

import (
	"fmt"
	"math"
	"sync"
	"unsafe"
)

type AllocatorType int

const (
	AllocatorTypeInvalid AllocatorType = -1
	AllocatorTypeDevice  AllocatorType = 0
	AllocatorTypeArena   AllocatorType = 1
)

type MemType int

const (
	MemTypeCPUInput MemType = -2
	MemTypeCPU      MemType = -1
	MemTypeDefault  MemType = 0
)

type MemoryInfo struct {
	handle ortMemoryInfo
	mu     sync.RWMutex
}

func NewCPUMemoryInfo() (*MemoryInfo, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	var info ortMemoryInfo
	if err := checkStatus(api.createCpuMemoryInfo(ortDeviceAllocator, ortMemTypeDefault, unsafe.Pointer(&info))); err != nil {
		return nil, wrapErr("create cpu memory info", err)
	}
	return &MemoryInfo{handle: info}, nil
}

func NewMemoryInfo(name string, allocatorType AllocatorType, id int, memType MemType) (*MemoryInfo, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	if allocatorType < AllocatorType(math.MinInt32) || allocatorType > AllocatorType(math.MaxInt32) {
		return nil, fmt.Errorf("ort: create memory info: allocator type %d does not fit in C enum", allocatorType)
	}
	if id < math.MinInt32 || id > math.MaxInt32 {
		return nil, fmt.Errorf("ort: create memory info: device id %d does not fit in C int", id)
	}
	if memType < MemType(math.MinInt32) || memType > MemType(math.MaxInt32) {
		return nil, fmt.Errorf("ort: create memory info: memory type %d does not fit in C enum", memType)
	}
	if err := rejectNUL(name, "memory info name"); err != nil {
		return nil, err
	}
	cName, freeName := cString(name)
	defer freeName()
	var info ortMemoryInfo
	if err := checkStatus(api.createMemoryInfo(
		cName,
		int32(allocatorType),
		int32(id),
		int32(memType),
		unsafe.Pointer(&info),
	)); err != nil {
		return nil, wrapErr("create memory info", err)
	}
	return &MemoryInfo{handle: info}, nil
}

func (m *MemoryInfo) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.handle != nil {
		api.releaseMemoryInfo(m.handle)
		m.handle = nil
	}
	return nil
}

func (m *MemoryInfo) lockUsable() error {
	if m == nil {
		return fmt.Errorf("ort: memory info is nil or closed")
	}
	m.mu.RLock()
	if m.handle == nil {
		m.mu.RUnlock()
		return fmt.Errorf("ort: memory info is nil or closed")
	}
	return nil
}

type IOBinding struct {
	mu      sync.Mutex
	handle  ortIoBinding
	session *Session
	inputs  map[string][]*pinnedBuffer
	outputs map[string][]*pinnedBuffer
}

func NewIOBinding(session *Session) (*IOBinding, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	if session == nil {
		return nil, fmt.Errorf("ort: create io binding: session is nil")
	}
	session.mu.Lock()
	defer session.mu.Unlock()
	if session.closed || session.handle == nil {
		return nil, fmt.Errorf("ort: create io binding: session is closed")
	}
	var binding ortIoBinding
	if err := checkStatus(api.createIoBinding(session.handle, unsafe.Pointer(&binding))); err != nil {
		return nil, wrapErr("create io binding", err)
	}
	session.bindings++
	return &IOBinding{
		handle:  binding,
		session: session,
		inputs:  make(map[string][]*pinnedBuffer),
		outputs: make(map[string][]*pinnedBuffer),
	}, nil
}

// lockSession 持有绑定锁和会话读锁，并检查两者是否仍可用。
// 通过绑定发起 C 调用期间须保持加锁，防止 Session.Close 并发关闭会话。
//
// 成功后调用方须调用 unlockSession。返回错误时已释放锁。
func (b *IOBinding) lockSession(op string) (*Session, error) {
	if b == nil {
		return nil, fmt.Errorf("ort: %s: io binding is closed", op)
	}
	b.mu.Lock()
	if b.handle == nil || b.session == nil {
		b.mu.Unlock()
		return nil, fmt.Errorf("ort: %s: io binding is closed", op)
	}
	s := b.session
	s.mu.RLock()
	if s.closed || s.handle == nil {
		s.mu.RUnlock()
		b.mu.Unlock()
		return nil, fmt.Errorf("ort: %s: session is closed", op)
	}
	return s, nil
}

func (b *IOBinding) unlockSession(s *Session) {
	s.mu.RUnlock()
	b.mu.Unlock()
}

func (b *IOBinding) BindInput(name string, value *Tensor) error {
	if err := rejectNUL(name, "binding input name"); err != nil {
		return err
	}
	s, err := b.lockSession("bind input")
	if err != nil {
		return err
	}
	defer b.unlockSession(s)

	if err := value.checkUsable("bind input"); err != nil {
		return err
	}
	cName, freeName := cString(name)
	defer freeName()
	if err := checkStatus(api.bindInput(b.handle, cName, value.value)); err != nil {
		return wrapErr("bind input", err)
	}
	releaseBuffers(b.inputs[name])
	b.inputs[name] = retainBuffers(nil, value.buffers)
	return nil
}

func (b *IOBinding) BindOutput(name string, value *Tensor) error {
	if err := rejectNUL(name, "binding output name"); err != nil {
		return err
	}
	s, err := b.lockSession("bind output")
	if err != nil {
		return err
	}
	defer b.unlockSession(s)

	if err := value.checkUsable("bind output"); err != nil {
		return err
	}
	cName, freeName := cString(name)
	defer freeName()
	if err := checkStatus(api.bindOutput(b.handle, cName, value.value)); err != nil {
		return wrapErr("bind output", err)
	}
	releaseBuffers(b.outputs[name])
	b.outputs[name] = retainBuffers(nil, value.buffers)
	return nil
}

func (b *IOBinding) BindOutputToDevice(name string, memInfo *MemoryInfo) error {
	if err := rejectNUL(name, "binding output name"); err != nil {
		return err
	}
	s, err := b.lockSession("bind output to device")
	if err != nil {
		return err
	}
	defer b.unlockSession(s)

	if err := memInfo.lockUsable(); err != nil {
		return fmt.Errorf("ort: bind output to device: %w", err)
	}
	defer memInfo.mu.RUnlock()
	cName, freeName := cString(name)
	defer freeName()
	if err := checkStatus(api.bindOutputToDevice(b.handle, cName, memInfo.handle)); err != nil {
		return wrapErr("bind output to device", err)
	}
	releaseBuffers(b.outputs[name])
	delete(b.outputs, name)
	return nil
}

func (b *IOBinding) Run(opts *RunOptions) error {
	s, err := b.lockSession("run with binding")
	if err != nil {
		return err
	}
	defer b.unlockSession(s)

	var runOpts ortRunOptions
	if opts != nil {
		opts.runMu.RLock()
		defer opts.runMu.RUnlock()
		if err := opts.lockUsable("run with binding"); err != nil {
			return err
		}
		defer opts.unlock()
		runOpts = opts.handle
	}
	return wrapErr("run with binding", checkStatus(api.runWithBinding(s.handle, runOpts, b.handle)))
}

func (b *IOBinding) OutputNames() ([]string, error) {
	s, err := b.lockSession("get bound output names")
	if err != nil {
		return nil, err
	}
	defer b.unlockSession(s)

	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return nil, wrapErr("get allocator", err)
	}

	var buffer cCharPtr
	var lengthsPtr unsafe.Pointer
	var count uintptr
	if err := checkStatus(api.getBoundOutputNames(b.handle, allocator, unsafe.Pointer(&buffer), unsafe.Pointer(&lengthsPtr), unsafe.Pointer(&count))); err != nil {
		return nil, wrapErr("get bound output names", err)
	}
	defer func() {
		if buffer != nil {
			freeAllocated(allocator, buffer)
		}
	}()
	defer func() {
		if lengthsPtr != nil {
			freeAllocated(allocator, lengthsPtr)
		}
	}()

	if count > uintptr(math.MaxInt)/uintptr(unsafe.Sizeof("")) {
		return nil, fmt.Errorf("ort: get bound output names: count %d exceeds addressable range", count)
	}
	n := int(count)
	if n == 0 {
		return nil, nil
	}
	if lengthsPtr == nil {
		return nil, fmt.Errorf("ort: get bound output names: ORT returned nil lengths for %d names", n)
	}

	lens := unsafe.Slice((*uintptr)(lengthsPtr), n)
	totalLen := 0
	for _, cLen := range lens {
		if cLen > uintptr(math.MaxInt-totalLen) {
			return nil, fmt.Errorf("ort: get bound output names: combined name length exceeds addressable range")
		}
		totalLen += int(cLen)
	}
	if totalLen > 0 && buffer == nil {
		return nil, fmt.Errorf("ort: get bound output names: ORT returned a nil buffer for %d bytes", totalLen)
	}

	var nameBytes []byte
	if totalLen > 0 {
		nameBytes = unsafe.Slice((*byte)(buffer), totalLen)
	}
	names := make([]string, n)
	offset := 0
	for i := range n {
		l := int(lens[i])
		names[i] = string(nameBytes[offset : offset+l])
		offset += l
	}
	return names, nil
}

func (b *IOBinding) OutputValues() ([]*Tensor, error) {
	s, err := b.lockSession("get bound output values")
	if err != nil {
		return nil, err
	}
	defer b.unlockSession(s)

	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return nil, wrapErr("get allocator", err)
	}

	var valuesPtr unsafe.Pointer
	var count uintptr
	if err := checkStatus(api.getBoundOutputValues(b.handle, allocator, unsafe.Pointer(&valuesPtr), unsafe.Pointer(&count))); err != nil {
		return nil, wrapErr("get bound output values", err)
	}
	defer func() {
		if valuesPtr != nil {
			freeAllocated(allocator, valuesPtr)
		}
	}()

	if count > uintptr(math.MaxInt)/uintptr(unsafe.Sizeof((*Tensor)(nil))) {
		return nil, fmt.Errorf("ort: get bound output values: count %d exceeds addressable range", count)
	}
	n := int(count)
	if n == 0 {
		return nil, nil
	}
	if valuesPtr == nil {
		return nil, fmt.Errorf("ort: get bound output values: ORT returned nil values for count %d", n)
	}

	ptrs := unsafe.Slice((*ortValue)(valuesPtr), n)
	tensors := make([]*Tensor, n)
	for i := range n {
		t, err := wrapOutputTensor(ptrs[i])
		if err != nil {
			for j := 0; j < i; j++ {
				_ = tensors[j].Close()
			}
			for j := i; j < n; j++ {
				api.releaseValue(ptrs[j])
			}
			return nil, wrapErr("wrap bound output", err)
		}
		t.buffers = s.retainModelBuffers(t.buffers)
		for _, buffers := range b.inputs {
			t.buffers = retainBuffers(t.buffers, buffers)
		}
		for _, buffers := range b.outputs {
			t.buffers = retainBuffers(t.buffers, buffers)
		}
		tensors[i] = t
	}
	return tensors, nil
}

// ClearInputs 解除所有输入绑定。绑定或会话已关闭时直接返回。
func (b *IOBinding) ClearInputs() {
	s, err := b.lockSession("clear bound inputs")
	if err != nil {
		return
	}
	defer b.unlockSession(s)

	api.clearBoundInputs(b.handle)
	for _, buffers := range b.inputs {
		releaseBuffers(buffers)
	}
	clear(b.inputs)
}

// ClearOutputs 解除所有输出绑定。绑定或会话已关闭时直接返回。
func (b *IOBinding) ClearOutputs() {
	s, err := b.lockSession("clear bound outputs")
	if err != nil {
		return
	}
	defer b.unlockSession(s)

	api.clearBoundOutputs(b.handle)
	for _, buffers := range b.outputs {
		releaseBuffers(buffers)
	}
	clear(b.outputs)
}

// Close 释放 I/O 绑定及其持有的会话引用，可重复调用。
func (b *IOBinding) Close() error {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handle == nil {
		return nil
	}
	api.releaseIoBinding(b.handle)
	b.handle = nil
	for _, buffers := range b.inputs {
		releaseBuffers(buffers)
	}
	for _, buffers := range b.outputs {
		releaseBuffers(buffers)
	}
	b.inputs, b.outputs = nil, nil

	s := b.session
	b.session = nil
	s.mu.Lock()
	defer s.mu.Unlock()
	s.bindings--
	s.releaseIfUnused()
	return nil
}
