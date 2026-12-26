package api

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"testing"
)

func TestReadImageAcceptsOctetStream(t *testing.T) {
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	// CreateFormFile 固定写入 application/octet-stream，与 cpay-api 的上传方式一致。
	part, err := writer.CreateFormFile("front", "front.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(pngBytes()); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/api/v2/identities/documents", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	_, files, apiErr := parseMultipart(httptest.NewRecorder(), request)
	if apiErr != nil {
		t.Fatalf("parseMultipart: %v", apiErr)
	}
	if _, contentType, apiErr := readImage(files["front"]); apiErr != nil || contentType != "image/png" {
		t.Fatalf("octet-stream 应按字节签名识别为 png: %q %v", contentType, apiErr)
	}
}
