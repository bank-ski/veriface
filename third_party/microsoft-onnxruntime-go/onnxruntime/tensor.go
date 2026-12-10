package onnxruntime

import (
	"fmt"
	"math"
	"runtime"
	"sync/atomic"
	"unsafe"
)

// Tensor 封装持有张量数据的 OrtValue。
type Tensor struct {
	value   ortValue
	dtype   TensorElementDataType
	shape   []int64
	buffers []*pinnedBuffer
}

// 可能共享 Go 内存的原生值或 I/O 绑定会一直持有缓冲区引用，直到原生句柄释放。
type pinnedBuffer struct {
	refs atomic.Int64
	pin  runtime.Pinner
}

func pinData(ptr unsafe.Pointer) *pinnedBuffer {
	buf := new(pinnedBuffer)
	buf.pin.Pin(ptr)
	buf.refs.Store(1)
	return buf
}

func retainBuffers(dst, src []*pinnedBuffer) []*pinnedBuffer {
	for _, buf := range src {
		buf.refs.Add(1)
	}
	return append(dst, src...)
}

func releaseBuffers(buffers []*pinnedBuffer) {
	for _, buf := range buffers {
		if buf.refs.Add(-1) == 0 {
			buf.pin.Unpin()
		}
	}
}

// CreateTensor 创建以 data 切片为底层存储的张量。
// 原生张量或共享其存储的值仍在使用数据时，不得调整切片长度或修改数据。
// shape 的各维度必须非负，维度乘积必须等于 len(data)。
func CreateTensor[T TensorElement](shape []int64, data []T) (*Tensor, error) {
	if err := lockRuntime(); err != nil {
		return nil, err
	}
	defer mu.RUnlock()

	dtype := dtypeOf[T]()
	count := shapeElementCount(shape)
	if count < 0 {
		return nil, fmt.Errorf("ort: create tensor: invalid shape (negative or overflowing element count)")
	}
	if int64(len(data)) != count {
		return nil, fmt.Errorf("ort: create tensor: data length %d does not match shape element count %d", len(data), count)
	}

	if count == 0 {
		return createEmptyTensor(dtype, shape)
	}

	dataPtr := unsafe.Pointer(unsafe.SliceData(data))
	buffer := pinData(dataPtr)

	var cShape cInt64Ptr
	if len(shape) > 0 {
		cShape = unsafe.Pointer(unsafe.SliceData(shape))
	}
	dataSize := uintptr(len(data)) * uintptr(elemSize(dtype))

	var value ortValue
	if err := checkStatus(api.createTensorWithDataAsOrtValue(
		cpuMemInfo, dataPtr, dataSize, cShape, uintptr(len(shape)),
		int32(dtype), unsafe.Pointer(&value))); err != nil {
		releaseBuffers([]*pinnedBuffer{buffer})
		return nil, wrapErr("create tensor", err)
	}
	runtime.KeepAlive(shape)

	return &Tensor{value: value, dtype: dtype, shape: copyShape(shape), buffers: []*pinnedBuffer{buffer}}, nil
}

// NewTensorFromBytes 从原始字节构造张量，适用于 Go 无直接映射的类型，
// 如 Float16 和 BFloat16，也可用于运行时才确定元素类型的场景。
// len(data) 必须等于 shape 的维度乘积乘以 dtype 的元素字节数。
func NewTensorFromBytes(dtype TensorElementDataType, shape []int64, data []byte) (*Tensor, error) {
	if err := lockRuntime(); err != nil {
		return nil, err
	}
	defer mu.RUnlock()

	count := shapeElementCount(shape)
	if count < 0 {
		return nil, fmt.Errorf("ort: create tensor: invalid shape (negative or overflowing element count)")
	}

	es := elemSize(dtype)
	if es == 0 {
		return nil, fmt.Errorf("ort: create tensor: unsupported dtype %s", dtype)
	}

	if count < 0 || count > math.MaxInt/int64(es) {
		return nil, fmt.Errorf("ort: create tensor: shape element count %d overflows byte size for dtype %s", count, dtype)
	}
	expected := int(count) * es
	if len(data) != expected {
		return nil, fmt.Errorf("ort: create tensor: data length %d does not match expected %d bytes", len(data), expected)
	}

	if count == 0 {
		return createEmptyTensor(dtype, shape)
	}

	dataPtr := unsafe.Pointer(unsafe.SliceData(data))
	buffer := pinData(dataPtr)

	var cShape cInt64Ptr
	if len(shape) > 0 {
		cShape = unsafe.Pointer(unsafe.SliceData(shape))
	}
	dataSize := uintptr(len(data))

	var value ortValue
	if err := checkStatus(api.createTensorWithDataAsOrtValue(
		cpuMemInfo, dataPtr, dataSize, cShape, uintptr(len(shape)),
		int32(dtype), unsafe.Pointer(&value))); err != nil {
		releaseBuffers([]*pinnedBuffer{buffer})
		return nil, wrapErr("create tensor", err)
	}
	runtime.KeepAlive(shape)

	return &Tensor{value: value, dtype: dtype, shape: copyShape(shape), buffers: []*pinnedBuffer{buffer}}, nil
}

