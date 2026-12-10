package onnxruntime

import (
	"fmt"
	"math"
	"runtime"
	"unsafe"
)

// CreateStringTensor 创建包含字符串数据的张量。
func CreateStringTensor(shape []int64, data []string) (*Tensor, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}

	count := shapeElementCount(shape)
	if count < 0 {
		return nil, fmt.Errorf("ort: create string tensor: invalid shape (negative or overflowing element count)")
	}
	if int64(len(data)) != count {
		return nil, fmt.Errorf("ort: create string tensor: data length %d does not match shape element count %d", len(data), count)
	}
	for i, s := range data {
		if err := rejectNUL(s, fmt.Sprintf("create string tensor: element %d", i)); err != nil {
			return nil, err
		}
	}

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
		int32(TensorElementDataTypeString), unsafe.Pointer(&value))); err != nil {
		return nil, wrapErr("create string tensor", err)
	}
	runtime.KeepAlive(shape)

	if count > 0 {
		cStrings := make([]cCharPtr, len(data))
		holds := make([][]byte, len(data))
		for i, s := range data {
			b := append([]byte(s), 0)
			holds[i] = b
			cStrings[i] = unsafe.Pointer(unsafe.SliceData(b))
		}
		err := checkStatus(api.fillStringTensor(value, unsafe.Pointer(unsafe.SliceData(cStrings)), uintptr(len(data))))
		runtime.KeepAlive(holds)
		runtime.KeepAlive(cStrings)
		if err != nil {
			api.releaseValue(value)
			return nil, wrapErr("fill string tensor", err)
		}
	}

	return &Tensor{
		value: value,
		dtype: TensorElementDataTypeString,
		shape: copyShape(shape),
	}, nil
}

// StringData 读取字符串张量中的数据。传入其他类型的张量时返回错误。
func (t *Tensor) StringData() ([]string, error) {
	if err := t.checkUsable("string data"); err != nil {
		return nil, err
	}
	if t.dtype != TensorElementDataTypeString {
		return nil, fmt.Errorf("ort: string data: tensor is %s, not String", t.dtype)
	}

	count := shapeElementCount(t.shape)
	if count < 0 || uintptr(count) > uintptr(math.MaxInt)/uintptr(unsafe.Sizeof("")) {
		return nil, fmt.Errorf("ort: string data: element count %d exceeds addressable range", count)
	}
	if count == 0 {
		return nil, nil
	}

	var totalLen uintptr
	if err := checkStatus(api.getStringTensorDataLength(t.value, unsafe.Pointer(&totalLen))); err != nil {
		return nil, wrapErr("get string tensor length", err)
	}

	n := int(count)

	if totalLen == 0 {
		return make([]string, n), nil
	}
	if totalLen > uintptr(math.MaxInt) {
		return nil, fmt.Errorf("ort: string data: byte size %d exceeds addressable range", totalLen)
	}

	buf := make([]byte, int(totalLen))
	offsets := make([]uintptr, n)

	if err := checkStatus(api.getStringTensorContent(
		t.value, unsafe.Pointer(unsafe.SliceData(buf)), totalLen,
		unsafe.Pointer(unsafe.SliceData(offsets)), uintptr(n))); err != nil {
		return nil, wrapErr("get string tensor content", err)
	}
	runtime.KeepAlive(buf)
	runtime.KeepAlive(offsets)

	result := make([]string, n)
	for i := range n {
		start := int(offsets[i])
		var end int
		if i+1 < n {
			end = int(offsets[i+1])
		} else {
			end = int(totalLen)
		}
		result[i] = string(buf[start:end])
	}

	return result, nil
}
