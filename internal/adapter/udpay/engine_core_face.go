package udpay

import (
	"context"
	"errors"
)

// ExtractFaceEmbedding 从单张图片抽取人脸嵌入；直连 idswyft 档案时用于
// 解密证件照/认证照后实时比对（idswyft 不持久化人脸向量）。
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
