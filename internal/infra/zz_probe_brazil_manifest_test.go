package infra

// 临时探针：为已导出的巴西证件目录生成 数据库记录 ID ↔ 本地序号 的映射清单。
// 思路：线上 passport_digest 与本地图片按 domain.DocumentDigest 同口径复算匹配；
// FACE 行拉人脸密文解密后按 sha256 匹配。用完可删。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"veriface/internal/domain"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TestProbeBrazilManifest 生成 {导出目录}/id映射.tsv。
func TestProbeBrazilManifest(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PROD_DSN"))
	labels := strings.Split(strings.TrimSpace(os.Getenv("VERIFACE_PROBE_KEY_LABELS")), ",")
	labels = strings.Split(strings.TrimSpace(labels[0]), ",") // 占位防误用
	exportDir := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_EXPORT_DIR"))
	if exportDir == "" {
		exportDir = exportDefaultDir
	}
	if os.Getenv("VERIFACE_PROBE") != "1" || dsn == "" || len(labels) == 0 || strings.TrimSpace(labels[0]) == "" {
		t.Skip("探针环境变量未设置")
	}
	if os.Getenv("VERIFACE_PROBE_ALLOW") != probeProdAllow || !strings.Contains(dsn, probeProdHostMark) {
		t.Fatal("只允许对已授权的真实线上库做只读核对")
	}
	keys := probeCandidateKeys(t, labels)
	db := exportOpenReadOnly(t, dsn)

	// 1) 线上轻量列：有证件摘要的行。
	type docRow struct {
		ID        uuid.UUID `gorm:"column:id"`
		DocType   string    `gorm:"column:document_type"`
		Digest    string    `gorm:"column:passport_digest"`
		ExtUserID string    `gorm:"column:external_user_id"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	// docRowFull 在兜底匹配中嵌入 docRow 并补充 developer_id 与字段密文。
	var docs []docRow
	if err := db.Table("identity_profiles").
		Select("id, document_type, passport_digest, external_user_id, created_at").
		Where("passport_digest IS NOT NULL").Find(&docs).Error; err != nil {
		t.Fatalf("拉摘要行失败: %v", err)
	}
	byDigest := make(map[string]docRow, len(docs))
	for _, r := range docs {
		byDigest[r.Digest] = r
	}
	t.Logf("线上带证件摘要的行: %d", len(docs))

	// 2) 本地按目录复算摘要并匹配。
	type entry struct {
		dirType, seq, profileID, extUser, createdAt, status string
	}
	var out []entry
	dirTypeOf := map[string]string{"CIN": "br_cin", "RG": "br_rg", "CNH": "br_cnh", "PASSPORT": "passport"}
	matched, manual := 0, 0
	matchedRowIDs := map[uuid.UUID]bool{}
	var unmatchedDirs []entry
	for _, dirName := range []string{"CIN", "RG", "CNH", "PASSPORT"} {
		base := filepath.Join(exportDir, dirName)
		entries, err := os.ReadDir(base)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if _, err := strconv.Atoi(e.Name()); err != nil {
				continue
			}
			seq := e.Name()
			front := readFirst(filepath.Join(base, seq), "正面")
			back := readFirst(filepath.Join(base, seq), "反面")
			if front == nil {
				out = append(out, entry{dirName, seq, "", "", "", "缺正面图"})
				continue
			}
			docType := dirTypeOf[dirName]
			digest := domain.DocumentDigest(docType, front, back)
			if r, ok := byDigest[digest]; ok {
				matched++
				matchedRowIDs[r.ID] = true
				out = append(out, entry{dirName, seq, r.ID.String(), r.ExtUserID,
					r.CreatedAt.Local().Format("2006-01-02 15:04:05"), "匹配"})
			} else {
				unmatchedDirs = append(unmatchedDirs, entry{dirName, seq, "", "", "", ""})
			}
		}
	}

	// 2b) 兜底：摘要没对上的目录，多为用户重传后线上行图片已替换。
	// 把摘要未命中的线上行解出字段，按 info.json 的证件号比对。
	if len(unmatchedDirs) > 0 {
		// 扁平结构体（嵌入结构体在 GORM 扫描下不稳定，勿改回）。
		type docRowFull struct {
			ID        uuid.UUID `gorm:"column:id"`
			DocType   string    `gorm:"column:document_type"`
			Digest    string    `gorm:"column:passport_digest"`
			ExtUserID string    `gorm:"column:external_user_id"`
			CreatedAt time.Time `gorm:"column:created_at"`
			Developer uuid.UUID `gorm:"column:developer_id"`
			Fields    string    `gorm:"column:passport_fields_ciphertext"`
		}
		var leftovers []docRowFull
		if err := db.Table("identity_profiles").
			Select("id, document_type, passport_digest, external_user_id, created_at, developer_id, passport_fields_ciphertext").
			Where("passport_digest IS NOT NULL").Find(&leftovers).Error; err != nil {
			t.Fatalf("拉兜底行失败: %v", err)
		}
		byNumber := map[string]docRowFull{}
		decErr, noNumber, already := 0, 0, 0
		for i := range leftovers {
			r := &leftovers[i]
			if matchedRowIDs[r.ID] {
				already++
				continue
			}
			plain, err := OpenIDSWValue(r.Fields, keys, IDSWScope(r.Developer, r.ID, "fields"))
			if err != nil {
				decErr++
				t.Logf("[兜底解密失败] %s: %v", r.ID, err)
				continue
			}
			var fields struct {
				DocumentNumber string `json:"document_number"`
			}
			if json.Unmarshal(plain, &fields) != nil || fields.DocumentNumber == "" {
				noNumber++
				continue
			}
			byNumber[fields.DocumentNumber] = docRowFull{
				ID: r.ID, DocType: r.DocType, Digest: r.Digest, ExtUserID: r.ExtUserID,
				CreatedAt: r.CreatedAt, Developer: r.Developer, Fields: r.Fields,
			}
		}
		t.Logf("兜底按证件号匹配: 待定目录 %d, 线上候选行 %d (共 %d 行: 已匹配 %d, 解密失败 %d, 无证件号 %d)",
			len(unmatchedDirs), len(byNumber), len(leftovers), already, decErr, noNumber)
		for _, e := range unmatchedDirs {
			number := localDocumentNumber(t, filepath.Join(exportDir, e.dirType, e.seq))
			if number == "" {
				e.status = "未匹配(人工样本?)"
				manual++
				out = append(out, e)
				continue
			}
			if r, ok := byNumber[number]; ok {
				matched++
				out = append(out, entry{e.dirType, e.seq, r.ID.String(), r.ExtUserID,
					r.CreatedAt.Local().Format("2006-01-02 15:04:05"), "匹配(按证件号,线上图已更新)"})
			} else {
				e.status = "未匹配(人工样本?)"
				manual++
				out = append(out, e)
			}
		}
		t.Logf("兜底按证件号匹配: 待定目录 %d, 线上候选行 %d", len(unmatchedDirs), len(byNumber))
	}

	// 3) FACE 行：拉人脸密文解密按 sha256 匹配（图小，总量仅几 MB）。
	type faceRow struct {
		ID        uuid.UUID `gorm:"column:id"`
		Developer uuid.UUID `gorm:"column:developer_id"`
		Face      string    `gorm:"column:certified_face_ciphertext"`
		ExtUserID string    `gorm:"column:external_user_id"`
		CreatedAt time.Time `gorm:"column:created_at"`
	}
	var faces []faceRow
	if err := db.Table("identity_profiles").
		Select("id, developer_id, certified_face_ciphertext, external_user_id, created_at").
		Where("passport_ciphertext IS NULL AND certified_face_ciphertext IS NOT NULL").Find(&faces).Error; err != nil {
		t.Fatalf("拉人脸行失败: %v", err)
	}
	byFace := make(map[string]faceRow, len(faces))
	for i := range faces {
		f := &faces[i]
		for attempt := 1; attempt <= 3; attempt++ {
			plain, err := OpenIDSWValue(f.Face, keys, IDSWScope(f.Developer, f.ID, "face"))
			if err == nil {
				sum := sha256.Sum256(plain)
				byFace[hex.EncodeToString(sum[:])] = *f
				break
			} else if attempt == 3 {
				t.Logf("[失败] 人脸 %s 解密: %v", f.ID, err)
			}
		}
	}
	faceBase := filepath.Join(exportDir, "FACE")
	if entries, err := os.ReadDir(faceBase); err == nil {
		for _, e := range entries {
			if _, err := strconv.Atoi(e.Name()); err != nil {
				continue
			}
			seq := e.Name()
			face := readFirst(filepath.Join(faceBase, seq), "人脸")
			if face == nil {
				out = append(out, entry{"FACE", seq, "", "", "", "缺人脸图"})
				continue
			}
			sum := sha256.Sum256(face)
			if r, ok := byFace[hex.EncodeToString(sum[:])]; ok {
				matched++
				out = append(out, entry{"FACE", seq, r.ID.String(), r.ExtUserID,
					r.CreatedAt.Local().Format("2006-01-02 15:04:05"), "匹配"})
			} else {
				manual++
				out = append(out, entry{"FACE", seq, "", "", "", "未匹配(人工样本?)"})
			}
		}
	}

	// 4) 写映射清单。
	var b strings.Builder
	b.WriteString("\ufeff类型\t序号\tprofile_id\texternal_user_id\t线上创建时间\t状态\n")
	for _, e := range out {
		fmt.Fprintf(&b, "%s\t%s\t%s\t%s\t%s\t%s\n", e.dirType, e.seq, e.profileID, e.extUser, e.createdAt, e.status)
	}
	path := filepath.Join(exportDir, "id映射.tsv")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatalf("写映射失败: %v", err)
	}
	t.Logf("映射完成: 匹配 %d, 未匹配 %d, 共 %d -> %s", matched, manual, len(out), path)
}

// readFirst 在目录里找前缀 matching 的图片文件（正面/反面/人脸，jpg 或 png）。
func readFirst(dir, prefix string) []byte {
	for _, ext := range []string{".jpg", ".png", ".jpeg", ".webp"} {
		if b, err := os.ReadFile(filepath.Join(dir, prefix+ext)); err == nil {
			return b
		}
	}
	return nil
}

func isNumeric(s string) bool { _, err := strconv.Atoi(s); return err == nil }

// localDocumentNumber 读目录里 info.json 的 document_number（兜底匹配用）。
func localDocumentNumber(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "info.json"))
	if err != nil {
		return ""
	}
	var fields struct {
		DocumentNumber string `json:"document_number"`
	}
	if json.Unmarshal(b, &fields) != nil {
		return ""
	}
	return fields.DocumentNumber
}

var _ = gorm.Config{} // 保持 gorm 导入（连接由 exportOpenReadOnly 提供）
