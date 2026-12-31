package onnxruntime

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"testing"
)

// initRaceEnv 标记 TestInitRace 创建的子进程。变量设置后，TestMain 跳过初始化，
// 由 TestInitRaceChild 测试冷启动 Init 与读取操作并发执行。
const initRaceEnv = "ORT_TEST_INIT_RACE"

func TestMain(m *testing.M) {
	libPath := os.Getenv("ORT_LIB_PATH")
	if libPath == "" {
		libPath = ".ort-lib/lib"
		if _, err := os.Stat(libPath); err != nil {
			// ABI 契约等纯 Go 测试无需 ORT。原生测试需要 ORT_LIB_PATH 或本地的 .ort-lib/lib。
			os.Exit(m.Run())
		}
	}
	SetSharedLibraryPath(libPath)
	if os.Getenv(initRaceEnv) != "1" {
		if err := Init(); err != nil {
			println("failed to init ORT:", err.Error())
			os.Exit(1)
		}
	}
	code := m.Run()
	Shutdown()
	os.Exit(code)
}

func TestInitIdempotent(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("second Init should succeed: %v", err)
	}
}

func TestIsInitialized(t *testing.T) {
	if !IsInitialized() {
		t.Fatal("expected initialized")
	}
}

func TestGetVersion(t *testing.T) {
	v, err := GetVersion()
	if err != nil {
		t.Fatal(err)
	}
	if v == "" {
		t.Fatal("expected non-empty version string")
	}
	t.Logf("ORT version: %s, API version: %d", v, APIVersion())
}

func TestTelemetry(t *testing.T) {
	if err := DisableTelemetry(); err != nil {
		t.Fatal(err)
	}
	if err := EnableTelemetry(); err != nil {
		t.Fatal(err)
	}
}

func TestAvailableProviders(t *testing.T) {
	providers, err := AvailableProviders()
	if err != nil {
		t.Fatal(err)
	}
	if len(providers) == 0 {
		t.Fatal("expected at least one provider")
	}
	found := false
	for _, p := range providers {
		if p == "CPUExecutionProvider" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected CPUExecutionProvider, got %v", providers)
	}
}

func TestShutdownWithOpenSession(t *testing.T) {
	sess, err := NewSession(testdataPath("add_f32.onnx"), nil)
	if err != nil {
		t.Fatal(err)
	}

	err = Shutdown()
	if err == nil {
		t.Fatal("expected error when shutting down with open session")
	}
	sess.Close()
}

func TestInitBadPathRetryable(t *testing.T) {
	// 当前进程已成功初始化。这里验证之后尝试设置无效路径并再次调用 Init 不影响现有环境。
	// Init 用 mu 串行化初始化，失败后仍可重试。
	SetSharedLibraryPath("/nonexistent/path")
	if err := Init(); err != nil {
		t.Fatalf("Init should be idempotent after success, got: %v", err)
	}
}

// TestCheckInitConcurrent 对已初始化的进程执行并发读取冒烟测试。
// 冷启动时原子初始化标记的并发读写由 TestInitRace 覆盖。
func TestCheckInitConcurrent(t *testing.T) {
	const goroutines = 8
	var wg sync.WaitGroup
	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				_ = IsInitialized()
				_ = APIVersion()
				_, _ = GetVersion()
				if mi, err := NewCPUMemoryInfo(); err == nil {
					_ = mi.Close()
				}
			}
		}()
	}
	wg.Wait()
}

// TestInitRace 在未加载 ORT 的子进程中执行冷启动测试，让 Init 和读取操作并发。
// Init 持有 mu 写入初始化标志，checkInit 不加锁读取，因此标志须使用原子变量。
func TestInitRace(t *testing.T) {
	if os.Getenv("ORT_LIB_PATH") == "" {
		t.Skip("set ORT_LIB_PATH to run the cold-start init race test")
	}

	out, err := runInitRaceChild()
	if bytes.Contains(out, []byte("DATA RACE")) {
		t.Fatalf("data race between Init and concurrent readers:\n%s", out)
	}
	if err != nil {
		t.Fatalf("init race subprocess failed: %v\n%s", err, out)
	}
}

func runInitRaceChild() ([]byte, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	proc, err := os.StartProcess(os.Args[0], []string{os.Args[0], "-test.run=^TestInitRaceChild$", "-test.v"}, &os.ProcAttr{
		Env:   append(os.Environ(), initRaceEnv+"=1"),
		Files: []*os.File{os.Stdin, w, w},
	})
	if err != nil {
		_ = w.Close()
		return nil, err
	}
	_ = w.Close()
	out, readErr := io.ReadAll(r)
	state, waitErr := proc.Wait()
	if waitErr != nil {
		return out, waitErr
	}
	if !state.Success() {
		return out, fmt.Errorf("exit status %d", state.ExitCode())
	}
	return out, readErr
}

// TestInitRaceChild 仅在 TestInitRace 创建的子进程中运行。
func TestInitRaceChild(t *testing.T) {
	if os.Getenv(initRaceEnv) != "1" {
		t.Skipf("only runs as the %s=1 subprocess of TestInitRace", initRaceEnv)
	}
	if IsInitialized() {
		t.Fatal("subprocess must start uninitialized")
	}

	const (
		initers = 4
		readers = 8
	)
	start := make(chan struct{})
	errs := make(chan error, initers)
	var wg sync.WaitGroup

	wg.Add(initers + readers)
	for i := 0; i < initers; i++ {
		go func() {
			defer wg.Done()
			<-start
			errs <- Init()
		}()
	}
	for i := 0; i < readers; i++ {
		go func() {
			defer wg.Done()
			<-start
			// NewCPUMemoryInfo 经 checkInit 无锁读取初始化标志，Init 完成前会返回错误。
			for j := 0; j < 500; j++ {
				_ = IsInitialized()
				if mi, err := NewCPUMemoryInfo(); err == nil {
					_ = mi.Close()
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Init failed: %v", err)
		}
	}
	if !IsInitialized() {
		t.Fatal("expected initialized after concurrent Init calls")
	}
}

func TestOrtErrorAs(t *testing.T) {
	_, err := NewSession("nonexistent_model.onnx", nil)
	if err == nil {
		t.Fatal("expected error for nonexistent model")
	}
	var ortErr *OrtError
	if !errors.As(err, &ortErr) {
		t.Fatalf("expected *OrtError, got %T: %v", err, err)
	}
	if ortErr.Code != ErrorCodeNoSuchFile {
		t.Errorf("expected NoSuchFile, got %s", ortErr.Code)
	}
}

func TestLoadLibraryRejectsNULPath(t *testing.T) {
	fn, handle, err := loadLibrary("library\x00ignored")
	if handle != 0 {
		closeLibrary(handle)
	}
	if fn != 0 {
		t.Fatal("expected nil symbol for rejected path")
	}
	if err == nil {
		t.Fatal("expected error for NUL in shared library path")
	}
}
