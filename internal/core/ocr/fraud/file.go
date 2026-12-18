package fraud

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"regexp"
	"strings"
)

// FileFeatures 是文件/容器信号的可解释特征。
type FileFeatures struct {
	Format          string
	HasExif         bool
	Software        string
	HasXmp          bool
	JpegQuality     *int
	ContainerChunks []string
}

var editorSoftware = regexp.MustCompile(`(?i)photoshop|gimp|lightroom|pixelmator|affinity|paint|pixlr|snapseed|meitu|美图|canva|illustrator|screenshot|截图|editor`)

// IJG 标准亮度量化表（zigzag 顺序），用于反推 JPEG 质量估计。
var stdLumZigzag = [64]int{
	16, 11, 12, 14, 12, 10, 16, 14, 13, 14, 18, 17, 16, 19, 24, 40,
	26, 24, 22, 22, 24, 49, 35, 37, 29, 40, 58, 51, 61, 60, 57, 51,
	56, 55, 64, 72, 92, 78, 64, 68, 87, 69, 55, 56, 80, 109, 81, 87,
	95, 98, 103, 104, 103, 62, 77, 113, 121, 112, 100, 120, 92, 101, 103, 99,
}

// AnalyzeFile 产出文件/容器检查项。
func AnalyzeFile(raw []byte) []Check {
	f := ExtractFile(raw)
	sw := "-"
	if f.Software != "" {
		sw = f.Software
	}
	q := "-"
	if f.JpegQuality != nil {
		q = fmt.Sprintf("%d", *f.JpegQuality)
	}
	checks := []Check{{
		Key: "file_format", Label: "文件格式/元数据", Status: StatusInfo,
		Detail: fmt.Sprintf("format=%s; exif=%v; xmp=%v; software=%s; jpegQuality=%s",
			f.Format, f.HasExif, f.HasXmp, sw, q),
	}}
	if f.Format == "jpeg" && f.JpegQuality != nil {
		v := *f.JpegQuality
		if v < 75 {
			checks = append(checks, Check{Key: "jpeg_quality", Label: "JPEG 压缩质量", Status: StatusWarn,
				Detail: fmt.Sprintf("估计质量 %d（偏低，可能经过二次压缩/转发）", v),
				Score:  float64(int((1-float64(v)/100)*100+0.5)) / 100})
		} else {
			checks = append(checks, Check{Key: "jpeg_quality", Label: "JPEG 压缩质量", Status: StatusPass,
				Detail: fmt.Sprintf("估计质量 %d", v)})
		}
	}
	if f.Software != "" {
		if editorSoftware.MatchString(f.Software) {
			checks = append(checks, Check{Key: "metadata_software", Label: "EXIF 软件标记", Status: StatusWarn,
				Detail: "检测到编辑/截图软件标记: " + f.Software})
		} else {
			checks = append(checks, Check{Key: "metadata_software", Label: "EXIF 软件标记", Status: StatusInfo,
				Detail: "Software: " + f.Software})
		}
	} else {
		checks = append(checks, Check{Key: "metadata_software", Label: "EXIF 软件标记", Status: StatusPass,
			Detail: "未发现软件标记"})
	}
	return checks
}

// ExtractFile 解析 JPEG/PNG/WebP 容器结构；结构异常一律降级为空特征，不 panic。
func ExtractFile(raw []byte) FileFeatures {
	if len(raw) == 0 {
		return FileFeatures{Format: "empty"}
	}
	if isJPEG(raw) {
		return extractJPEG(raw)
	}
	if isPNG(raw) {
		return extractPNG(raw)
	}
	if isWebP(raw) {
		return extractWebP(raw)
	}
	return FileFeatures{Format: "unknown"}
}

func isJPEG(d []byte) bool {
	return len(d) >= 3 && d[0] == 0xFF && d[1] == 0xD8 && d[2] == 0xFF
}

