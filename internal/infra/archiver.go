package infra

import (
	"log/slog"

	"veriface/internal/core/imageutil"
)

// Archiver 实现 app.Archiver 端口：把上传的证件图换成归档规格：长边超 1280
// 缩到 1280、JPEG 质量 90（见 imageutil.ArchiveJPEG）。
// 图片解不开、编码失败或压完没有变小时保留上传原图：压缩只是体积优化，不能阻断请求。
type Archiver struct{}

// NewArchiver 构造证件图归档器。
func NewArchiver() *Archiver { return &Archiver{} }

// Archive 返回归档规格的图片与 Content-Type。
func (Archiver) Archive(data []byte, contentType string) ([]byte, string) {
	archived, err := imageutil.ArchiveJPEG(data)
	if err != nil {
		slog.Warn("证件图归档处理失败，保留原图", "err", err)
		return data, contentType
	}
	if len(archived) >= len(data) {
		return data, contentType
	}
	return archived, "image/jpeg"
}
