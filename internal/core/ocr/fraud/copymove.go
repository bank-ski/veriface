package fraud

import (
	"image"
	"math"
)

type copyMoveResult struct {
	kps     int
	matches int
	cluster int
	span    float64
	dx, dy  float64
}

const (
	copyMoveMaxSide     = 640
	copyMoveMaxFeatures = 400
	copyMoveMinSep      = 18.0
	copyMoveMaxDescDist = 0.25
	copyMoveLoweRatio   = 0.85
	copyMoveBin         = 4.0
	copyMoveMinCluster  = 8
	copyMoveMinSpan     = 16.0
)

// analyzeCopyMove 使用图内 SIFT 自匹配检测复制移动篡改。
func analyzeCopyMove(img *image.NRGBA) copyMoveResult {
	if img == nil || img.Rect.Dx() < 32 || img.Rect.Dy() < 32 {
		return copyMoveResult{}
	}
	gray, w, h, err := sameSourceGrayImage(img, copyMoveMaxSide)
	if err != nil {
		return copyMoveResult{}
	}
	opt := SameSourceOptions{MaxSide: copyMoveMaxSide, MaxFeatures: copyMoveMaxFeatures, NoUpsample: true}
	return copyMoveFromGray(gray, w, h, opt, copyMoveMinSep, copyMoveMaxDescDist, copyMoveLoweRatio)
}

// copyMoveFromGray 在灰度图上执行受限距离与位移聚类匹配。
func copyMoveFromGray(gray []byte, w, h int, opt SameSourceOptions, minSep, maxDist, ratio float64) copyMoveResult {
	kps := extractSIFT(gray, w, h, opt.MaxFeatures, opt)
	res := copyMoveResult{kps: len(kps)}
	type match struct {
		i, j     int
		dx, dy   float64
		distance float64
	}
	var matches []match
	for i := range kps {
		best1, best2, bestJ := math.Inf(1), math.Inf(1), -1
		for j := range kps {
			if i == j {
				continue
			}
			dx, dy := kps[j].x-kps[i].x, kps[j].y-kps[i].y
			if math.Hypot(dx, dy) < minSep {
				continue
			}
			d2, full := descriptorDist2Limit(kps[i].desc, kps[j].desc, best2*best2)
			if !full {
				continue
			}
			d := math.Sqrt(d2)
			if d < best1 {
				best2, best1, bestJ = best1, d, j
			} else if d < best2 {
				best2 = d
			}
		}
		if bestJ >= 0 && best1 < best2*ratio && best1 < maxDist {
			matches = append(matches, match{
				i: i, j: bestJ,
				dx: kps[bestJ].x - kps[i].x, dy: kps[bestJ].y - kps[i].y,
				distance: best1,
			})
		}
	}
	res.matches = len(matches)
	if len(matches) == 0 {
		return res
	}
	buckets := map[[2]int]int{}
	for _, m := range matches {
		key := [2]int{int(math.Round(m.dx / copyMoveBin)), int(math.Round(m.dy / copyMoveBin))}
		buckets[key]++
	}
	best := 0
	var bestKey [2]int
	for key, n := range buckets {
		if n > best {
			best, bestKey = n, key
		}
	}
	res.cluster = best
	res.dx, res.dy = float64(bestKey[0])*copyMoveBin, float64(bestKey[1])*copyMoveBin
	minX, maxX, minY, maxY := math.Inf(1), math.Inf(-1), math.Inf(1), math.Inf(-1)
	for _, m := range matches {
		key := [2]int{int(math.Round(m.dx / copyMoveBin)), int(math.Round(m.dy / copyMoveBin))}
		if key != bestKey {
			continue
		}
		p := kps[m.i]
		minX, maxX = math.Min(minX, p.x), math.Max(maxX, p.x)
		minY, maxY = math.Min(minY, p.y), math.Max(maxY, p.y)
	}
	if best > 0 {
		res.span = math.Hypot(maxX-minX, maxY-minY)
	}
	return res
}

// descriptorDist2Limit 在部分距离已不小于上限时提前结束时。
func descriptorDist2Limit(a, b []float32, limit float64) (float64, bool) {
	var d2 float64
	for i := range a {
		diff := float64(a[i] - b[i])
		d2 += diff * diff
		if d2 >= limit {
			return d2, false
		}
	}
	return d2, true
}
