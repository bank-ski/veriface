package udpay

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"math"
	"os"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"golang.org/x/image/draw"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"veriface/internal/core/face"
)

// 真实配对评估（2442 的 V12）。默认跳过，仅在显式提供真实线上库只读连接并显式授权时运行。
// 用同一批真实配对（档案证件图 vs 当次认证自拍）回答两个问题：
//  1. 换成人脸引擎后，旧服务「通过 / 拒绝」的人在各余弦阈值下会怎么变；
//  2. 证件参考图换成缩小后的图，比对结果和体积会怎么变。
//
// 连接参数层面强制只读；解密、提特征、比对全部在内存里完成，用完即清；
// 只输出聚合数字，不输出任何标识、明文、图像或特征，不落盘。

const (
	probeProdAllow      = "cpay_idswyft-prod-read-only"
	probeProdDatabase   = "cpay_idswyft"
	probeProdHostMark   = "cluster-pg14"
	probeOriginalColumn = "原图"
	probeBatchSize      = 100
	// 旧服务的距离门槛：小于它算比对通过。
	probeOldDistanceGate = 0.5
	// 档案完整配对样本的用户序号起点，与历史记录样本的序号空间分开。
	probeArchiveUserBase = 1000000
	// 建档复核的余弦阈值，与 2442 文档里 IDENTITY_STORE_REVIEW_THRESHOLD 的默认值一致。
	probeReviewThreshold = 0.95
)

// probeThresholds 是逐档统计「会通过」的余弦阈值；0.875 是归一化特征下
// 欧氏距离 0.5（旧服务的距离门槛）对应的余弦值。
var probeThresholds = []float64{0.60, 0.65, 0.70, 0.75, 0.80, 0.875}

var probeBuckets = []string{"1. <0.45", "2. 0.45-0.50", "3. 0.50-0.55", "4. 0.55-0.60",
	"5. 0.60-0.70", "6. 0.70-0.80", "7. 0.80-0.90", "8. >=0.90"}

// probeSpec 是一种「档案里存哪种图」的规格。只存人像的裁剪规格已随 2442 的决定移除。
type probeSpec struct {
	name        string
	jpegQuality int
	build       func(img image.Image) image.Image
}

var probeSpecs = []probeSpec{
	{name: "仅重编码", jpegQuality: 85, build: func(img image.Image) image.Image { return img }},
	{name: "长边1280", jpegQuality: 85, build: func(img image.Image) image.Image { return probeShrink(img, 1280) }},
}

// probeDocument 是一张档案证件图在各规格下的特征与体积。
type probeDocument struct {
	decoded       bool
	format        string
	longest       int
	originalBytes int
	original      []float32
	variants      map[string][]float32 // 规格名 → 特征；检不出则没有这一项
	selfCos       map[string]float64   // 规格名 → 与原图特征的余弦
	variantBytes  map[string]int       // 规格名 → JPEG 字节数
}

type probeHistoryMeta struct {
	ID           uuid.UUID `gorm:"column:id"`
	DeveloperID  uuid.UUID `gorm:"column:developer_id"`
	ExternalID   string    `gorm:"column:external_user_id"`
	FaceDistance *float64  `gorm:"column:face_distance"`
}

type probeProfileRow struct {
	ID                      uuid.UUID `gorm:"column:id"`
	DeveloperID             uuid.UUID `gorm:"column:developer_id"`
	PassportCiphertext      *string   `gorm:"column:passport_ciphertext"`
	CertifiedFaceCiphertext *string   `gorm:"column:certified_face_ciphertext"`
}

// probeLoadArchivePairs 处理档案里的完整配对（已认证用户：证件图 + 认证自拍）。
// 这些样本没有旧服务距离，用户序号从 probeArchiveUserBase 起单独编号。
func probeLoadArchivePairs(t *testing.T, db *gorm.DB, engine *face.Engine, keys []string) []probeSample {
	t.Helper()
	var rows []probeProfileRow
	if err := db.Table("identity_profiles").
		Select("id, developer_id, passport_ciphertext, certified_face_ciphertext").
		Where("authenticated_at IS NOT NULL AND passport_ciphertext IS NOT NULL AND certified_face_ciphertext IS NOT NULL").
		Order("created_at, id").Limit(200).Scan(&rows).Error; err != nil {
		t.Fatal("读取完整配对档案失败")
	}
	archive := make([]probeSample, 0, len(rows))
	skipped := 0
	for _, row := range rows {
		documentPlain, err := OpenIDSWValue(*row.PassportCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "passport"))
		if err != nil {
			skipped++
			continue
		}
		doc := probeBuildDocument(engine, documentPlain)
		probeWipe(documentPlain)
		facePlain, err := OpenIDSWValue(*row.CertifiedFaceCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "face"))
		if err != nil {
			skipped++
			continue
		}
		live, _, err := engine.Extract(facePlain)
		probeWipe(facePlain)
		if err != nil || !doc.decoded {
			skipped++
			continue
		}
		cos := probeCompareAll(engine, doc, live)
		archive = append(archive, probeSample{
			userIndex: probeArchiveUserBase + len(archive), oldPassed: true, cos: cos,
			selfie: live, reference: probeReferences(doc),
		})
	}
	t.Logf("档案完整配对: 共 %d 行，可用 %d 行，跳过 %d 行", len(rows), len(archive), skipped)
	return archive
}

