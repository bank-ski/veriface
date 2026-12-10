package onnxruntime

import (
	"fmt"
	"math"
	"sync"
	"unsafe"
)

type RunOptions struct {
	handle             ortRunOptions
	mu                 sync.RWMutex
	runMu              sync.RWMutex // 可由上下文取消的推理须独占选项
	terminateMu        sync.Mutex
	terminateRequested bool
}

func NewRunOptions() (*RunOptions, error) {
	if err := checkInit(); err != nil {
		return nil, err
	}
	var opts ortRunOptions
	if err := checkStatus(api.createRunOptions(unsafe.Pointer(&opts))); err != nil {
		return nil, wrapErr("create run options", err)
	}
	return &RunOptions{handle: opts}, nil
}

func (o *RunOptions) SetLogVerbosityLevel(level int) error {
	if level < math.MinInt32 || level > math.MaxInt32 {
		return fmt.Errorf("ort: set run log verbosity level: %d does not fit in C int", level)
	}
	if err := o.lockMutable("set run log verbosity level"); err != nil {
		return err
	}
	defer o.mu.Unlock()
	return wrapErr("set run log verbosity level",
		checkStatus(api.runOptionsSetRunLogVerbosityLevel(o.handle, int32(level))))
}

func (o *RunOptions) SetLogSeverityLevel(level int) error {
	if level < math.MinInt32 || level > math.MaxInt32 {
		return fmt.Errorf("ort: set run log severity level: %d does not fit in C int", level)
	}
	if err := o.lockMutable("set run log severity level"); err != nil {
		return err
	}
	defer o.mu.Unlock()
	return wrapErr("set run log severity level",
		checkStatus(api.runOptionsSetRunLogSeverityLevel(o.handle, int32(level))))
}

func (o *RunOptions) SetTag(tag string) error {
	if err := rejectNUL(tag, "run tag"); err != nil {
		return err
	}
	if err := o.lockMutable("set run tag"); err != nil {
		return err
	}
	defer o.mu.Unlock()
	cTag, freeTag := cString(tag)
	defer freeTag()
	return wrapErr("set run tag", checkStatus(api.runOptionsSetRunTag(o.handle, cTag)))
}

func (o *RunOptions) SetTerminate() error {
	if err := o.lockUsable("set terminate"); err != nil {
		return err
	}
	defer o.mu.RUnlock()
	o.terminateMu.Lock()
	defer o.terminateMu.Unlock()
	if err := checkStatus(api.runOptionsSetTerminate(o.handle)); err != nil {
		return wrapErr("set terminate", err)
	}
	o.terminateRequested = true
	return nil
}

func (o *RunOptions) UnsetTerminate() error {
	if err := o.lockUsable("unset terminate"); err != nil {
		return err
	}
	defer o.mu.RUnlock()
	o.terminateMu.Lock()
	defer o.terminateMu.Unlock()
	if err := checkStatus(api.runOptionsUnsetTerminate(o.handle)); err != nil {
		return wrapErr("unset terminate", err)
	}
	o.terminateRequested = false
	return nil
}

func (o *RunOptions) AddConfigEntry(key, value string) error {
	if err := rejectNUL(key, "run config key"); err != nil {
		return err
	}
	if err := rejectNUL(value, "run config value"); err != nil {
		return err
	}
	if err := o.lockMutable("add run config entry"); err != nil {
		return err
	}
	defer o.mu.Unlock()
	cKey, freeKey := cString(key)
	defer freeKey()
	cVal, freeVal := cString(value)
	defer freeVal()
	return wrapErr("add run config entry", checkStatus(api.addRunConfigEntry(o.handle, cKey, cVal)))
}

func (o *RunOptions) Close() error {
	if o == nil {
		return nil
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.handle != nil {
		api.releaseRunOptions(o.handle)
		o.handle = nil
	}
	return nil
}

// restoreTerminate 在上下文取消回调临时修改推理选项后，恢复调用方设置的终止状态。
func (o *RunOptions) restoreTerminate(handle ortRunOptions) {
	o.terminateMu.Lock()
	defer o.terminateMu.Unlock()
	if o.terminateRequested {
		_ = checkStatus(api.runOptionsSetTerminate(handle))
	} else {
		_ = checkStatus(api.runOptionsUnsetTerminate(handle))
	}
}

// lockUsable 持有读锁，防止 Close 释放正在使用的句柄。
func (o *RunOptions) lockUsable(op string) error {
	if o == nil {
		return fmt.Errorf("ort: %s: run options are nil or closed", op)
	}
	o.mu.RLock()
	if o.handle == nil {
		o.mu.RUnlock()
		return fmt.Errorf("ort: %s: run options are nil or closed", op)
	}
	return nil
}

func (o *RunOptions) lockMutable(op string) error {
	if o == nil {
		return fmt.Errorf("ort: %s: run options are nil or closed", op)
	}
	o.mu.Lock()
	if o.handle == nil {
		o.mu.Unlock()
		return fmt.Errorf("ort: %s: run options are nil or closed", op)
	}
	return nil
}

func (o *RunOptions) unlock() {
	o.mu.RUnlock()
}