// TensorData 返回张量数据的类型化视图。返回的切片在张量关闭前有效。
// T 与张量的元素类型不匹配时返回错误。
func TensorData[T TensorElement](t *Tensor) ([]T, error) {
	if err := t.checkUsable("tensor data"); err != nil {
		return nil, err
	}

	expected := dtypeOf[T]()
	if t.dtype != expected {
		return nil, fmt.Errorf("ort: tensor data: type mismatch: tensor is %s, requested %s", t.dtype, expected)
	}

	count := shapeElementCount(t.shape)
	if count == 0 {
		return nil, nil
	}
	if count < 0 || count > math.MaxInt/int64(elemSize(expected)) {
		return nil, fmt.Errorf("ort: tensor data: element count %d exceeds addressable range", count)
	}

	dataPtr, err := t.cpuData()
	if err != nil {
		return nil, wrapErr("tensor data", err)
	}

	return unsafe.Slice((*T)(dataPtr), count), nil
}

// Bytes 返回 CPU 张量数据的原始字节视图，有效期至调用 Close。
func (t *Tensor) Bytes() ([]byte, error) {
	if err := t.checkUsable("tensor bytes"); err != nil {
		return nil, err
	}

	es := elemSize(t.dtype)
	if es == 0 {
		return nil, fmt.Errorf("ort: tensor bytes: unsupported element type %s (use StringData for string tensors)", t.dtype)
	}

	count := shapeElementCount(t.shape)
	if count == 0 {
		return nil, nil
	}
	if count < 0 || count > math.MaxInt/int64(es) {
		return nil, fmt.Errorf("ort: tensor bytes: byte size overflows addressable range")
	}

	dataPtr, err := t.cpuData()
	if err != nil {
		return nil, wrapErr("tensor bytes", err)
	}

	nbytes := int(count) * es
	return unsafe.Slice((*byte)(dataPtr), nbytes), nil
}

func (t *Tensor) cpuData() (unsafe.Pointer, error) {
	var info ortMemoryInfo
	if err := checkStatus(api.getTensorMemoryInfo(t.value, &info)); err != nil {
		return nil, err
	}
	if info == nil {
		return nil, fmt.Errorf("ORT returned null tensor memory info")
	}
	var device int32
	api.memoryInfoGetDeviceType(info, &device)
	if device != ortMemoryDeviceCPU {
		return nil, fmt.Errorf("tensor memory is on device type %d, CPU memory required", device)
	}
	var data unsafe.Pointer
	if err := checkStatus(api.getTensorMutableData(t.value, unsafe.Pointer(&data))); err != nil {
		return nil, err
	}
	if data == nil {
		return nil, fmt.Errorf("ORT returned a null tensor buffer")
	}
	return data, nil
}

// Shape 返回张量形状的副本。
func (t *Tensor) Shape() []int64 {
	return copyShape(t.shape)
}

// DataType 返回张量元素的数据类型。
func (t *Tensor) DataType() TensorElementDataType {
	return t.dtype
}

// ElementCount 返回元素总数。
func (t *Tensor) ElementCount() int64 {
	return shapeElementCount(t.shape)
}

// ValueType 返回底层 OrtValue 的 ONNX 类型。
func (t *Tensor) ValueType() (int, error) {
	if err := t.checkUsable("value type"); err != nil {
		return 0, err
	}
	var onnxType int32
	if err := checkStatus(api.getValueType(t.value, unsafe.Pointer(&onnxType))); err != nil {
		return 0, wrapErr("get value type", err)
	}
	return int(onnxType), nil
}

