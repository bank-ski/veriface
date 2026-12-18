package pipeline

import (
	"math"
	"sort"
	"strings"
)

// GroupRows 沿多数文字框的基线分行，保留原图坐标供字段匹配和展示。
func GroupRows(lines []Line) [][]Line {
	type item struct {
		line         Line
		left, center float64
		height       float64
	}
	var sin2, cos2 float64
	for _, line := range lines {
		w, h := quadDimensions(line.Quad)
		if h < 1 || w < 2*h {
			continue
		}
		a, b := line.Quad[0], line.Quad[1]
		angle := math.Atan2(b.Y-a.Y, b.X-a.X)
		sin2 += math.Sin(2 * angle)
		cos2 += math.Cos(2 * angle)
	}
	sin, cos := math.Sincos(math.Atan2(sin2, cos2) / 2)
	items := make([]item, 0, len(lines))
	for _, line := range lines {
		if strings.TrimSpace(line.Text) == "" {
			continue
		}
		var q Quad
		for i, p := range line.Quad {
			q[i] = Pt{X: p.X*cos + p.Y*sin, Y: p.Y*cos - p.X*sin}
		}
		box := q.Bounds()
		if box.Dy() > 0 && box.Dx() >= box.Dy() {
			items = append(items, item{line: line, center: float64(box.Min.Y) + float64(box.Dy())/2,
				left: float64(box.Min.X), height: float64(box.Dy())})
		}
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].center < items[j].center })

	type row struct {
		items          []item
		center, height float64
	}
	var groups []row
	for _, it := range items {
		if len(groups) > 0 {
			last := &groups[len(groups)-1]
			if it.center-last.center <= minF(it.height, last.height)*0.55 {
				last.items = append(last.items, it)
				last.center += (it.center - last.center) / float64(len(last.items))
				last.height = maxF(last.height, it.height)
				continue
			}
		}
		groups = append(groups, row{items: []item{it}, center: it.center, height: it.height})
	}
	rows := make([][]Line, len(groups))
	for r, group := range groups {
		sort.SliceStable(group.items, func(i, j int) bool { return group.items[i].left < group.items[j].left })
		rows[r] = make([]Line, len(group.items))
		for i, it := range group.items {
			it.line.Row, it.line.Sep = r, i
			rows[r][i] = it.line
		}
	}
	return rows
}

// RowTexts 返回分行后的行文本序列（行内以空格连接）。
func RowTexts(rows [][]Line) []string {
	out := make([]string, 0, len(rows))
	for _, row := range rows {
		parts := make([]string, 0, len(row))
		for _, l := range row {
			parts = append(parts, l.Text)
		}
		out = append(out, strings.Join(parts, " "))
	}
	return out
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
