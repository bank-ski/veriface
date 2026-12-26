package infra

import (
	"context"
	"errors"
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

// ExtractFacePortrait 从证件图提取人脸剪裁图与嵌入；旧档案首次人证比对时
// 用于把证件人像与人脸向量回填到独立字段。
func (e *CoreEngine) ExtractFacePortrait(_ context.Context, image []byte) ([]float32, []byte, error) {
	embedding, portrait, _, err := e.Face.ExtractPortrait(image)
	if err != nil {
		return nil, nil, err
	}
	if len(embedding) == 0 || len(portrait) == 0 {
		return nil, nil, errors.New("未检测到人脸")
	}
	return embedding, portrait, nil
}