// IsTensor 报告该值是否为张量。
func (t *Tensor) IsTensor() bool {
	vt, err := t.ValueType()
	return err == nil && vt == onnxTypeTensor
}

// IsSequence 报告该值是否为序列。
func (t *Tensor) IsSequence() bool {
	vt, err := t.ValueType()
	return err == nil && vt == onnxTypeSequence
}

// IsMap 报告该值是否为映射。
func (t *Tensor) IsMap() bool {
	vt, err := t.ValueType()
	return err == nil && vt == onnxTypeMap
}

// SequenceLen 返回序列的元素个数。
func (t *Tensor) SequenceLen() (int, error) {
	if err := t.checkUsable("sequence len"); err != nil {
		return 0, err
	}
	var count uintptr
	if err := checkStatus(api.getValueCount(t.value, unsafe.Pointer(&count))); err != nil {
		return 0, wrapErr("get value count", err)
	}
	if count > uintptr(math.MaxInt) {
		return 0, fmt.Errorf("ort: sequence len: count %d exceeds addressable range", count)
	}
	return int(count), nil
}

// SequenceAt 返回序列中指定索引的元素。调用方须关闭返回的张量。
func (t *Tensor) SequenceAt(index int) (*Tensor, error) {
	if err := t.checkUsable("sequence at"); err != nil {
		return nil, err
	}
	if index < 0 || index > math.MaxInt32 {
		return nil, fmt.Errorf("ort: sequence at: index %d is outside the C int range", index)
	}
	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return nil, wrapErr("get allocator", err)
	}
	var value ortValue
	if err := checkStatus(api.getValue(t.value, int32(index), allocator, unsafe.Pointer(&value))); err != nil {
		return nil, wrapErr("get value", err)
	}
	out, err := wrapOutputTensor(value)
	if err != nil {
		api.releaseValue(value)
		return nil, err
	}
	out.buffers = retainBuffers(nil, t.buffers)
	return out, nil
}

// NewSequence 从给定张量创建序列。各元素必须具有相同的 ONNX 类型，
// 调用方须关闭返回的值。
func NewSequence(elements []*Tensor) (*Tensor, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	if len(elements) == 0 {
		return nil, fmt.Errorf("ort: create sequence: at least one element required")
	}

	values := make([]ortValue, len(elements))
	for i, e := range elements {
		if err := e.checkUsable(fmt.Sprintf("create sequence: element %d", i)); err != nil {
			return nil, err
		}
		values[i] = e.value
	}

	var out ortValue
	createErr := checkStatus(api.createValue(unsafe.Pointer(unsafe.SliceData(values)), uintptr(len(values)),
		onnxTypeSequence, unsafe.Pointer(&out)))
	runtime.KeepAlive(elements)
	runtime.KeepAlive(values)
	if createErr != nil {
		return nil, wrapErr("create sequence", createErr)
	}

	sequence := &Tensor{value: out, dtype: TensorElementDataTypeUndefined}
	for _, element := range elements {
		sequence.buffers = retainBuffers(sequence.buffers, element.buffers)
	}
	return sequence, nil
}

// NewMap 从键张量和值张量创建映射。
// 键须为 int64 或字符串类型的一维张量，值须为一维张量。
func NewMap(keys, values *Tensor) (*Tensor, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	if err := keys.checkUsable("create map: keys"); err != nil {
		return nil, err
	}
	if err := values.checkUsable("create map: values"); err != nil {
		return nil, err
	}

	ins := []ortValue{keys.value, values.value}
	var out ortValue
	if err := checkStatus(api.createValue(unsafe.Pointer(unsafe.SliceData(ins)), 2,
		onnxTypeMap, unsafe.Pointer(&out))); err != nil {
		return nil, wrapErr("create map", err)
	}
	runtime.KeepAlive(ins)

	t := &Tensor{value: out, dtype: TensorElementDataTypeUndefined}
	t.buffers = retainBuffers(t.buffers, keys.buffers)
	t.buffers = retainBuffers(t.buffers, values.buffers)
	return t, nil
}