func isPNG(d []byte) bool {
	return len(d) >= 8 && d[0] == 0x89 && d[1] == 'P' && d[2] == 'N' && d[3] == 'G' &&
		d[4] == 0x0D && d[5] == 0x0A && d[6] == 0x1A && d[7] == 0x0A
}

func isWebP(d []byte) bool {
	return len(d) >= 12 && string(d[0:4]) == "RIFF" && string(d[8:12]) == "WEBP"
}

func extractJPEG(raw []byte) FileFeatures {
	f := FileFeatures{Format: "jpeg"}
	i := 2
	for i < len(raw) {
		if raw[i] != 0xFF {
			i++
			continue
		}
		for i < len(raw) && raw[i] == 0xFF {
			i++
		}
		if i >= len(raw) {
			break
		}
		marker := raw[i]
		i++
		if marker == 0x00 {
			continue
		}
		if marker == 0xD8 || marker == 0xD9 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			continue
		}
		if i+2 > len(raw) {
			break
		}
		segLen := int(raw[i])<<8 | int(raw[i+1])
		if segLen < 2 || i+segLen > len(raw) {
			break
		}
		payload := i + 2
		payloadLen := segLen - 2
		f.ContainerChunks = append(f.ContainerChunks, fmt.Sprintf("%02X", marker))
		switch marker {
		case 0xE1:
			if payloadLen >= 6 && string(raw[payload:payload+6]) == "Exif\x00\x00" {
				f.HasExif = true
				if sw := tiffSoftware(raw[payload+6 : payload+payloadLen]); sw != "" && f.Software == "" {
					f.Software = sw
				}
			} else if payloadLen >= 29 && bytes.HasPrefix(raw[payload:], []byte("http://ns.adobe.com/xap/1.0/")) {
				f.HasXmp = true
			}
		case 0xDB:
			if f.JpegQuality == nil {
				f.JpegQuality = parseDQTQuality(raw[payload : payload+payloadLen])
			}
		}
		i += segLen
		if marker == 0xDA {
			break
		}
	}
	return f
}

func parseDQTQuality(payload []byte) *int {
	var first, zero []int
	p := 0
	for p < len(payload) {
		info := payload[p]
		p++
		pq := (info >> 4) & 0xF
		tq := info & 0xF
		need := 64
		if pq == 1 {
			need = 128
		}
		if p+need > len(payload) {
			break
		}
		table := make([]int, 64)
		for k := 0; k < 64; k++ {
			if pq == 1 {
				table[k] = int(payload[p+k*2])<<8 | int(payload[p+k*2+1])
			} else {
				table[k] = int(payload[p+k])
			}
		}
		if first == nil {
			first = table
		}
		if tq == 0 && zero == nil {
			zero = table
		}
		p += need
	}
	use := zero
	if use == nil {
		use = first
	}
	if use == nil {
		return nil
	}
	q := estimateQuality(use)
	return &q
}

func estimateQuality(table []int) int {
	bestQ := 0
	bestErr := int64(1<<62 - 1)
	for q := 1; q <= 100; q++ {
		scale := 200 - 2*q
		if q < 50 {
			scale = 5000 / q
		}
		var err int64
		for k := 0; k < 64; k++ {
			exp := (stdLumZigzag[k]*scale + 50) / 100
			if exp < 1 {
				exp = 1
			}
			if exp > 255 {
				exp = 255
			}
			d := exp - table[k]
			if d < 0 {
				d = -d
			}
			err += int64(d)
		}
		if err < bestErr {
			bestErr = err
			bestQ = q
		}
	}
	return bestQ
}

