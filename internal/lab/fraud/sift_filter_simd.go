//go:build goexperiment.simd

package fraud

import "simd"

func simdWidth() int {
	return simd.BroadcastFloat32s(0).Len()
}

func blurRows(dst, src []float32, w, h int, k []float32, repeat bool) {
	vl := simdWidth()
	r := (len(k) - 1) / 2
	pad := make([]float32, w+2*r)
	for y := 0; y < h; y++ {
		row := src[y*w : y*w+w]
		for i := 0; i < r; i++ {
			pad[i] = row[mirrorIndex(i-r, w, repeat)]
		}
		copy(pad[r:r+w], row)
		for i := 0; i < r; i++ {
			pad[r+w+i] = row[mirrorIndex(w+i, w, repeat)]
		}
		out := dst[y*w : y*w+w]
		x := 0
		for ; x+vl <= w; x += vl {
			acc := simd.BroadcastFloat32s(0)
			for j, c := range k {
				v := simd.LoadFloat32s(pad[x+j : x+j+vl])
				acc = acc.Add(v.Mul(simd.BroadcastFloat32s(c)))
			}
			acc.Store(out[x : x+vl])
		}
		for ; x < w; x++ {
			var v float32
			for j, c := range k {
				v += pad[x+j] * c
			}
			out[x] = v
		}
	}
}

func blurCols(dst, src []float32, w, h int, k []float32, repeat bool) {
	vl := simdWidth()
	r := (len(k) - 1) / 2
	rows := make([]int, len(k))
	for y := 0; y < h; y++ {
		out := dst[y*w : y*w+w]
		for i := range out {
			out[i] = 0
		}
		for j := range k {
			rows[j] = mirrorIndex(y+j-r, h, repeat) * w
		}
		for j, c := range k {
			srow := src[rows[j] : rows[j]+w]
			cv := simd.BroadcastFloat32s(c)
			x := 0
			for ; x+vl <= w; x += vl {
				a := simd.LoadFloat32s(out[x : x+vl])
				b := simd.LoadFloat32s(srow[x : x+vl])
				a = a.Add(b.Mul(cv))
				a.Store(out[x : x+vl])
			}
			for ; x < w; x++ {
				out[x] += srow[x] * c
			}
		}
	}
}

func subSlices(dst, a, b []float32) {
	vl := simdWidth()
	i := 0
	for ; i+vl <= len(dst); i += vl {
		av := simd.LoadFloat32s(a[i : i+vl])
		bv := simd.LoadFloat32s(b[i : i+vl])
		av.Sub(bv).Store(dst[i : i+vl])
	}
	for ; i < len(dst); i++ {
		dst[i] = a[i] - b[i]
	}
}

func multiplySlices(dst, a, b []float32) {
	vl := simdWidth()
	i := 0
	for ; i+vl <= len(dst); i += vl {
		av := simd.LoadFloat32s(a[i : i+vl])
		bv := simd.LoadFloat32s(b[i : i+vl])
		av.Mul(bv).Store(dst[i : i+vl])
	}
	for ; i < len(dst); i++ {
		dst[i] = a[i] * b[i]
	}
}

func descriptorDist2(a, b []float32) float64 {
	vl := simdWidth()
	acc := simd.BroadcastFloat32s(0)
	i := 0
	for ; i+vl <= len(a); i += vl {
		av := simd.LoadFloat32s(a[i : i+vl])
		bv := simd.LoadFloat32s(b[i : i+vl])
		d := av.Sub(bv)
		acc = acc.Add(d.Mul(d))
	}
	var buf [16]float32
	acc.Store(buf[:vl])
	var sum float64
	for j := 0; j < vl; j++ {
		sum += float64(buf[j])
	}
	for ; i < len(a); i++ {
		diff := float64(a[i] - b[i])
		sum += diff * diff
	}
	return sum
}
