// Package onnx 提供证件 ONNX 识别引擎：模型装载、方向归一、文本检测/识别、
// 阅读顺序与版式字段提取。包内不依赖 HTTP、协议或 UI，供 ocr-server 等宿主注入。
package onnx

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	ort "github.com/microsoft/onnxruntime/go/onnxruntime"

	"veriface/internal/core/face"
	"veriface/internal/core/ocr/onnx/pipeline"
)

// RecInputHeight 是识别模型的行高（PP-OCR 系列默认 48）。
const RecInputHeight = 48

// Runner 把 face.Session 适配为 pipeline.OnnxRunner（取首个输出）。
type Runner struct {
	s    *face.Session
	Name string
}

// NewRunner 用已有 Session 构造 Runner（测试或复用场景）。
func NewRunner(session *face.Session, inputName string) *Runner {
	return &Runner{s: session, Name: inputName}
}

// OpenRunner 打开单个 ONNX 模型并读取输入名。
func (m *Models) OpenRunner(path string) (*Runner, error) {
	session, err := m.openSession(path)
	if err != nil {
		return nil, err
	}
	inputs := session.Inputs()
	if len(inputs) < 1 {
		_ = session.Close()
		return nil, fmt.Errorf("模型 %s 没有输入", path)
	}
	return &Runner{s: session, Name: inputs[0].Name}, nil
}

func (m *Models) openSession(path string) (*face.Session, error) {
	if !m.CPUProfile || runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		return face.Open(path)
	}
	if err := ort.Init(); err != nil {
		return nil, fmt.Errorf("初始化 ONNX Runtime（可通过 ORT_LIB_PATH 指定原生库）: %w", err)
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("创建 OCR CPU 采样会话选项: %w", err)
	}
	defer opts.Close()
	// macOS arm64 的 Go CPU 采样可使 KleidiAI 对同一输入产生不同输出。
	if err := opts.AddConfigEntry("mlas.disable_kleidiai", "1"); err != nil {
		return nil, fmt.Errorf("设置 OCR CPU 采样兼容内核: %w", err)
	}
	session, err := ort.NewSession(path, opts)
	if err != nil {
		return nil, fmt.Errorf("加载 ONNX 模型 %s: %w", path, err)
	}
	return &face.Session{Session: session}, nil
}

func (r *Runner) InputName() (string, error) {
	if r.Name == "" {
		return "", fmt.Errorf("模型输入名为空")
	}
	return r.Name, nil
}

func (r *Runner) Run(inputName string, inputShape []int64, input []float32) ([]int64, []float32, error) {
	outs, err := r.s.Run(nil, face.Input{Name: inputName, Shape: inputShape, Float32: input})
	if err != nil {
		return nil, nil, err
	}
	out := outs[0]
	// 直接返回已复制的输出数据。
	return out.Shape, out.Float32, nil
}

func (r *Runner) Close() { _ = r.s.Close() }

// ValidateRecDictionary 校验识别模型的 CTC 类别数 = 字典项数 + blank + 空格。
func ValidateRecDictionary(r *Runner, dictSize int) error {
	outputs := r.s.Outputs()
	if len(outputs) == 0 || outputs[0].DataType != ort.TensorElementDataTypeFloat32 {
		return fmt.Errorf("首个 CTC 输出必须是 float32 张量")
	}
	shape := outputs[0].Shape
	if len(shape) != 2 && len(shape) != 3 {
		return fmt.Errorf("CTC 输出形状 %v，预期 [T,C] 或 [1,T,C]", shape)
	}
	classCount := shape[len(shape)-1]
	if classCount == -1 {
		// 类别维未写入模型元数据时，用一次推理读取实际维度。
		const probeWidth = 320
		width := int64(probeWidth)
		inputShape := r.s.Inputs()[0].Shape
		if len(inputShape) == 4 && inputShape[3] > 0 {
			width = inputShape[3]
		}
		actualShape, _, err := r.Run(r.Name, []int64{1, 3, RecInputHeight, width}, make([]float32, 3*RecInputHeight*width))
		if err != nil {
			return fmt.Errorf("读取动态 CTC 类别维: %w", err)
		}
		if len(actualShape) != len(shape) {
			return fmt.Errorf("CTC 实际输出形状 %v 与声明 %v 不兼容", actualShape, shape)
		}
		classCount = actualShape[len(actualShape)-1]
	}
	// CTC 解码在字典前保留 blank，末尾另加空格类。
	const specialClasses = 2
	if expected := int64(dictSize + specialClasses); classCount != expected {
		return fmt.Errorf("CTC 输出有 %d 个类别，字典 %d 项加 blank 和空格需要 %d 个类别", classCount, dictSize, expected)
	}
	return nil
}

// Models 懒加载 OCR 模型与识别字典，默认使用 PP-OCRv6 medium 及其字典。
type Models struct {
	Dir        string
	RecFile    string
	RecDict    string
	DetFile    string
	CPUProfile bool // 首次加载前由批量评测设置

	once      sync.Once
	loaderErr error
	Det, Cls  *Runner
	DocOri    *Runner // 文档方向分类（可选，缺省时 fail closed 不旋转）
	Rec       *pipeline.RecModel
}

// NewModels 创建按需加载的模型集合。
func NewModels(dir string) *Models { return &Models{Dir: dir} }