// probeReferences 取一张证件图在原图与各规格下的特征，供非同人配对使用。
func probeReferences(doc *probeDocument) map[string][]float32 {
	references := make(map[string][]float32, len(probeSpecs)+1)
	if doc.original != nil {
		references[probeOriginalColumn] = doc.original
	}
	for name, feat := range doc.variants {
		references[name] = feat
	}
	return references
}

// probeCompareAll 算出一张证件图（原图与各规格）对一张自拍的余弦；检不出的规格为 NaN。
func probeCompareAll(engine *face.Engine, doc *probeDocument, live []float32) map[string]float64 {
	cos := make(map[string]float64, len(probeSpecs)+1)
	for _, column := range probeColumns() {
		cos[column] = math.NaN()
	}
	if doc.original != nil {
		cos[probeOriginalColumn] = probeCos(engine, doc.original, live)
	}
	for name, feat := range doc.variants {
		cos[name] = probeCos(engine, feat, live)
	}
	return cos
}

type probeEvidenceRow struct {
	ID       uuid.UUID `gorm:"column:id"`
	Evidence string    `gorm:"column:evidence"`
}

// probeSample 是一条纳入比对的记录。
type probeSample struct {
	userIndex int
	old       float64
	oldPassed bool
	cos       map[string]float64 // 列名（含原图）→ 与当次自拍的余弦；检不出为 NaN
	selfie    []float32
	reference map[string][]float32 // 列名 → 证件图在该规格下的特征；非同人配对用
}

type probeSummary struct {
	n             int
	p10, p50, p90 float64
	min, max      float64
}

func TestProbeProdKeyCheck(t *testing.T) {
	encoded := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_CIPHER"))
	developerID := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_DEVELOPER"))
	profileID := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PROFILE"))
	labels := strings.Split(os.Getenv("VERIFACE_PROBE_KEY_LABELS"), ",")
	if os.Getenv("VERIFACE_PROBE") != "1" || encoded == "" || developerID == "" || profileID == "" ||
		len(labels) == 0 || strings.TrimSpace(labels[0]) == "" {
		t.Skip("探针环境变量未设置")
	}
	scope := IDSWScope(uuid.MustParse(developerID), uuid.MustParse(profileID), "fields")
	for i, label := range labels {
		value := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_KEY_" + strconv.Itoa(i+1)))
		if value == "" {
			t.Fatalf("密钥标签 %s 对应的值为空", strings.TrimSpace(label))
		}
		plain, err := OpenIDSWValue(encoded, []string{value}, scope)
		if err != nil {
			t.Logf("候选#%d [%s]: 解不开", i+1, strings.TrimSpace(label))
			continue
		}
		var fields map[string]json.RawMessage
		keys := -1
		if json.Unmarshal(plain, &fields) == nil {
			keys = len(fields)
		}
		t.Logf("候选#%d [%s]: 解开，明文 %d 字节，顶层键 %d 个", i+1, strings.TrimSpace(label), len(plain), keys)
		// 只输出字段名（结构信息），不输出任何字段值。
		if os.Getenv("VERIFACE_PROBE_SHOW_KEYS") == "1" && keys >= 0 {
			names := make([]string, 0, keys)
			for name := range fields {
				names = append(names, name)
			}
			sort.Strings(names)
			t.Logf("    字段名: %s", strings.Join(names, ", "))
		}
	}
}

func TestProbeProdPairEval(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PROD_DSN"))
	labels := strings.Split(os.Getenv("VERIFACE_PROBE_KEY_LABELS"), ",")
	if os.Getenv("VERIFACE_PROBE") != "1" || dsn == "" || len(labels) == 0 || strings.TrimSpace(labels[0]) == "" {
		t.Skip("VERIFACE_PROBE / VERIFACE_PROBE_PROD_DSN / VERIFACE_PROBE_KEY_LABELS 未设置")
	}
	// 安全闸：默认必须是显式授权的只读评估，且连接串指向真实线上的 RDS。
	// 演练模式只用于在本机副本库上验证探针自身，明确拒绝连接真实线上库。
	rehearsal := os.Getenv("VERIFACE_PROBE_REHEARSAL") == "1"
	if rehearsal {
		if strings.Contains(dsn, probeProdHostMark) {
			t.Fatal("演练模式不得连接真实线上库")
		}
	} else if os.Getenv("VERIFACE_PROBE_ALLOW") != probeProdAllow || !strings.Contains(dsn, probeProdHostMark) {
		t.Fatal("只允许对已授权的真实线上库做只读评估")
	}
	keys := probeCandidateKeys(t, labels)
	perBucket := 60
	if raw := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PER_BUCKET")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			t.Fatal("VERIFACE_PROBE_PER_BUCKET 必须是非负整数")
		}
		perBucket = n
	}
	engine, err := face.New(face.DefaultConfig(strings.TrimSpace(os.Getenv("VERIFACE_PROBE_MODEL_DIR"))))
	if err != nil {
		t.Fatalf("加载人脸引擎失败: %v", err)
	}
	defer engine.Close()

	db := probeOpenProd(t, dsn, rehearsal)
	archive := probeLoadArchivePairs(t, db, engine, keys)
	metas := probeLoadHistoryMeta(t, db, perBucket)
	documents, userOf := probeLoadDocuments(t, db, engine, metas, keys)
	samples, skipped := probeLoadSamples(t, db, engine, metas, documents, userOf, keys)
	probeReport(t, engine, samples, archive, documents, skipped)
}

