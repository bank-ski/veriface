package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"strings"

	"veriface/internal/core/ocr/onnx/brazil"
	"veriface/internal/core/ocr/onnx/pipeline"
)

// reportStat 报告头部统计。
type reportStat struct {
	total, nameOK, cpfHit, cpfValid, dobOK, dobTruth, mrz int
}

// jpegDataURLQuality 指定质量编码为 data URL。
func jpegDataURLQuality(img image.Image, q int) string {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: q}); err != nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func writeFileString(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

func cpfValid(v string) bool { return brazil.ValidCPF(v) }

// reportItem 全量评测报告中的一条样本。
type reportItem struct {
	Type, ID string
	// 图片（data URL，JPEG 缩略，点击放大）
	Orig, Oriented, Overlay string
	// 字段
	Fields map[string]string
	// 真值对照
	WantName, WantCPF, WantDOB string
	NameOK, CPFOK, DOBOK       bool
	CPFValid                   bool
	MRZValid                   bool
	Verdict, Detail            string
}

var (
	reportMode  bool
	reportItems []reportItem
)

// thumbJPEG 缩略到指定宽度并编码为 data URL（报告体积控制）。
func thumbJPEG(img *image.NRGBA, width int) string {
	if img == nil {
		return ""
	}
	h := int(float64(img.Rect.Dy())*float64(width)/float64(img.Rect.Dx()) + 0.5)
	if h < 1 {
		return ""
	}
	return jpegDataURLQuality(pipeline.ResizeExact(img, width, h), 55)
}

// collectReport 在评测时收集一条样本的展示数据（含原图、方向归一图与文本框缩略图）。
func collectReport(typ, id string, s *session, res evalResult, t truthRow) {
	sd := s.front
	if sd == nil || sd.orig == nil {
		return
	}
	item := reportItem{
		Type: typ, ID: id,
		Orig:     thumbJPEG(sd.orig, 320),
		Oriented: thumbJPEG(sd.oriented, 320),
		Fields:   s.docFields,
		WantName: t.Name, WantCPF: t.CPF, WantDOB: t.DOB,
		NameOK: res.NameOK, CPFOK: res.CPF != "" && res.CPF == t.CPF,
		DOBOK:   res.DOBOK,
		Verdict: res.Verdict, Detail: res.Detail,
	}
	if res.CPF != "" {
		item.CPFValid = cpfValid(res.CPF)
	}
	if mrz, ok := s.fields["mrz"].(map[string]any); ok {
		item.MRZValid, _ = mrz["valid"].(bool)
	}
	if sd.oriented != nil && len(sd.lines) > 0 {
		item.Overlay = thumbJPEG(overlayQuads(sd.preview, textBoxes(sd.lines), nil, colGreen), 320)
	}
	reportItems = append(reportItems, item)
}

// writeReport 生成单文件 HTML（图片内嵌 base64，本地查看，勿外传）。
func writeReport(path string, stats map[string]*reportStat) error {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="zh-CN"><head><meta charset="utf-8">
<title>veriface 全量识别报告</title>
<style>
:root{--bd:#e3e6eb;--muted:#6b7280;--ok:#16a34a;--bad:#dc2626}
*{box-sizing:border-box}
body{margin:0;font:14px/1.5 -apple-system,"PingFang SC",Segoe UI,sans-serif;background:#f6f7f9;color:#111}
header{position:sticky;top:0;background:#fff;border-bottom:1px solid var(--bd);padding:12px 18px;z-index:5}
h1{font-size:16px;margin:0 0 8px}
.stats{display:flex;gap:18px;flex-wrap:wrap;color:var(--muted);font-size:13px}
.stats b{color:#111}
main{padding:14px 18px;display:grid;gap:12px}
.card{background:#fff;border:1px solid var(--bd);border-radius:10px;padding:10px;display:grid;grid-template-columns:390px 1fr;gap:12px}
.thumbs{display:grid;grid-template-columns:1fr 1fr;gap:6px}
figure{margin:0}
figure img{width:100%;border-radius:6px;border:1px solid var(--bd);cursor:zoom-in;display:block}
figcaption{font-size:11px;color:var(--muted);text-align:center;margin-top:2px}
.ovl{display:none}
.card.show-ovl .ovl{display:block}
.card.show-ovl .ovl-off{display:none}
.right{display:flex;flex-direction:column;gap:8px}
.head{display:flex;gap:8px;align-items:center;flex-wrap:wrap}
.tag{font-size:12px;padding:1px 8px;border-radius:99px;background:#eef2ff;color:#3730a3}
.badge{font-size:12px;padding:1px 8px;border-radius:99px}
.b-ok{background:#dcfce7;color:var(--ok)}
.b-bad{background:#fee2e2;color:var(--bad)}
.b-warn{background:#fef9c3;color:#a16207}
.fields{display:grid;grid-template-columns:repeat(auto-fill,minmax(210px,1fr));gap:6px}
.f{border:1px solid var(--bd);border-radius:8px;padding:6px 8px}
.f .k{font-size:11px;color:var(--muted)}
.f .v{font-weight:600;word-break:break-all}
.mono{font-family:ui-monospace,Menlo,monospace}
.note{font-size:12px;color:var(--muted)}
label.t{font-size:12px;color:var(--muted);user-select:none}
#zoom{position:fixed;inset:0;background:rgba(0,0,0,.82);display:none;align-items:center;justify-content:center;z-index:20;cursor:zoom-out}
#zoom img{max-width:94vw;max-height:92vh;border-radius:8px}
</style></head><body>`)
	fmt.Fprintf(&b, `<header><h1>veriface 全量识别报告 · %d 个样本（必填：姓名 / CPF；其余为可选字段）</h1><div class="stats">`, len(reportItems))
	for _, typ := range []string{"CIN", "RG", "CNH"} {
		st := stats[typ]
		if st == nil || st.total == 0 {
			continue
		}
		fmt.Fprintf(&b, `<span>%s n=<b>%d</b> 姓名 <b>%d</b> CPF <b>%d</b>（校验过 <b>%d</b>） 出生 <b>%d</b>/<b>%d</b> MRZ <b>%d</b></span>`,
			typ, st.total, st.nameOK, st.cpfHit, st.cpfValid, st.dobOK, st.dobTruth, st.mrz)
	}
	b.WriteString(`</div></header><main>`)
	for _, it := range reportItems {
		nameCls, nameTxt := "b-bad", "姓名 未中"
		if it.NameOK {
			nameCls, nameTxt = "b-ok", "姓名 命中"
		}
		cpfCls, cpfTxt := "b-bad", "CPF 未提取"
		if it.CPFOK {
			cpfCls, cpfTxt = "b-ok", "CPF 命中"
		} else if it.Fields["cpf"] != "" {
			cpfCls, cpfTxt = "b-warn", "CPF 有值但不等"
		}
		chk := "b-warn"
		if it.CPFValid {
			chk = "b-ok"
		}
		fmt.Fprintf(&b, `<div class="card"><div class="left"><div class="thumbs">
<figure><img src="%s" onclick="zoom(this)"><figcaption>原图</figcaption></figure>
<figure><img class="ovl-off" src="%s" onclick="zoom(this)"><figcaption>方向归一</figcaption></figure>
<figure class="ovl"><img src="%s" onclick="zoom(this)"><figcaption>识别标（叠加）</figcaption></figure>
</div>
<label class="t"><input type="checkbox" onchange="this.closest('.card').classList.toggle('show-ovl')"> 显示文本识别框</label>
</div><div class="right">
<div class="head"><span class="tag">%s/%s</span><span class="badge %s">%s</span><span class="badge %s">%s</span><span class="badge %s">CPF 校验位 %s</span>`,
			it.Orig, it.Oriented, it.Overlay,
			it.Type, it.ID, nameCls, nameTxt, cpfCls, cpfTxt, chk, boolTxt(it.CPFValid))
		if it.MRZValid {
			b.WriteString(`<span class="badge b-ok">MRZ 校验通过</span>`)
		}
		b.WriteString(`</div><div class="fields">`)
		for _, f := range [][2]string{
			{"full_name", "姓名"}, {"cpf", "CPF"}, {"sex", "性别"}, {"date_of_birth", "出生日期"},
			{"issue_date", "签发日期"}, {"expiry_date", "过期日期"}, {"issuing_place", "签发地"},
			{"issuing_state", "签发州"}, {"issuing_authority", "签发机关"}, {"document_number", "证件号"},
		} {
			v := it.Fields[f[0]]
			if v == "" {
				v = "—"
			}
			cls := "f"
			if f[0] == "cpf" || f[0] == "full_name" {
				cls += " req"
			}
			fmt.Fprintf(&b, `<div class="%s"><div class="k">%s</div><div class="v">%s</div></div>`, cls, f[1], escHTML(v))
		}
		b.WriteString(`</div><div class="note">`)
		fmt.Fprintf(&b, `校验：%s（%s）`, escHTML(it.Verdict), escHTML(it.Detail))
		if it.WantName != "" {
			fmt.Fprintf(&b, `　｜真值：%s`, escHTML(it.WantName))
		}
		b.WriteString(`</div></div></div>`)
	}
	b.WriteString(`</main><div id="zoom" onclick="this.style.display='none'"><img></div>
<script>
function zoom(el){var z=document.getElementById('zoom');z.querySelector('img').src=el.src;z.style.display='flex';}
document.addEventListener('keydown',function(e){if(e.key==='Escape'){document.getElementById('zoom').style.display='none';}});
</script></body></html>`)
	return writeFileString(path, b.String())
}

func boolTxt(v bool) string {
	if v {
		return "通过"
	}
	return "不通过"
}

func escHTML(s string) string {
	r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;")
	return r.Replace(s)
}
