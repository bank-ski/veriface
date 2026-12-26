// Package fraud 提供同一请求内多图同源检测（双图比对）：基于纯 Go SIFT 特征、
// RANSAC 单应、双向重叠与 SSIM/DoG 细节块，判断两张图是否来自同一底图
// （PS、裁剪、缩放、重压缩等），返回 exact / review / weak / none。
package fraud
