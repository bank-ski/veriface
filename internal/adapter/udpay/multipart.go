package udpay

import (
	"mime"
	"mime/multipart"
	"net/http"
	"os"
)

// multipartFile 包装 *multipart.FileHeader。
type multipartFile struct {
	header *multipart.FileHeader
}

// readImage 复刻 C# ReadImageFileAsync：存在、≤10MB、jpeg/jpg/png（jpg 归一 jpeg）。
// 文件部位的 Content-Type 不可作为唯一依据：Go multipart.CreateFormFile 以及部分
// 客户端会固定声明 application/octet-stream。头部不可识别时按字节签名判定，
// 与 idswyft 的 validateFileType、CPay 的 ValidImage 保持一致。
func readImage(file *multipartFile) ([]byte, string, *APIError) {
	if file == nil || file.header == nil || file.header.Size <= 0 || file.header.Size > MaxImageBytes {
		return nil, "", NewError("IDENTITY_INVALID")
	}
	opened, err := file.header.Open()
	if err != nil {
		return nil, "", NewError("IDENTITY_INVALID")
	}
	defer opened.Close()
	data := make([]byte, file.header.Size)
	if _, err := readFull(opened, data); err != nil {
		return nil, "", NewError("IDENTITY_INVALID")
	}
	contentType, ok := normalizeContentType(file.header.Header.Get("Content-Type"))
	if !ok {
		contentType, ok = normalizeContentType(http.DetectContentType(data))
	}
	if !ok {
		return nil, "", NewError("IDENTITY_INVALID")
	}
	return data, contentType, nil
}

func readFull(file multipart.File, data []byte) (int, error) {
	total := 0
	for total < len(data) {
		read, err := file.Read(data[total:])
		total += read
		if err != nil {
			if read > 0 && total == len(data) {
				return total, nil
			}
			return total, err
		}
	}
	return total, nil
}

func statFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	return info, nil
}

var _ = mime.TypeByExtension