// probeCandidateKeys 读取候选密钥；密钥只经环境变量传入。
func probeCandidateKeys(t *testing.T, labels []string) []string {
	t.Helper()
	keys := make([]string, 0, len(labels))
	for i, label := range labels {
		value := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_KEY_" + strconv.Itoa(i+1)))
		if value == "" {
			t.Fatalf("密钥标签 %s 对应的值为空", strings.TrimSpace(label))
		}
		keys = append(keys, value)
	}
	return keys
}

// probeOpenProd 建立只读连接并核对连接身份；身份不符立即终止。
// 演练模式只保留「必须只读」这一条硬要求，行数与历史表的要求仅正式评估时生效。
func probeOpenProd(t *testing.T, dsn string, rehearsal bool) *gorm.DB {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("连接串无法解析")
	}
	// 在连接参数层面强制只读并限制单条语句时长，池内每个连接都生效。
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["statement_timeout"] = "300000"
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: stdlib.OpenDB(*cfg)}), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatal("连接失败")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal("连接池不可用")
	}
	pool.SetMaxOpenConns(2)

	var dbName, readOnly, legacyHistory, goHistory string
	db.Raw("SELECT current_database()").Scan(&dbName)
	db.Raw("SHOW default_transaction_read_only").Scan(&readOnly)
	db.Raw("SELECT to_regclass(?) IS NOT NULL", "public.identity_verification_history").Scan(&legacyHistory)
	db.Raw("SELECT to_regclass(?) IS NOT NULL", "public.identity_history").Scan(&goHistory)
	var profiles, history int64
	db.Table("identity_profiles").Count(&profiles)
	if legacyHistory == "true" {
		db.Table("identity_verification_history").Count(&history)
	}
	t.Logf("连接身份（演练模式=%v）: 主机=%s 端口=%d 库=%s 只读=%s 旧历史表=%s Go版历史表=%s 档案表 %d 行 历史表 %d 行",
		rehearsal, cfg.Host, cfg.Port, dbName, readOnly, legacyHistory, goHistory, profiles, history)
	if dbName != probeProdDatabase || readOnly != "on" {
		t.Fatal("连接不是预期的只读库，停止")
	}
	if !rehearsal && (legacyHistory != "true" || goHistory == "true" || profiles < 1000 || history < 10000) {
		t.Fatal("连接身份与预期的真实线上库不符，停止")
	}
	return db
}

// probeLoadHistoryMeta 取带比对距离的认证记录（不带图像）；perBucket 大于 0 时按旧距离分段抽样。
// 库里没有旧历史表时返回空（演练库可能出现），正式评估在连接身份校验里已要求该表存在。
func probeLoadHistoryMeta(t *testing.T, db *gorm.DB, perBucket int) []probeHistoryMeta {
	t.Helper()
	var exists bool
	db.Raw("SELECT to_regclass(?) IS NOT NULL", "public.identity_verification_history").Scan(&exists)
	if !exists {
		t.Log("库里没有旧历史表，跳过历史记录部分")
		return nil
	}
	query := db.Table("identity_verification_history").
		Select("id, developer_id, external_user_id, face_distance").
		Where("operation = ? AND face_distance IS NOT NULL", "authenticate")
	if perBucket > 0 {
		query = query.Where(`id IN (
			SELECT id FROM (
				SELECT id, row_number() OVER (
					PARTITION BY width_bucket(face_distance, 0.4, 0.9, 10) ORDER BY md5(id::text)) AS rn
				FROM identity_verification_history
				WHERE operation = 'authenticate' AND face_distance IS NOT NULL) s
			WHERE rn <= ?)`, perBucket)
	}
	var metas []probeHistoryMeta
	if err := query.Order("face_distance, created_at, id").Scan(&metas).Error; err != nil {
		t.Fatal("读取认证记录失败")
	}
	return metas
}

// probeLoadDocuments 为每个涉及的档案算出证件图各规格的特征与体积，只保留特征。
func probeLoadDocuments(t *testing.T, db *gorm.DB, engine *face.Engine, metas []probeHistoryMeta,
	keys []string) (map[string]*probeDocument, map[string]int) {
	t.Helper()
	userOf := make(map[string]int)
	owners := make([]string, 0)
	for _, meta := range metas {
		key := probeUserKey(meta.DeveloperID, meta.ExternalID)
		if _, seen := userOf[key]; !seen {
			userOf[key] = len(owners)
			owners = append(owners, key)
		}
	}
	documents := make(map[string]*probeDocument, len(owners))
	missing, undecryptable := 0, 0
	for index, key := range owners {
		if index%50 == 0 {
			t.Logf("证件图进度 %d/%d", index, len(owners))
		}
		parts := strings.SplitN(key, "|", 2)
		var rows []probeProfileRow
		db.Table("identity_profiles").
			Select("id, passport_ciphertext").
			Where("developer_id = ? AND external_user_id = ? AND passport_ciphertext IS NOT NULL", parts[0], parts[1]).
			Limit(1).Scan(&rows)
		if len(rows) == 0 {
			missing++
			continue
		}
		plain, err := OpenIDSWValue(*rows[0].PassportCiphertext, keys,
			IDSWScope(uuid.MustParse(parts[0]), rows[0].ID, "passport"))
		if err != nil {
			undecryptable++
			continue
		}
		doc := probeBuildDocument(engine, plain)
		for i := range plain {
			plain[i] = 0
		}
		documents[key] = doc
	}
	t.Logf("档案: 涉及用户 %d 个，无证件档案 %d 个，解不开 %d 个，可用 %d 张，不可用（解码失败或检不出人脸）%d 张",
		len(owners), missing, undecryptable, probeCount(documents, true), probeCount(documents, false))
	return documents, userOf
}

