//go:build !goexperiment.simd

package imageutil

func addScaled(dst, src []float64, weight float64) {
	for i := range dst {
		dst[i] += src[i] * weight
	}
}