// WithRec 覆盖 rec 模型与字典文件名（A/B 评测用）。
func (m *Models) WithRec(file, dict string) *Models {
	if file != "" {
		m.RecFile = file
	}
	if dict != "" {
		m.RecDict = dict
	}
	return m
}

// WithDet 覆盖 det 模型文件名（A/B 评测用）。
func (m *Models) WithDet(file string) *Models {
	if file != "" {
		m.DetFile = file
	}
	return m
}

// Load 首次调用时加载全部模型；失败结果会被缓存。
func (m *Models) Load() error {
	m.once.Do(func() {
		files := map[string]string{
			// 默认 det = PP-OCRv6_medium_det（59MB，PaddleOCR v6 三档中
			// 精度最高档）：90 份本地证件实测校验通过 30/90（v4 mobile 为
			// 21/90），姓名 +3；代价是每份约 +0.8s、镜像 +56MB。
			// 备选（WithDet 切换）：ch_PP-OCRv4_det_mobile.onnx（4.7MB，
			// 低耗时场景）；官方 DB 参数 thresh 0.2/box 0.45/unclip 1.4 在
			// 本集上反而比现行参数差（见 det 模型切换评测记录）。
			"det": "PP-OCRv6_medium_det.onnx",
			"cls": "ch_ppocr_mobile_v2.0_cls_mobile.onnx",
			// 默认 rec = PP-OCRv6_medium：变音符号正确、多语种覆盖、体积性能好；
			// 已知取舍是该模型不输出词间空格。
			// 备选（WithRec 切换）：
			//   latin_PP-OCRv5：空格+变音+姓名最佳（ppocrv5_latin_rec.onnx /
			//                   ppocrv5_latin_dict.txt）
			//   en_PP-OCRv4/v5：空格稳定、无变音
			//   ppocrv6_tiny/small：4.3/20MB，精度 73.5/81.3
			"rec": "ppocrv6_medium_rec.onnx",
		}
		if m.RecFile != "" {
			files["rec"] = m.RecFile
		}
		if m.DetFile != "" {
			files["det"] = m.DetFile
		}
		dictFile := "ppocrv6_dict.txt"
		if m.RecDict != "" {
			dictFile = m.RecDict
		}
		for _, f := range files {
			if _, err := os.Stat(filepath.Join(m.Dir, f)); err != nil {
				m.loaderErr = fmt.Errorf("模型文件缺失 %s（目录 %s）: %w", f, m.Dir, err)
				return
			}
		}
		raw, err := os.ReadFile(filepath.Join(m.Dir, dictFile))
		if err != nil {
			m.loaderErr = fmt.Errorf("读取字典 %s: %w", dictFile, err)
			return
		}
		var dict []string
		for _, line := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
			entry := strings.TrimRight(line, "\r")
			if entry == "" {
				m.loaderErr = fmt.Errorf("字典 %s 第 %d 行为空", dictFile, len(dict)+1)
				return
			}
			dict = append(dict, entry)
		}
		recRunner, err := m.OpenRunner(filepath.Join(m.Dir, files["rec"]))
		if err != nil {
			m.loaderErr = err
			return
		}
		defer func() {
			if m.Rec == nil {
				recRunner.Close()
			}
		}()
		if err := ValidateRecDictionary(recRunner, len(dict)); err != nil {
			m.loaderErr = fmt.Errorf("识别模型 %s 与字典 %s 校验失败: %w", files["rec"], dictFile, err)
			return
		}
		if m.Det, err = m.OpenRunner(filepath.Join(m.Dir, files["det"])); err != nil {
			m.loaderErr = err
			return
		}
		if m.Cls, err = m.OpenRunner(filepath.Join(m.Dir, files["cls"])); err != nil {
			m.loaderErr = err
			return
		}
		// 文档方向分类模型（生产必需）：存在则作为判向主判据；缺失时告警，
		// 判向退化为“证据不足即按 0° + 标记不确定”的封闭失败。
		docOriPath := filepath.Join(m.Dir, "doc_ori.onnx")
		noDocOri := os.Getenv("OCR_NO_DOC_ORI") != "" || os.Getenv("OCR_LAB_NO_DOC_ORI") != ""
		if _, statErr := os.Stat(docOriPath); statErr == nil && !noDocOri {
			if m.DocOri, err = m.OpenRunner(docOriPath); err != nil {
				m.loaderErr = err
				return
			}
		} else if noDocOri {
			log.Printf("警告：已禁用 doc-ori，方向判向走降级路径（仅供兜底测试）")
		} else {
			log.Printf("警告：缺少 %s，方向判向降级为启发式（不可靠，生产环境应补齐模型）", docOriPath)
		}
		m.Rec = &pipeline.RecModel{
			Runner: recRunner, InputName: recRunner.Name, InputHeight: RecInputHeight, Dictionary: dict,
		}
	})
	return m.loaderErr
}

// OpenDocOri 打开模型目录下的文档方向分类模型（doc_ori.onnx），
// 供大模型 OCR 复用作方向归一前置。
func OpenDocOri(dir string) (*Runner, error) {
	return NewModels(dir).OpenRunner(filepath.Join(dir, "doc_ori.onnx"))
}

// DefaultModelDir 返回常规模型目录候选。
func DefaultModelDir() string {
	if _, err := os.Stat("models/ppocr"); err == nil {
		return "models/ppocr"
	}
	exe, err := os.Executable()
	if err == nil {
		cand := filepath.Join(filepath.Dir(exe), "models", "ppocr")
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand
		}
	}
	return "models/ppocr"
}
