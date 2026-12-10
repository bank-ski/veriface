package onnxruntime

import (
	_ "embed"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

//go:embed onnxruntime_c_api.h
var ortAPIHeader string

// TestAPIBindingsMatchHeader 校验仓库内的 C 头文件，无需 C 编译器或共享库。
// 每条字段声明都必须可解析，避免新增的声明形式造成槽位序号偏移。
func TestAPIBindingsMatchHeader(t *testing.T) {
	versionDecl := regexp.MustCompile(`(?m)^#define ORT_API_VERSION ([0-9]+)$`)
	match := versionDecl.FindStringSubmatch(ortAPIHeader)
	if match == nil {
		t.Fatal("ORT_API_VERSION missing from header")
	}
	if match[1] != strconv.Itoa(ortAPIVersionMax) {
		t.Fatalf("header API version %s, binding requests %d", match[1], ortAPIVersionMax)
	}
	_, body, found := strings.Cut(ortAPIHeader, "struct OrtApi {")
	if !found {
		t.Fatal("struct OrtApi missing from header")
	}
	body, _, found = strings.Cut(body, "\n};")
	if !found {
		t.Fatal("unterminated struct OrtApi")
	}
	body = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`).ReplaceAllString(body, "")
	status := regexp.MustCompile(`^ORT_API2?_STATUS\(\s*(\w+)`)
	release := regexp.MustCompile(`^ORT_CLASS_RELEASE\(\s*(\w+)`)
	typed := regexp.MustCompile(`^ORT_API_T\([^,]+,\s*(\w+)`)
	pointer := regexp.MustCompile(`\(ORT_API_CALL\s*\*\s*(\w+)\)`)
	var fields []string
	for decl := range strings.SplitSeq(body, ";") {
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		var name string
		switch {
		case status.MatchString(decl):
			name = status.FindStringSubmatch(decl)[1]
		case release.MatchString(decl):
			name = "Release" + release.FindStringSubmatch(decl)[1]
		case typed.MatchString(decl):
			name = typed.FindStringSubmatch(decl)[1]
		case pointer.MatchString(decl):
			name = pointer.FindStringSubmatch(decl)[1]
		default:
			t.Fatalf("unrecognized OrtApi declaration %q", decl)
		}
		fields = append(fields, name)
	}

	// RegisterFunc 在此只创建 Go 包装函数，测试不会调用占位地址。
	// 逐项检查绑定是否指向各自的 Go 字段。
	var target ortAPI
	value := reflect.ValueOf(&target).Elem()
	prev := 0
	for _, binding := range apiBindings(&target) {
		if binding.idx <= prev || binding.idx > len(fields) {
			t.Fatalf("invalid or out-of-order OrtApi slot %d for %s", binding.idx, binding.name)
		}
		prev = binding.idx
		if name := fields[binding.idx-1]; name != binding.name {
			t.Errorf("slot %d: header has %s, binding has %s", binding.idx, name, binding.name)
		}
		binding.bind(1)
		goName := strings.ToLower(binding.name[:1]) + binding.name[1:]
		if binding.name == "RegisterCustomOpsLibrary_V2" {
			goName = "registerCustomOpsLibraryV2"
		}
		field := value.FieldByName(goName)
		if !field.IsValid() || field.IsNil() {
			t.Errorf("%s did not bind ortAPI.%s", binding.name, goName)
		}

		wantSince := ortAPIVersionMin
		if binding.name == "GetMemPatternEnabled" || binding.name == "GetSessionExecutionMode" {
			wantSince = 27
		}
		if binding.since != wantSince {
			t.Errorf("%s requires API %d, configured as %d", binding.name, wantSince, binding.since)
		}
	}
	for i := range value.NumField() {
		if value.Field(i).IsNil() {
			t.Errorf("ortAPI.%s has no binding", value.Type().Field(i).Name)
		}
	}
}
