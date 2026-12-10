package onnxruntime

import (
	"fmt"
	"math"
	"sync"
	"unsafe"
)

type ModelMetadata struct {
	handle ortModelMetadata
	mu     sync.RWMutex
}

func (s *Session) ModelMetadata() (*ModelMetadata, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if s.handle == nil || s.closed {
		return nil, fmt.Errorf("ort: model metadata: session is closed")
	}

	var meta ortModelMetadata
	if err := checkStatus(api.sessionGetModelMetadata(s.handle, unsafe.Pointer(&meta))); err != nil {
		return nil, wrapErr("model metadata", err)
	}
	return &ModelMetadata{handle: meta}, nil
}

func (m *ModelMetadata) ProducerName() (string, error) {
	return m.getString(func(alloc ortAllocator, out unsafe.Pointer) error {
		return checkStatus(api.modelMetadataGetProducerName(m.handle, alloc, out))
	}, "producer name")
}

func (m *ModelMetadata) GraphName() (string, error) {
	return m.getString(func(alloc ortAllocator, out unsafe.Pointer) error {
		return checkStatus(api.modelMetadataGetGraphName(m.handle, alloc, out))
	}, "graph name")
}

func (m *ModelMetadata) Domain() (string, error) {
	return m.getString(func(alloc ortAllocator, out unsafe.Pointer) error {
		return checkStatus(api.modelMetadataGetDomain(m.handle, alloc, out))
	}, "domain")
}

func (m *ModelMetadata) Description() (string, error) {
	return m.getString(func(alloc ortAllocator, out unsafe.Pointer) error {
		return checkStatus(api.modelMetadataGetDescription(m.handle, alloc, out))
	}, "description")
}

func (m *ModelMetadata) GraphDescription() (string, error) {
	return m.getString(func(alloc ortAllocator, out unsafe.Pointer) error {
		return checkStatus(api.modelMetadataGetGraphDescription(m.handle, alloc, out))
	}, "graph description")
}

func (m *ModelMetadata) Version() (int64, error) {
	if err := m.lockUsable(); err != nil {
		return 0, err
	}
	defer m.mu.RUnlock()
	var version int64
	if err := checkStatus(api.modelMetadataGetVersion(m.handle, unsafe.Pointer(&version))); err != nil {
		return 0, wrapErr("metadata version", err)
	}
	return version, nil
}

func (m *ModelMetadata) CustomMetadataKeys() ([]string, error) {
	if err := m.lockUsable(); err != nil {
		return nil, err
	}
	defer m.mu.RUnlock()
	alloc, err := defaultAllocator()
	if err != nil {
		return nil, wrapErr("metadata custom keys", err)
	}

	var cKeys cCharPtrPtr
	var count int64
	if err := checkStatus(api.modelMetadataGetCustomMetadataMapKeys(m.handle, alloc, unsafe.Pointer(&cKeys), unsafe.Pointer(&count))); err != nil {
		return nil, wrapErr("metadata custom keys", err)
	}
	if cKeys != nil {
		defer freeAllocated(alloc, cKeys)
	}

	if count < 0 || uint64(count) > uint64(math.MaxInt)/uint64(unsafe.Sizeof("")) {
		return nil, fmt.Errorf("ort: metadata custom keys: count %d exceeds addressable range", count)
	}
	n := int(count)
	if n == 0 {
		return nil, nil
	}
	if cKeys == nil {
		return nil, fmt.Errorf("ort: metadata custom keys: ORT returned a nil key array for %d keys", n)
	}

	ptrs := unsafe.Slice((*cCharPtr)(unsafe.Pointer(cKeys)), n)
	keys := make([]string, n)
	for i := range n {
		keys[i] = goString(ptrs[i])
		freeAllocated(alloc, ptrs[i])
	}

	return keys, nil
}

func (m *ModelMetadata) LookupCustomMetadata(key string) (string, error) {
	if err := rejectNUL(key, "metadata key"); err != nil {
		return "", err
	}
	if err := m.lockUsable(); err != nil {
		return "", err
	}
	defer m.mu.RUnlock()
	alloc, err := defaultAllocator()
	if err != nil {
		return "", wrapErr("metadata lookup", err)
	}

	cKey, freeKey := cString(key)
	defer freeKey()

	var cVal cCharPtr
	if err := checkStatus(api.modelMetadataLookupCustomMetadataMap(m.handle, alloc, cKey, unsafe.Pointer(&cVal))); err != nil {
		return "", wrapErr("metadata lookup", err)
	}

	if cVal == nil {
		return "", nil
	}

	val := goString(cVal)
	freeAllocated(alloc, cVal)
	return val, nil
}

func (m *ModelMetadata) Close() error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.handle == nil {
		return nil
	}
	api.releaseModelMetadata(m.handle)
	m.handle = nil
	return nil
}

func (m *ModelMetadata) lockUsable() error {
	if m == nil {
		return fmt.Errorf("ort: metadata: nil or closed")
	}
	m.mu.RLock()
	if m.handle == nil {
		m.mu.RUnlock()
		return fmt.Errorf("ort: metadata: already closed")
	}
	return nil
}

func (m *ModelMetadata) getString(fn func(ortAllocator, unsafe.Pointer) error, context string) (string, error) {
	if err := m.lockUsable(); err != nil {
		return "", err
	}
	defer m.mu.RUnlock()
	alloc, err := defaultAllocator()
	if err != nil {
		return "", wrapErr("metadata "+context, err)
	}

	var cStr cCharPtr
	if err := fn(alloc, unsafe.Pointer(&cStr)); err != nil {
		return "", wrapErr("metadata "+context, err)
	}
	if cStr == nil {
		return "", nil
	}

	str := goString(cStr)
	freeAllocated(alloc, cStr)
	return str, nil
}

func defaultAllocator() (ortAllocator, error) {
	var alloc ortAllocator
	if err := checkStatus(api.getAllocatorWithDefaultOptions(unsafe.Pointer(&alloc))); err != nil {
		return nil, err
	}
	return alloc, nil
}
