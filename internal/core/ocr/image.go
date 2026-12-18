package ocr

import (
	"bytes"
	_ "golang.org/x/image/webp"
	"image"
	"image/jpeg"
	_ "image/png"
)

// IsPortrait reports whether an encoded image is taller than it is wide.
func IsPortrait(raw []byte) bool {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return false
	}
	b := img.Bounds()
	return b.Dy() > b.Dx()
}

// RotateImage rotates an encoded JPEG/PNG/WebP image clockwise by 90 or 270
// degrees and returns JPEG bytes. Other angles return the input unchanged.
// EXIF orientation is not interpreted anywhere in the OCR pipeline; the caller rotates the decoded pixels.
func RotateImage(raw []byte, degrees int) ([]byte, error) {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	src := img.Bounds()
	w, h := src.Dx(), src.Dy()
	var dst *image.RGBA
	switch degrees % 360 {
	case 90:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(h-1-y, x, img.At(src.Min.X+x, src.Min.Y+y))
			}
		}
	case 270:
		dst = image.NewRGBA(image.Rect(0, 0, h, w))
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dst.Set(y, w-1-x, img.At(src.Min.X+x, src.Min.Y+y))
			}
		}
	default:
		return raw, nil
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