func probeUserKey(developerID uuid.UUID, externalID string) string {
	return developerID.String() + "|" + externalID
}

func probeCount(documents map[string]*probeDocument, decoded bool) int {
	n := 0
	for _, doc := range documents {
		if doc.decoded == decoded {
			n++
		}
	}
	return n
}

// probeBuildDocument 解码一张证件图并算出原图与各规格的特征；解码或检出失败时 decoded 为 false。
func probeBuildDocument(engine *face.Engine, plain []byte) *probeDocument {
	doc := &probeDocument{originalBytes: len(plain)}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(plain))
	if err != nil {
		return doc
	}
	doc.format, doc.longest = format, max(cfg.Width, cfg.Height)
	original, _, err := engine.Extract(plain)
	if err != nil {
		return doc
	}
	img, _, err := image.Decode(bytes.NewReader(plain))
	if err != nil {
		return doc
	}
	doc.decoded, doc.original = true, original
	doc.variants = make(map[string][]float32, len(probeSpecs))
	doc.selfCos = make(map[string]float64, len(probeSpecs))
	doc.variantBytes = make(map[string]int, len(probeSpecs))
	for _, spec := range probeSpecs {
		built := spec.build(img)
		if built == nil {
			continue
		}
		encoded, err := probeEncodeJPEG(built, spec.jpegQuality)
		if err != nil {
			continue
		}
		doc.variantBytes[spec.name] = len(encoded)
		feat, _, err := engine.Extract(encoded)
		if err != nil {
			continue
		}
		doc.variants[spec.name] = feat
		doc.selfCos[spec.name] = probeCos(engine, feat, original)
	}
	return doc
}

// probeLoadSamples 逐批取出认证记录的证据，解出当次自拍并完成全部比对。
func probeLoadSamples(t *testing.T, db *gorm.DB, engine *face.Engine, metas []probeHistoryMeta,
	documents map[string]*probeDocument, userOf map[string]int, keys []string) ([]probeSample, int) {
	t.Helper()
	samples := make([]probeSample, 0, len(metas))
	skipped := 0
	for start := 0; start < len(metas); start += probeBatchSize {
		end := min(start+probeBatchSize, len(metas))
		ids := make([]uuid.UUID, 0, end-start)
		for _, meta := range metas[start:end] {
			ids = append(ids, meta.ID)
		}
		var rows []probeEvidenceRow
		if err := db.Table("identity_verification_history").Select("id, evidence").Where("id IN ?", ids).Scan(&rows).Error; err != nil {
			t.Fatal("读取认证记录证据失败")
		}
		byID := make(map[uuid.UUID]string, len(rows))
		for _, row := range rows {
			byID[row.ID] = row.Evidence
		}
		t.Logf("证据进度 %d/%d", end, len(metas))
		for _, meta := range metas[start:end] {
			key := probeUserKey(meta.DeveloperID, meta.ExternalID)
			doc, found := documents[key]
			if !found {
				skipped++
				continue
			}
			evidence, ok := byID[meta.ID]
			if !ok {
				skipped++
				continue
			}
			plain, err := OpenIDSWValue(evidence, keys,
				meta.DeveloperID.String()+":"+meta.ID.String()+":verification-history")
			if err != nil {
				skipped++
				continue
			}
			selfie, ok := probeSelfie(plain)
			if !ok {
				probeWipe(plain)
				skipped++
				continue
			}
			// selfie 是 plain 的子切片，提特征后清零 plain 即同时清掉自拍字节。
			live, _, err := engine.Extract(selfie)
			probeWipe(plain)
			if err != nil {
				skipped++
				continue
			}
			sample := probeSample{
				userIndex: userOf[key], old: *meta.FaceDistance, oldPassed: *meta.FaceDistance < probeOldDistanceGate,
				selfie: live, reference: probeReferences(doc),
				cos: probeCompareAll(engine, doc, live), // 原图不可用时各规格都记为检不出
			}
			samples = append(samples, sample)
		}
	}
	return samples, skipped
}

// probeSelfie 从历史证据明文（[4 字节头长][头 JSON][照片字节拼接]）里取出自拍那一张。
func probeSelfie(plain []byte) ([]byte, bool) {
	if len(plain) < 5 {
		return nil, false
	}
	headerLen := int(binary.BigEndian.Uint32(plain[:4]))
	if headerLen <= 0 || headerLen > len(plain)-4 {
		return nil, false
	}
	var descriptors []struct {
		Type string `json:"type"`
		Size int    `json:"size"`
	}
	if json.Unmarshal(plain[4:4+headerLen], &descriptors) != nil {
		return nil, false
	}
	offset := 4 + headerLen
	for _, descriptor := range descriptors {
		if descriptor.Size < 0 || descriptor.Size > len(plain)-offset {
			return nil, false
		}
		if descriptor.Type == "selfie" {
			return plain[offset : offset+descriptor.Size], true
		}
		offset += descriptor.Size
	}
	return nil, false
}

func probeWipe(plain []byte) {
	for i := range plain {
		plain[i] = 0
	}
}

func probeShrink(img image.Image, longest int) image.Image {
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil
	}
	if max(width, height) <= longest {
		return img
	}
	scale := float64(longest) / float64(max(width, height))
	scaledWidth, scaledHeight := int(math.Round(float64(width)*scale)), int(math.Round(float64(height)*scale))
	if scaledWidth < 1 || scaledHeight < 1 {
		return nil
	}
	dst := image.NewRGBA(image.Rect(0, 0, scaledWidth, scaledHeight))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, bounds, draw.Over, nil)
	return dst
}

