//go:build goexperiment.simd

package imageutil

import "simd"

func addScaled(dst, src []float64, weight float64) {
	vl := simd.BroadcastFloat64s(0).Len()
	w := simd.BroadcastFloat64s(weight)
	i := 0
	for ; i+vl <= len(dst); i += vl {
		dv := simd.LoadFloat64s(dst[i:])
		sv := simd.LoadFloat64s(src[i:])
		dv.Add(sv.Mul(w)).Store(dst[i:])
	}
	for ; i < len(dst); i++ {
		dst[i] += src[i] * weight
	}
}
