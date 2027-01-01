package infra

import (
	"context"
	"errors"

	"veriface/internal/core/face"
	"veriface/internal/domain"
)

// ExtractFaceEmbedding 从单张图片抽取人脸嵌入；旧档案没有保存人脸向量时
// 用于解密参考照后实时比对。
func (e *CoreEngine) ExtractFaceEmbedding(_ context.Context, image []byte) ([]float32, error) {
	embedding, _, err := e.Face.Extract(image)
	if err != nil {
		return nil, err
	}
	if len(embedding) == 0 {
		return nil, errors.New("未检测到人脸")
	}
	return embedding, nil
}

// ExtractFacePortrait 从单张人脸图片提取人脸剪裁图与嵌入；未检出可用人脸时返回 APIError。
func (e *CoreEngine) ExtractFacePortrait(_ context.Context, image []byte) ([]float32, []byte, error) {
	embedding, portrait, _, err := e.Face.ExtractPortrait(image)
	if err != nil {
		var detail *face.Error
		if errors.As(err, &detail) && (detail.Code == face.CodeNoFace || detail.Code == face.CodeLowQuality) {
			return nil, nil, domain.NewError("FACE_DEMO_NO_FACE")
		}
		return nil, nil, err
	}
	if len(embedding) == 0 || len(portrait) == 0 {
		return nil, nil, domain.NewError("FACE_DEMO_NO_FACE")
	}
	return embedding, portrait, nil
}
