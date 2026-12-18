package pipeline

import (
	"image"
	"math"
)

// bicubicKernel 保存定点双三次滤波权重。
type bicubicKernel struct {
	a, b, c, d int32
}

type bicubicTap struct {
	left int32
	k    bicubicKernel
}

type bicubicRGB struct {
	r, g, b int32
}

const (
	bicubicFracBits   = 14
	bicubicFilterBits = 12 // 水平趟右移；4 个 14-bit 权重之和为 2^14
)

var bicubicTable [256]bicubicKernel

func init() {
	for i := range bicubicTable {
		t := (float64(i) + 0.5) / 256
		t2 := t * t
		t3 := t2 * t
		fixed := func(x float64) int32 { return int32(math.RoundToEven(x * 16384)) }
		bicubicTable[i] = bicubicKernel{
			a: fixed(-0.5*t + t2 - 0.5*t3),
			b: fixed(1 - 2.5*t2 + 1.5*t3),
			c: fixed(0.5*t + 2*t2 - 1.5*t3),
			d: fixed(-0.5*t2 + 0.5*t3),
		}
	}
}

func bicubicAt(position int64) bicubicTap {
	return bicubicTap{
		left: int32(position>>16) - 1,
		k:    bicubicTable[int((position>>8)&255)],
	}
}

// resizeBicubic 按固定系数双三次缩放并支持虚拟白边。
func resizeBicubic(src *image.NRGBA, w, h, padX, padY int) *image.NRGBA {
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	pw, ph := sw+2*padX, sh+2*padY
	if w == pw && h == ph {
		dst := image.NewNRGBA(image.Rect(0, 0, w, h))
		for i := range dst.Pix {
			dst.Pix[i] = 0xF5
		}
		sp, ss := src.Pix, src.Stride
		dp, ds := dst.Pix, dst.Stride
		for y := 0; y < sh; y++ {
			copy(dp[(y+padY)*ds+padX*4:(y+padY)*ds+(padX+sw)*4], sp[y*ss:y*ss+sw*4])
		}
		return dst
	}

	sx := float64(pw) / float64(w)
	sy := float64(ph) / float64(h)
	start := int(math.Ceil(1.5/sx - 0.5))
	step := int64(sx * 65536)
	origin := int64(((float64(start)+0.5)*sx-0.5)*65536) - int64(start)*step
	taps := make([]bicubicTap, w)
	for x := 0; x < w; x++ {
		taps[x] = bicubicAt(origin + int64(x)*step)
	}

	out := image.NewNRGBA(image.Rect(0, 0, w, h))
	sp, ss := src.Pix, src.Stride
	dp, ds := out.Pix, out.Stride
	rowStart := make([]int, sh)
	for y := 0; y < sh; y++ {
		rowStart[y] = y * ss
	}
	cache := [4][]bicubicRGB{
		make([]bicubicRGB, w), make([]bicubicRGB, w),
		make([]bicubicRGB, w), make([]bicubicRGB, w),
	}
	loaded := [4]int{-1, -1, -1, -1}
	blank := make([]bicubicRGB, w)
	if padY > 0 {
		white := bicubicRGB{245 * 4, 245 * 4, 245 * 4}
		for x := range blank {
			blank[x] = white
		}
	}
	row := func(y int) []bicubicRGB {
		y -= padY
		if padY > 0 && (y < 0 || y >= sh) {
			return blank
		}
		if y < 0 {
			y = 0
		} else if y >= sh {
			y = sh - 1
		}
		slot := y & 3
		if loaded[slot] == y {
			return cache[slot]
		}
		loaded[slot] = y
		dstRow := cache[slot]
		off := rowStart[y]
		for x := 0; x < w; x++ {
			tap := taps[x]
			left := int(tap.left) - padX
			k := tap.k
			if left >= 0 && left+3 < sw {
				o := off + left*4
				dstRow[x] = bicubicRGB{
					r: (int32(sp[o])*k.a + int32(sp[o+4])*k.b + int32(sp[o+8])*k.c + int32(sp[o+12])*k.d) >> bicubicFilterBits,
					g: (int32(sp[o+1])*k.a + int32(sp[o+5])*k.b + int32(sp[o+9])*k.c + int32(sp[o+13])*k.d) >> bicubicFilterBits,
					b: (int32(sp[o+2])*k.a + int32(sp[o+6])*k.b + int32(sp[o+10])*k.c + int32(sp[o+14])*k.d) >> bicubicFilterBits,
				}
				continue
			}
			var p [4][3]int32
			for j := 0; j < 4; j++ {
				c := left + j
				if padX > 0 {
					if c < 0 || c >= sw {
						p[j] = [3]int32{245, 245, 245}
					} else {
						o := off + c*4
						p[j] = [3]int32{int32(sp[o]), int32(sp[o+1]), int32(sp[o+2])}
					}
				} else {
					if c < 0 {
						c = 0
					} else if c >= sw {
						c = sw - 1
					}
					o := off + c*4
					p[j] = [3]int32{int32(sp[o]), int32(sp[o+1]), int32(sp[o+2])}
				}
			}
			dstRow[x] = bicubicRGB{
				r: (p[0][0]*k.a + p[1][0]*k.b + p[2][0]*k.c + p[3][0]*k.d) >> bicubicFilterBits,
				g: (p[0][1]*k.a + p[1][1]*k.b + p[2][1]*k.c + p[3][1]*k.d) >> bicubicFilterBits,
				b: (p[0][2]*k.a + p[1][2]*k.b + p[2][2]*k.c + p[3][2]*k.d) >> bicubicFilterBits,
			}
		}
		return dstRow
	}

	for y := 0; y < h; y++ {
		top := bicubicAt(int64(((float64(y)+0.5)*sy - 0.5) * 65536))
		k := top.k
		a := row(int(top.left))
		b := row(int(top.left) + 1)
		c := row(int(top.left) + 2)
		d := row(int(top.left) + 3)
		dout := dp[y*ds:]
		for x := 0; x < w; x++ {
			r := (a[x].r*k.a + b[x].r*k.b + c[x].r*k.c + d[x].r*k.d + 32768) >> 16
			g := (a[x].g*k.a + b[x].g*k.b + c[x].g*k.c + d[x].g*k.d + 32768) >> 16
			bl := (a[x].b*k.a + b[x].b*k.b + c[x].b*k.c + d[x].b*k.d + 32768) >> 16
			if r < 0 {
				r = 0
			} else if r > 255 {
				r = 255
			}
			if g < 0 {
				g = 0
			} else if g > 255 {
				g = 255
			}
			if bl < 0 {
				bl = 0
			} else if bl > 255 {
				bl = 255
			}
			o := x * 4
			dout[o], dout[o+1], dout[o+2], dout[o+3] = byte(r), byte(g), byte(bl), 255
		}
	}
	return out
}
