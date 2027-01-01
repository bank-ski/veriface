package imageutil

import (
	"image"
	"math"
)

type scaleContrib struct {
	coord  int32
	weight float64
}

type scaleSource struct {
	i, j               int32
	invTotalWeight     float64
	invTotalWeightFFFF float64
}

type scaleDistrib struct {
	sources  []scaleSource
	contribs []scaleContrib
}

type scaleKernel struct {
	support float64
	at      func(float64) float64
}

var (
	bilinearScaleKernel = scaleKernel{1, func(t float64) float64 {
		return 1 - t
	}}
	catmullRomScaleKernel = scaleKernel{2, func(t float64) float64 {
		if t < 1 {
			return (1.5*t-2.5)*t*t + 1
		}
		return ((-0.5*t+2.5)*t-4)*t + 2
	}}
)

func newScaleDistrib(k scaleKernel, dw, sw int32) scaleDistrib {
	scale := float64(sw) / float64(dw)
	halfWidth, kernelArgScale := k.support, 1.0
	if scale > 1 {
		halfWidth *= scale
		kernelArgScale = 1 / scale
	}
	n := int32(0)
	sources := make([]scaleSource, dw)
	for x := range sources {
		center := (float64(x)+0.5)*scale - 0.5
		i := int32(math.Floor(center - halfWidth))
		if i < 0 {
			i = 0
		}
		j := int32(math.Ceil(center + halfWidth))
		if j > sw {
			j = sw
			if j < i {
				j = i
			}
		}
		sources[x] = scaleSource{i: i, j: j, invTotalWeight: center}
		n += j - i
	}
	contribs := make([]scaleContrib, 0, n)
	for idx, b := range sources {
		totalWeight := 0.0
		l := int32(len(contribs))
		for coord := b.i; coord < b.j; coord++ {
			t := math.Abs((b.invTotalWeight - float64(coord)) * kernelArgScale)
			if t >= k.support {
				continue
			}
			weight := k.at(t)
			if weight == 0 {
				continue
			}
			totalWeight += weight
			contribs = append(contribs, scaleContrib{coord, weight})
		}
		inv := 1 / totalWeight
		sources[idx] = scaleSource{
			i:                  l,
			j:                  int32(len(contribs)),
			invTotalWeight:     inv,
			invTotalWeightFFFF: inv / 0xffff,
		}
	}
	return scaleDistrib{sources, contribs}
}

type scaleRow struct {
	r, g, b, a []float64
}

// ScaleRGBA 以双线性核把 src 的 sr 区域缩放绘制到 dst 的 dr 区域（Src 语义）。
func ScaleRGBA(dst *image.RGBA, dr image.Rectangle, src *image.RGBA, sr image.Rectangle) {
	scaleRGBA(dst, dr, src, sr, bilinearScaleKernel)
}

// ScaleCatmullRomRGBA 以 Catmull-Rom 核把 src 的 sr 区域缩放绘制到 dst 的 dr 区域（Src 语义）。
func ScaleCatmullRomRGBA(dst *image.RGBA, dr image.Rectangle, src *image.RGBA, sr image.Rectangle) {
	scaleRGBA(dst, dr, src, sr, catmullRomScaleKernel)
}

func scaleRGBA(dst *image.RGBA, dr image.Rectangle, src *image.RGBA, sr image.Rectangle, k scaleKernel) {
	if dst == nil || src == nil || dr.Empty() || sr.Empty() || !sr.In(src.Bounds()) {
		return
	}
	adr := dst.Bounds().Intersect(dr)
	if adr.Empty() {
		return
	}
	rel := adr.Sub(dr.Min)
	dw, dh := int32(dr.Dx()), int32(dr.Dy())
	sw, sh := int32(sr.Dx()), int32(sr.Dy())
	horiz := newScaleDistrib(k, dw, sw)
	vert := newScaleDistrib(k, dh, sh)

	maxRows := 1
	for _, s := range vert.sources {
		if n := int(s.j - s.i); n > maxRows {
			maxRows = n
		}
	}
	cols := rel.Dx()
	cache := make([]scaleRow, maxRows)
	loaded := make([]int32, maxRows)
	for i := range loaded {
		loaded[i] = -1
	}
	srcBaseX := sr.Min.X - src.Rect.Min.X
	srcBaseY := sr.Min.Y - src.Rect.Min.Y
	srcPix, srcStride := src.Pix, src.Stride

	rowFor := func(coord int32) scaleRow {
		slot := int(coord) % maxRows
		if loaded[slot] == coord {
			return cache[slot]
		}
		loaded[slot] = coord
		row := cache[slot]
		if row.r == nil {
			row = scaleRow{
				r: make([]float64, cols), g: make([]float64, cols),
				b: make([]float64, cols), a: make([]float64, cols),
			}
			cache[slot] = row
		}
		base := (srcBaseY+int(coord))*srcStride + srcBaseX*4
		for x := rel.Min.X; x < rel.Max.X; x++ {
			s := horiz.sources[x]
			var pr, pg, pb, pa float64
			for _, c := range horiz.contribs[s.i:s.j] {
				pi := base + int(c.coord)*4
				pr += float64(uint32(srcPix[pi])*0x101) * c.weight
				pg += float64(uint32(srcPix[pi+1])*0x101) * c.weight
				pb += float64(uint32(srcPix[pi+2])*0x101) * c.weight
				pa += float64(uint32(srcPix[pi+3])*0x101) * c.weight
			}
			j := x - rel.Min.X
			row.r[j] = pr * s.invTotalWeightFFFF
			row.g[j] = pg * s.invTotalWeightFFFF
			row.b[j] = pb * s.invTotalWeightFFFF
			row.a[j] = pa * s.invTotalWeightFFFF
		}
		return row
	}

	accR := make([]float64, cols)
	accG := make([]float64, cols)
	accB := make([]float64, cols)
	accA := make([]float64, cols)
	dstPix, dstStride := dst.Pix, dst.Stride
	for y := int(rel.Min.Y); y < int(rel.Max.Y); y++ {
		s := vert.sources[y]
		for i := range accR {
			accR[i], accG[i], accB[i], accA[i] = 0, 0, 0, 0
		}
		for _, c := range vert.contribs[s.i:s.j] {
			row := rowFor(c.coord)
			w := c.weight
			addScaled(accR, row.r, w)
			addScaled(accG, row.g, w)
			addScaled(accB, row.b, w)
			addScaled(accA, row.a, w)
		}
		base := (dr.Min.Y+y-dst.Rect.Min.Y)*dstStride + (dr.Min.X+rel.Min.X-dst.Rect.Min.X)*4
		for i := 0; i < cols; i++ {
			pr, pg, pb, pa := accR[i]*s.invTotalWeight, accG[i]*s.invTotalWeight, accB[i]*s.invTotalWeight, accA[i]*s.invTotalWeight
			if pr > pa {
				pr = pa
			}
			if pg > pa {
				pg = pa
			}
			if pb > pa {
				pb = pa
			}
			d := base + i*4
			dstPix[d] = uint8(ftou(pr) >> 8)
			dstPix[d+1] = uint8(ftou(pg) >> 8)
			dstPix[d+2] = uint8(ftou(pb) >> 8)
			dstPix[d+3] = uint8(ftou(pa) >> 8)
		}
	}
}

func ftou(f float64) uint16 {
	i := int32(float64(0xffff*f) + 0.5)
	if i > 0xffff {
		return 0xffff
	}
	if i > 0 {
		return uint16(i)
	}
	return 0
}