// NewMapFromGoMap 将 Go map 转换为映射类型的 OrtValue。
// 键须为 int64，值须为 TensorElement 支持的类型。
func NewMapFromGoMap[K int64, V TensorElement](m map[K]V) (*Tensor, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}

	n := len(m)
	keys := make([]K, 0, n)
	vals := make([]V, 0, n)
	for k, v := range m {
		keys = append(keys, k)
		vals = append(vals, v)
	}

	keyTensor, err := CreateTensor[K]([]int64{int64(n)}, keys)
	if err != nil {
		return nil, wrapErr("create map keys", err)
	}
	defer func() { _ = keyTensor.Close() }()

	valTensor, err := CreateTensor[V]([]int64{int64(n)}, vals)
	if err != nil {
		return nil, wrapErr("create map values", err)
	}
	defer func() { _ = valTensor.Close() }()

	return NewMap(keyTensor, valTensor)
}

// checkUsable 检查张量能否传给 C API。op 用于标识出错的操作。
func (t *Tensor) checkUsable(op string) error {
	if t == nil || t.value == nil {
		return fmt.Errorf("ort: %s: tensor is nil or closed", op)
	}
	return nil
}

// Close 释放张量资源，可重复调用。
func (t *Tensor) Close() error {
	if t == nil || t.value == nil {
		return nil
	}
	api.releaseValue(t.value)
	t.value = nil
	releaseBuffers(t.buffers)
	t.buffers = nil
	return nil
}

func createEmptyTensor(dtype TensorElementDataType, shape []int64) (*Tensor, error) {
	var allocator ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&allocator))); err != nil {
		return nil, wrapErr("get allocator", err)
	}

	var cShape cInt64Ptr
	if len(shape) > 0 {
		cShape = unsafe.Pointer(unsafe.SliceData(shape))
	}

	var value ortValue
	if err := checkStatus(api.createTensorAsOrtValue(
		allocator, cShape, uintptr(len(shape)),
		int32(dtype), unsafe.Pointer(&value))); err != nil {
		return nil, wrapErr("create empty tensor", err)
	}
	runtime.KeepAlive(shape)

	return &Tensor{
		value: value,
		dtype: dtype,
		shape: copyShape(shape),
	}, nil
}

func wrapOutputTensor(value ortValue) (*Tensor, error) {
	if value == nil {
		return nil, fmt.Errorf("ort: wrap output: ORT returned a nil value")
	}

	var onnxType int32
	if err := checkStatus(api.getValueType(value, unsafe.Pointer(&onnxType))); err != nil {
		return nil, wrapErr("get output value type", err)
	}
	if onnxType != onnxTypeTensor {
		return &Tensor{
			value: value,
			dtype: TensorElementDataTypeUndefined,
		}, nil
	}

	var info ortTensorTypeAndShapeInfo
	if err := checkStatus(api.getTensorTypeAndShape(value, unsafe.Pointer(&info))); err != nil {
		return nil, wrapErr("get output tensor type", err)
	}
	defer api.releaseTensorTypeAndShapeInfo(info)

	var cDtype int32
	if err := checkStatus(api.getTensorElementType(info, unsafe.Pointer(&cDtype))); err != nil {
		return nil, wrapErr("get output element type", err)
	}

	var ndims uintptr
	if err := checkStatus(api.getDimensionsCount(info, unsafe.Pointer(&ndims))); err != nil {
		return nil, wrapErr("get output dims count", err)
	}
	if ndims > uintptr(math.MaxInt/int(unsafe.Sizeof(int64(0)))) {
		return nil, fmt.Errorf("ort: get output dims: dimension count %d exceeds addressable range", ndims)
	}

	shape := make([]int64, int(ndims))
	if ndims > 0 {
		if err := checkStatus(api.getDimensions(info, unsafe.Pointer(unsafe.SliceData(shape)), ndims)); err != nil {
			return nil, wrapErr("get output dims", err)
		}
	}

	return &Tensor{
		value: value,
		dtype: TensorElementDataType(cDtype),
		shape: shape,
	}, nil
}

func shapeElementCount(shape []int64) int64 {
	if len(shape) == 0 {
		return 1
	}
	count := int64(1)
	for _, d := range shape {
		if d < 0 {
			return -1
		}
		if d != 0 && count > math.MaxInt64/d {
			return -1
		}
		count *= d
	}
	return count
}

func copyShape(s []int64) []int64 {
	out := make([]int64, len(s))
	copy(out, s)
	return out
}