func extractPNG(raw []byte) FileFeatures {
	f := FileFeatures{Format: "png"}
	p := 8
	for p+12 <= len(raw) {
		length := int64(raw[p])<<24 | int64(raw[p+1])<<16 | int64(raw[p+2])<<8 | int64(raw[p+3])
		if length < 0 || int64(p)+12+length > int64(len(raw)) {
			break
		}
		typ := string(raw[p+4 : p+8])
		f.ContainerChunks = append(f.ContainerChunks, typ)
		data := p + 8
		end := data + int(length)
		switch typ {
		case "eXIf":
			f.HasExif = true
		case "tEXt", "iTXt":
			if nul := bytes.IndexByte(raw[data:end], 0); nul >= 0 {
				kw := string(raw[data : data+nul])
				if strings.EqualFold(kw, "Software") {
					if typ == "tEXt" {
						f.Software = strings.TrimSpace(string(raw[data+nul+1 : end]))
					} else {
						// keyword\0 compressionFlag compressionMethod languageTag\0 translatedKeyword\0 text
						pos := data + nul + 3
						if pos <= end {
							if langEnd := bytes.IndexByte(raw[pos:end], 0); langEnd >= 0 {
								pos = pos + langEnd + 1
								if trEnd := bytes.IndexByte(raw[pos:end], 0); trEnd >= 0 {
									f.Software = strings.TrimSpace(string(raw[pos+trEnd+1 : end]))
								}
							}
						}
					}
				}
			}
		}
		p += 12 + int(length)
		if typ == "IEND" {
			break
		}
	}
	return f
}

func extractWebP(raw []byte) FileFeatures {
	f := FileFeatures{Format: "webp"}
	p := 12
	for p+8 <= len(raw) {
		fourcc := string(raw[p : p+4])
		length := int(int32(binary.LittleEndian.Uint32(raw[p+4 : p+8])))
		f.ContainerChunks = append(f.ContainerChunks, fourcc)
		data := p + 8
		if length < 0 || int64(data)+int64(length) > int64(len(raw)) {
			break
		}
		switch fourcc {
		case "EXIF":
			f.HasExif = true
			tiff := raw[data : data+length]
			if len(tiff) >= 6 && string(tiff[:6]) == "Exif\x00\x00" {
				tiff = tiff[6:]
			}
			if sw := tiffSoftware(tiff); sw != "" {
				f.Software = sw
			}
		case "XMP ":
			f.HasXmp = true
		}
		step := length + (length & 1)
		p = data + step
	}
	return f
}

// tiffSoftware 从 EXIF TIFF 的 IFD0 读 Software 标签（0x0131）；异常返回空串。
func tiffSoftware(tiff []byte) (out string) {
	defer func() {
		if recover() != nil {
			out = ""
		}
	}()
	if len(tiff) < 8 {
		return ""
	}
	le := tiff[0] == 'I' && tiff[1] == 'I'
	be := tiff[0] == 'M' && tiff[1] == 'M'
	if !le && !be {
		return ""
	}
	u16 := func(o int) uint16 {
		if le {
			return uint16(tiff[o]) | uint16(tiff[o+1])<<8
		}
		return uint16(tiff[o])<<8 | uint16(tiff[o+1])
	}
	u32 := func(o int) uint32 {
		if le {
			return uint32(tiff[o]) | uint32(tiff[o+1])<<8 | uint32(tiff[o+2])<<16 | uint32(tiff[o+3])<<24
		}
		return uint32(tiff[o])<<24 | uint32(tiff[o+1])<<16 | uint32(tiff[o+2])<<8 | uint32(tiff[o+3])
	}
	ifd := int(u32(4))
	if ifd < 8 || ifd+2 > len(tiff) {
		return ""
	}
	n := int(u16(ifd))
	for e := 0; e < n; e++ {
		p := ifd + 2 + e*12
		if p+12 > len(tiff) {
			break
		}
		if u16(p) != 0x0131 {
			continue
		}
		if u16(p+2) != 2 {
			return ""
		}
		count := int(u32(p + 4))
		if count <= 0 {
			return ""
		}
		off := p + 8
		if count > 4 {
			off = int(u32(p + 8))
		}
		if off < 0 || off+count > len(tiff) {
			return ""
		}
		if count > 256 {
			count = 256
		}
		return strings.TrimSpace(strings.TrimRight(string(tiff[off:off+count]), "\x00"))
	}
	return ""
}
