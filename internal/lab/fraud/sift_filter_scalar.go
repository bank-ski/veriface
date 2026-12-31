//go:build !goexperiment.simd

package fraud

func blurRows(dst, src []float32, w, h int, k []float32, repeat bool) {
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
		for x := 0; x < w; x++ {
			var v float32
			for j, c := range k {
				v += pad[x+j] * c
			}
			out[x] = v
		}
	}
}

func blurCols(dst, src []float32, w, h int, k []float32, repeat bool) {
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
			for x := 0; x < w; x++ {
				out[x] += srow[x] * c
			}
		}
	}
}

func subSlices(dst, a, b []float32) {
	for i := range dst {
		dst[i] = a[i] - b[i]
	}
}

func multiplySlices(dst, a, b []float32) {
	for i := range dst {
		dst[i] = a[i] * b[i]
	}
}

func descriptorDist2(a, b []float32) float64 {
	var d2 float64
	for i := range a {
		diff := float64(a[i] - b[i])
		d2 += diff * diff
	}
	return d2
}