func probeEncodeJPEG(img image.Image, quality int) ([]byte, error) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func probeCos(engine *face.Engine, left, right []float32) float64 {
	value, err := engine.Compare(left, right)
	if err != nil {
		return math.NaN()
	}
	return value
}

func probeColumns() []string {
	columns := make([]string, 0, len(probeSpecs)+1)
	columns = append(columns, probeOriginalColumn)
	for _, spec := range probeSpecs {
		columns = append(columns, spec.name)
	}
	return columns
}

func probeBucket(distance float64) string {
	switch {
	case distance < 0.45:
		return probeBuckets[0]
	case distance < 0.50:
		return probeBuckets[1]
	case distance < 0.55:
		return probeBuckets[2]
	case distance < 0.60:
		return probeBuckets[3]
	case distance < 0.70:
		return probeBuckets[4]
	case distance < 0.80:
		return probeBuckets[5]
	case distance < 0.90:
		return probeBuckets[6]
	default:
		return probeBuckets[7]
	}
}

// probeSummarize 返回去掉 NaN 后的分位数。
func probeSummarize(values []float64) probeSummary {
	clean := make([]float64, 0, len(values))
	for _, value := range values {
		if !math.IsNaN(value) {
			clean = append(clean, value)
		}
	}
	if len(clean) == 0 {
		return probeSummary{}
	}
	sort.Float64s(clean)
	at := func(quantile float64) float64 {
		return clean[int(math.Round(quantile*float64(len(clean)-1)))]
	}
	return probeSummary{
		n: len(clean), p10: at(0.1), p50: at(0.5), p90: at(0.9), min: clean[0], max: clean[len(clean)-1],
	}
}

// probeClean 去掉 NaN 并升序排序。
func probeClean(values []float64) []float64 {
	clean := make([]float64, 0, len(values))
	for _, value := range values {
		if !math.IsNaN(value) {
			clean = append(clean, value)
		}
	}
	sort.Float64s(clean)
	return clean
}

// probeAt 取已排序切片的分位数，0.5 为中位数、1 为最大值；空切片返回 NaN。
func probeAt(sorted []float64, quantile float64) float64 {
	if len(sorted) == 0 {
		return math.NaN()
	}
	return sorted[int(math.Round(quantile*float64(len(sorted)-1)))]
}

// probeText 把余弦格式化成三位小数；缺失值（NaN）显示为「—」。
func probeText(value float64) string {
	if math.IsNaN(value) {
		return "—"
	}
	return fmt.Sprintf("%.3f", value)
}

// probeAUC 用秩和法计算：随机各取一对同人、非同人时，同人分数更高的概率，相等记一半。
func probeAUC(identical, different []float64) float64 {
	if len(identical) == 0 || len(different) == 0 {
		return math.NaN()
	}
	wins := 0.0
	for _, left := range identical {
		for _, right := range different {
			switch {
			case left > right:
				wins++
			case left == right:
				wins += 0.5
			}
		}
	}
	return wins / float64(len(identical)*len(different))
}

func probeColumnValues(samples []probeSample, column string) []float64 {
	values := make([]float64, 0, len(samples))
	for _, sample := range samples {
		values = append(values, sample.cos[column])
	}
	return values
}

// probeSelect 按旧距离分段挑出记录。
func probeSelect(samples []probeSample, bucket string) []probeSample {
	selected := make([]probeSample, 0, len(samples))
	for _, sample := range samples {
		if probeBucket(sample.old) == bucket {
			selected = append(selected, sample)
		}
	}
	return selected
}

func probeUsers(samples []probeSample) int {
	seen := make(map[int]struct{}, len(samples))
	for _, sample := range samples {
		seen[sample.userIndex] = struct{}{}
	}
	return len(seen)
}

// probePassLine 统计各余弦阈值下会通过的条数与人数；检不出的记录一律算不通过。
func probePassLine(samples []probeSample, column string) string {
	parts := make([]string, 0, len(probeThresholds))
	for _, threshold := range probeThresholds {
		var passing []probeSample
		for _, sample := range samples {
			if sample.cos[column] >= threshold {
				passing = append(passing, sample)
			}
		}
		parts = append(parts, fmt.Sprintf("%.3f: %d条/%d人", threshold, len(passing), probeUsers(passing)))
	}
	return strings.Join(parts, "  ")
}

// probeSpearman 计算两列数的秩相关系数。
func probeSpearman(xs, ys []float64) float64 {
	n := len(xs)
	if n < 3 || n != len(ys) {
		return math.NaN()
	}
	ranks := func(values []float64) []float64 {
		order := make([]int, n)
		for i := range order {
			order[i] = i
		}
		sort.Slice(order, func(a, b int) bool { return values[order[a]] < values[order[b]] })
		result := make([]float64, n)
		for position, index := range order {
			result[index] = float64(position)
		}
		return result
	}
	rankX, rankY := ranks(xs), ranks(ys)
	meanX, meanY := 0.0, 0.0
	for i := 0; i < n; i++ {
		meanX += rankX[i] / float64(n)
		meanY += rankY[i] / float64(n)
	}
	covariance, varianceX, varianceY := 0.0, 0.0, 0.0
	for i := 0; i < n; i++ {
		dx, dy := rankX[i]-meanX, rankY[i]-meanY
		covariance += dx * dy
		varianceX += dx * dx
		varianceY += dy * dy
	}
	if varianceX == 0 || varianceY == 0 {
		return math.NaN()
	}
	return covariance / math.Sqrt(varianceX*varianceY)
}

