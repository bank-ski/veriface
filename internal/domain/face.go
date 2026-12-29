package domain

import "math"

// CompareEmbeddings 复刻 C# CompareEmbeddings：余弦（clamp 0–1）+ 欧氏距离，四位舍入。
func CompareEmbeddings(a, b []float32) (float64, float64) {
	if len(a) == 0 || len(a) != len(b) {
		return 0.0, float64(1 << 62)
	}
	var dot, normA, normB, sqDist float64
	for i := range a {
		da, db := float64(a[i]), float64(b[i])
		dot += da * db
		normA += da * da
		normB += db * db
		sqDist += (da - db) * (da - db)
	}
	denom := math.Sqrt(normA) * math.Sqrt(normB)
	cosine := 0.0
	if denom > 0 {
		cosine = math.Min(math.Max(dot/denom, 0), 1)
	}
	return Round4(cosine), Round4(math.Sqrt(sqDist))
}

// Round4 四舍五入到四位小数。
func Round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// LivenessPassed 判定活体是否通过：引擎活体结论通过且最低分不低于阈值。
func LivenessPassed(live *LiveCaptureOutcome, threshold float64) bool {
	return live != nil && live.LivenessPassed && live.LivenessScore >= threshold
}

// EvaluateFaceMatch 判定 1:1 人脸比对是否通过：余弦不低于相似度阈值且欧氏距离不超过距离阈值；
// 未通过时返回失败原因（距离优先：DISTANCE_EXCEEDED / SIMILARITY_BELOW_THRESHOLD）。
func EvaluateFaceMatch(similarity, distance, similarityThreshold, distanceThreshold float64) (bool, string) {
	if distance > distanceThreshold {
		return false, "DISTANCE_EXCEEDED"
	}
	if similarity < similarityThreshold {
		return false, "SIMILARITY_BELOW_THRESHOLD"
	}
	return true, ""
}

// FaceMismatchCode 返回人脸比对不匹配时的失败码：authenticate 判人证不符，verify 判抓拍不一致。
func FaceMismatchCode(mode string) string {
	if mode == "authenticate" {
		return "IDENTITY_DOCUMENT_FACE_MISMATCH"
	}
	return "IDENTITY_CAPTURE_FACE_INCONSISTENT"
}
