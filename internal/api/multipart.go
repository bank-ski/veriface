package api

import (
	"mime/multipart"
	"net/http"
	"os"
	"strings"

	"veriface/internal/domain"
)

// MaxImageBytes 复刻 C# 10MB 上传上限。
const MaxImageBytes = 10 * 1024 * 1024

// multipartFile 包装 *multipart.FileHeader。
type multipartFile struct {
	header *multipart.FileHeader
}

// normalizeContentType 复刻 C# ReadImageFileAsync：仅接受 jpeg/jpg/png，jpg 归一为 jpeg。
func normalizeContentType(contentType string) (string, bool) {
	trimmed := strings.ToLower(strings.TrimSpace(contentType))
	switch trimmed {
	case "image/jpeg":
		return "image/jpeg", true
	case "image/jpg":
		return "image/jpeg", true
	case "image/png":
		return "image/png", true
	}
	return "", false
}

// readImage 复刻 C# ReadImageFileAsync：存在、≤10MB、jpeg/jpg/png（jpg 归一 jpeg）。
// 文件部位的 Content-Type 不可作为唯一依据：Go multipart.CreateFormFile 以及部分
// 客户端会固定声明 application/octet-stream。头部不可识别时按字节签名判定，
// 与 idswyft 的 validateFileType、CPay 的 ValidImage 保持一致。
func readImage(file *multipartFile) ([]byte, string, *domain.APIError) {
	if file == nil || file.header == nil || file.header.Size <= 0 || file.header.Size > MaxImageBytes {
		return nil, "", domain.NewError("IDENTITY_INVALID")
	}
	opened, err := file.header.Open()
	if err != nil {
		return nil, "", domain.NewError("IDENTITY_INVALID")
	}
	defer opened.Close()
	data := make([]byte, file.header.Size)
	if _, err := readFull(opened, data); err != nil {
		return nil, "", domain.NewError("IDENTITY_INVALID")
	}
	contentType, ok := normalizeContentType(file.header.Header.Get("Content-Type"))
	if !ok {
		contentType, ok = normalizeContentType(http.DetectContentType(data))
	}
	if !ok {
		return nil, "", domain.NewError("IDENTITY_INVALID")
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

// parseMultipart 解析 multipart 请求体（正反面各 10MB，另留 1MB 表单余量）。
func parseMultipart(w http.ResponseWriter, r *http.Request) (map[string][]string, map[string]*multipartFile, *domain.APIError) {
	form, allFiles, apiErr := parseMultipartAll(w, r, 2*MaxImageBytes+1<<20, MaxImageBytes)
	if apiErr != nil {
		return nil, nil, apiErr
	}
	files := map[string]*multipartFile{}
	for key, headers := range allFiles {
		if len(headers) > 0 {
			files[key] = headers[0]
		}
	}
	return form, files, nil
}

// parseMultipartAll 解析 multipart 并保留同名文件列表的到达顺序（活体动作帧依赖顺序）。
func parseMultipartAll(w http.ResponseWriter, r *http.Request, maxBody, memory int64) (map[string][]string, map[string][]*multipartFile, *domain.APIError) {
	if !strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "multipart/form-data") {
		return nil, nil, domain.NewError("IDENTITY_INVALID")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	if err := r.ParseMultipartForm(memory); err != nil {
		return nil, nil, domain.NewError("IDENTITY_INVALID")
	}
	form := map[string][]string{}
	if r.MultipartForm != nil {
		for key, values := range r.MultipartForm.Value {
			form[key] = values
		}
	}
	files := map[string][]*multipartFile{}
	if r.MultipartForm != nil {
		for key, fileHeaders := range r.MultipartForm.File {
			for _, header := range fileHeaders {
				files[key] = append(files[key], &multipartFile{header: header})
			}
		}
	}
	return form, files, nil
}

func formValue(form map[string][]string, key string) string {
	if values, ok := form[key]; ok && len(values) > 0 {
		return values[0]
	}
	return ""
}