// TestProbeRehearsal 是探针自身功能的演练，只允许连非真实线上的只读库。
// 证件图与「自拍」都取自库里的真实密文，但两者不是同一个人，结论没有业务含义；
// 目的只是验证「解密 → 各规格 → 比对 → 报告」整条路径能跑通、数字在合理范围。
func TestProbeRehearsal(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PROD_DSN"))
	labels := strings.Split(os.Getenv("VERIFACE_PROBE_KEY_LABELS"), ",")
	if os.Getenv("VERIFACE_PROBE") != "1" || os.Getenv("VERIFACE_PROBE_REHEARSAL") != "1" || dsn == "" ||
		len(labels) == 0 || strings.TrimSpace(labels[0]) == "" {
		t.Skip("演练环境变量未设置")
	}
	if strings.Contains(dsn, probeProdHostMark) {
		t.Fatal("演练模式不得连接真实线上库")
	}
	keys := probeCandidateKeys(t, labels)
	engine, err := face.New(face.DefaultConfig(strings.TrimSpace(os.Getenv("VERIFACE_PROBE_MODEL_DIR"))))
	if err != nil {
		t.Fatalf("加载人脸引擎失败: %v", err)
	}
	defer engine.Close()
	db := probeOpenProd(t, dsn, true)

	var documents, faces []probeProfileRow
	db.Table("identity_profiles").Select("id, developer_id, passport_ciphertext, certified_face_ciphertext").
		Where("passport_ciphertext IS NOT NULL").Order("created_at, id").Limit(6).Scan(&documents)
	db.Table("identity_profiles").Select("id, developer_id, passport_ciphertext, certified_face_ciphertext").
		Where("certified_face_ciphertext IS NOT NULL").Order("created_at, id").Limit(6).Scan(&faces)
	if len(documents) == 0 || len(faces) == 0 {
		t.Skip("库里没有可用的证件图或认证自拍，无法演练")
	}
	t.Logf("演练素材: 证件图 %d 张，认证自拍 %d 张（不是同一个人）", len(documents), len(faces))

	// 「自拍」按旧历史证据的格式重新封装（放在第二张），再走真实的解密与解析路径取回。
	var selfies [][]float32
	for i, row := range faces {
		plain, err := OpenIDSWValue(*row.CertifiedFaceCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "face"))
		if err != nil {
			t.Fatalf("认证自拍解不开: 第 %d 张", i+1)
		}
		scope := row.DeveloperID.String() + ":" + uuid.NewString() + ":verification-history"
		packed, err := probePackHistory(keys[0], scope, plain)
		if err != nil {
			t.Fatalf("封装演练证据失败: %v", err)
		}
		reopened, err := OpenIDSWValue(packed, keys, scope)
		if err != nil {
			t.Fatalf("演练证据解不开: 第 %d 张", i+1)
		}
		selfie, ok := probeSelfie(reopened)
		if !ok || !bytes.Equal(selfie, plain) {
			t.Fatalf("历史证据解析取回的字节与放入的不一致: 第 %d 张", i+1)
		}
		live, _, err := engine.Extract(selfie)
		probeWipe(plain)
		probeWipe(reopened)
		if err != nil {
			t.Fatalf("演练自拍检不出人脸: 第 %d 张", i+1)
		}
		selfies = append(selfies, live)
	}

	oldDistances := []float64{0.42, 0.47, 0.52, 0.57, 0.66, 0.76, 0.86, 0.95}
	samples := make([]probeSample, 0, len(documents))
	docs := make(map[string]*probeDocument, len(documents))
	for i, row := range documents {
		plain, err := OpenIDSWValue(*row.PassportCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "passport"))
		if err != nil {
			t.Fatalf("证件图解不开: 第 %d 张", i+1)
		}
		doc := probeBuildDocument(engine, plain)
		probeWipe(plain)
		if !doc.decoded {
			t.Logf("证件图第 %d 张: 解码失败或检不出人脸", i+1)
			continue
		}
		docs[strconv.Itoa(i)] = doc
		cos := probeCompareAll(engine, doc, selfies[i%len(selfies)])
		for column, value := range cos {
			if !math.IsNaN(value) && (value < -1 || value > 1) {
				t.Fatalf("余弦越界: %s %.4f", column, value)
			}
		}
		// 只重编码、不缩放的规格，特征不应明显偏离原图。
		if reencoded, ok := cos["仅重编码"]; ok && math.Abs(reencoded-cos[probeOriginalColumn]) > 0.2 {
			t.Fatalf("仅重编码相对原图偏移过大: %.3f", reencoded-cos[probeOriginalColumn])
		}
		old := oldDistances[i%len(oldDistances)]
		samples = append(samples, probeSample{
			userIndex: i / 2, old: old, oldPassed: old < probeOldDistanceGate, cos: cos,
			selfie: selfies[(i+1)%len(selfies)], reference: probeReferences(doc),
		})
	}
	if len(samples) == 0 {
		t.Skip("没有可用的证件图")
	}
	// 借第一条样本充当档案完整配对，并换一个用户序号，让「不同用户」的配对在演练里也有样本。
	rehearsalArchive := append([]probeSample{}, samples[0])
	rehearsalArchive[0].userIndex = probeArchiveUserBase
	probeReport(t, engine, samples, rehearsalArchive, docs, 0)
}

// probePackHistory 按旧服务历史证据的格式封装两张照片，第二张是自拍。
func probePackHistory(masterMaterial, scope string, photo []byte) (string, error) {
	header, err := json.Marshal([]map[string]any{
		{"type": "turn_start", "mime_type": "image/jpeg", "timestamp": 1, "size": len(photo)},
		{"type": "selfie", "mime_type": "image/jpeg", "timestamp": nil, "size": len(photo)},
	})
	if err != nil {
		return "", err
	}
	plaintext := make([]byte, 4+len(header)+2*len(photo))
	binary.BigEndian.PutUint32(plaintext[:4], uint32(len(header)))
	copy(plaintext[4:], header)
	copy(plaintext[4+len(header):], photo)
	copy(plaintext[4+len(header)+len(photo):], photo)
	return SealIDSWValue(masterMaterial, scope, plaintext)
}

// probeReport 输出全部聚合结果。
func probeReport(t *testing.T, engine *face.Engine, samples, archive []probeSample,
	documents map[string]*probeDocument, skipped int) {
	t.Helper()
	columns := probeColumns()
	var passed, rejected []probeSample
	for _, sample := range samples {
		if sample.oldPassed {
			passed = append(passed, sample)
		} else {
			rejected = append(rejected, sample)
		}
	}
	// 同人样本 = 历史记录里旧判定通过的 + 档案完整配对；用户序号空间不同，可以直接合并。
	all := make([]probeSample, 0, len(samples)+len(archive))
	all = append(all, samples...)
	all = append(all, archive...)

	t.Logf("== 一、样本概况")
	t.Logf("纳入比对 %d 条：旧判定通过 %d 条（%d 人），旧判定拒绝 %d 条（%d 人）；档案完整配对 %d 行；跳过 %d 条（档案无证件图、证据解不开或自拍检不出人脸）",
		len(samples), len(passed), probeUsers(passed), len(rejected), probeUsers(rejected), len(archive), skipped)

	t.Logf("== 二、证件图各规格：可用性、相对原图的稳定度、体积")
	formats := make(map[string]int)
	var longest []float64
	for _, doc := range documents {
		if doc.decoded {
			formats[doc.format]++
			longest = append(longest, float64(doc.longest))
		}
	}
	longestSummary := probeSummarize(longest)
	t.Logf("可用证件图 %d 张；原图格式分布 %v；原图长边 p10=%.0f p50=%.0f p90=%.0f",
		longestSummary.n, formats, longestSummary.p10, longestSummary.p50, longestSummary.p90)
	t.Logf("规格\t可用张数\t相对原图余弦 p10\t相对原图余弦 p50\tJPEG 字节 p50\t合计 MB\t占原图\t按复核阈值回退")
	var originalTotal, decodedCount int
	for _, doc := range documents {
		if doc.decoded {
			decodedCount++
		}
		originalTotal += doc.originalBytes
	}
	for _, column := range columns {
		var selfCos, sizes []float64
		available, fallback := 0, 0
		for _, doc := range documents {
			if !doc.decoded {
				continue
			}
			if column == probeOriginalColumn {
				sizes = append(sizes, float64(doc.originalBytes))
				available++
				continue
			}
			if size, ok := doc.variantBytes[column]; ok {
				sizes = append(sizes, float64(size))
			} else {
				// 没有生成存储图：缩放或编码失败。
				fallback++
				continue
			}
			value, ok := doc.selfCos[column]
			if !ok {
				// 生成了，但在存储图上检不出人脸。
				fallback++
				continue
			}
			if value < probeReviewThreshold {
				// 复核不通过。
				fallback++
				continue
			}
			available++
			selfCos = append(selfCos, value)
		}
		total := 0.0
		for _, size := range sizes {
			total += size
		}
		selfSummary, sizeSummary := probeSummarize(selfCos), probeSummarize(sizes)
		share := "—"
		if originalTotal > 0 {
			share = fmt.Sprintf("%.0f%%", total/float64(originalTotal)*100)
		}
		stability, fallbackText := "—\t—", "—"
		if column != probeOriginalColumn {
			stability = fmt.Sprintf("%.3f\t%.3f", selfSummary.p10, selfSummary.p50)
			fallbackText = fmt.Sprintf("%d/%d", fallback, decodedCount)
		}
		t.Logf("%s\t%d\t%s\t%.0f\t%.1f\t%s\t%s", column, available, stability, sizeSummary.p50, total/1e6, share, fallbackText)
	}

	t.Logf("== 三、旧判定「通过」的记录（同一个人：档案证件图 vs 当次自拍，共 %d 条）：各规格做参考图时的余弦", len(passed))
	t.Logf("规格\t可用条数\t余弦 p10\t余弦 p50\t余弦 p90\t最低\t| 各余弦阈值下仍通过")
	for _, column := range columns {
		summary := probeSummarize(probeColumnValues(passed, column))
		t.Logf("%s\t%d\t%.3f\t%.3f\t%.3f\t%.3f\t| %s",
			column, summary.n, summary.p10, summary.p50, summary.p90, summary.min, probePassLine(passed, column))
	}

	t.Logf("== 三之二、档案完整配对（已认证用户：档案证件图 vs 档案里的认证自拍，共 %d 行）：各规格做参考图时的余弦", len(archive))
	for _, column := range columns {
		summary := probeSummarize(probeColumnValues(archive, column))
		t.Logf("%s\t%d\t%.3f\t%.3f\t%.3f\t%.3f\t| %s",
			column, summary.n, summary.p10, summary.p50, summary.p90, summary.min, probePassLine(archive, column))
	}

	t.Logf("== 四、旧判定「拒绝」的记录（共 %d 条 / %d 人），按旧距离分段：换成新引擎后各规格的余弦，以及各阈值下会变成通过的数量", len(rejected), probeUsers(rejected))
	for _, column := range columns {
		t.Logf("-- 参考图 = %s", column)
		t.Logf("旧距离段\t条数(人)\t余弦 p10\t余弦 p50\t余弦 p90\t最高\t| 各余弦阈值下会通过")
		for _, bucket := range probeBuckets {
			group := probeSelect(rejected, bucket)
			if len(group) == 0 {
				continue
			}
			summary := probeSummarize(probeColumnValues(group, column))
			t.Logf("%s\t%d(%d)\t%.3f\t%.3f\t%.3f\t%.3f\t| %s",
				bucket, len(group), probeUsers(group), summary.p10, summary.p50, summary.p90, summary.max, probePassLine(group, column))
		}
	}

	t.Logf("== 五、换参考图带来的偏移：同一张自拍下「规格余弦 − 原图余弦」的分布（同人样本共 %d 条）", len(all))
	for _, column := range columns[1:] {
		var deltas []float64
		unavailable, drop05, drop10, rise05 := 0, 0, 0, 0
		for _, sample := range all {
			base, value := sample.cos[probeOriginalColumn], sample.cos[column]
			if math.IsNaN(base) {
				continue
			}
			if math.IsNaN(value) {
				unavailable++
				continue
			}
			delta := value - base
			deltas = append(deltas, delta)
			switch {
			case delta <= -0.10:
				drop10++
			case delta <= -0.05:
				drop05++
			case delta >= 0.05:
				rise05++
			}
		}
		summary := probeSummarize(deltas)
		t.Logf("%s\t偏移 p10=%.3f p50=%.3f p90=%.3f 最低=%.3f\t下降 0.05–0.10: %d 条\t下降 ≥0.10: %d 条\t上升 ≥0.05: %d 条\t规格检不出: %d 条",
			column, summary.p10, summary.p50, summary.p90, summary.min, drop05, drop10, rise05, unavailable)
	}

	// 六、比对效果：同一个规格下，同人配对（同一个人的证件图与自拍）与非同人配对（不同用户的
	// 证件图与自拍）各自的余弦分布。AUC 是随机各取一对时同人分数更高的概率（相等记一半）；
	// 间隔是同人 p10 减去非同人 p90，越大越容易把两者分开。同人样本都是旧口径下通过了认证的人，
	// 这对原图天然有利，比较各规格时要连同这一点一起看。
	t.Logf("== 六、各规格做参考图时的比对效果：同人与非同人")
	same := make([]probeSample, 0, len(passed)+len(archive))
	same = append(same, passed...)
	same = append(same, archive...)
	t.Logf("规格\t非同人对数\t非同人 p50\t非同人 p90\t非同人 p99\t非同人最高\t非同人≥0.65\t同人对数\t同人 p10\t同人 p50\tAUC\t间隔")
	for _, column := range columns {
		var different, identical []float64
		for i, sample := range all {
			reference, ok := sample.reference[column]
			if !ok {
				continue
			}
			for _, step := range [][2]int{{7, 3}, {13, 5}} {
				j := (i*step[0] + step[1]) % len(all)
				if j == i || all[j].userIndex == sample.userIndex {
					continue
				}
				different = append(different, probeCos(engine, reference, all[j].selfie))
			}
		}
		for _, sample := range same {
			identical = append(identical, sample.cos[column])
		}
		different, identical = probeClean(different), probeClean(identical)
		gap := math.NaN()
		if len(different) > 0 && len(identical) > 0 {
			gap = probeAt(identical, 0.1) - probeAt(different, 0.9)
		}
		above := 0
		for _, value := range different {
			if value >= 0.65 {
				above++
			}
		}
		gapText := "—"
		if !math.IsNaN(gap) {
			gapText = fmt.Sprintf("%+.3f", gap)
		}
		t.Logf("%s\t%d\t%s\t%s\t%s\t%s\t%d\t%d\t%s\t%s\t%s\t%s", column,
			len(different), probeText(probeAt(different, 0.5)), probeText(probeAt(different, 0.9)),
			probeText(probeAt(different, 0.99)), probeText(probeAt(different, 1)),
			above, len(identical), probeText(probeAt(identical, 0.1)), probeText(probeAt(identical, 0.5)),
			probeText(probeAUC(identical, different)), gapText)
	}

	// 七、旧距离与新引擎余弦的一致性（原图做参考图）。
	overallOld, overallNew := probePaired(samples, probeOriginalColumn)
	t.Logf("== 七、旧服务距离与新引擎余弦（原图做参考图）的秩相关：全 %s（%d 条）",
		probeText(probeSpearman(overallOld, overallNew)), len(overallOld))
	for _, group := range [][]probeSample{passed, rejected} {
		if len(group) < 3 {
			continue
		}
		old, recent := probePaired(group, probeOriginalColumn)
		t.Logf("    其中旧判定「%s」的 %d 条：%s",
			map[bool]string{true: "通过", false: "拒绝"}[group[0].oldPassed], len(old), probeText(probeSpearman(old, recent)))
	}
}

// probePaired 成对取出旧距离与新引擎余弦，任一缺失的记录一并丢弃。
func probePaired(samples []probeSample, column string) ([]float64, []float64) {
	olds := make([]float64, 0, len(samples))
	news := make([]float64, 0, len(samples))
	for _, sample := range samples {
		if math.IsNaN(sample.old) || math.IsNaN(sample.cos[column]) {
			continue
		}
		olds = append(olds, sample.old)
		news = append(news, sample.cos[column])
	}
	return olds, news
}
