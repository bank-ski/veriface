package infra

// 临时探针：把线上 idswyft identity_profiles 的巴西证件（br_cin/br_rg/br_cnh）
// 逐行解密导出到本地目录归类，用完可删。复用 idswyft_legacy.go 的信封解密；
// 密钥只经环境变量传入；连接强制只读。身份校验只认库名 + 只读标记
// （probeOpenProd 的 goHistory=false 前提已被 veriface 部署后的 AutoMigrate 打破）。

import (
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
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	exportDefaultDir   = "/Users/johana/Desktop/巴西证件"
	exportProgressFile = ".brazil_export_progress.json"
	exportBatchSize    = 50
)

type exportProgress struct {
	LastID  string          `json:"last_id"`
	NextSeq map[string]int  `json:"next_seq"`
	Done    map[string]bool `json:"done"`
	Count   int             `json:"count"`
}

// TestProbeBrazilExport 逐行拉取→解密→归类写盘。
func TestProbeBrazilExport(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_PROD_DSN"))
	labels := strings.Split(strings.TrimSpace(os.Getenv("VERIFACE_PROBE_KEY_LABELS")), ",")
	exportDir := strings.TrimSpace(os.Getenv("VERIFACE_PROBE_EXPORT_DIR"))
	if exportDir == "" {
		exportDir = exportDefaultDir
	}
	if os.Getenv("VERIFACE_PROBE") != "1" || dsn == "" || len(labels) == 0 || strings.TrimSpace(labels[0]) == "" {
		t.Skip("探针环境变量未设置")
	}
	if os.Getenv("VERIFACE_PROBE_ALLOW") != probeProdAllow || !strings.Contains(dsn, probeProdHostMark) {
		t.Fatal("只允许对已授权的真实线上库做只读导出")
	}
	keys := probeCandidateKeys(t, labels)
	db := exportOpenReadOnly(t, dsn)

	progress := loadExportProgress(t, exportDir)
	dirOf := map[string]string{"br_cin": "CIN", "br_rg": "RG", "br_cnh": "CNH", "passport": "PASSPORT"}

	front, back, fields, faces, fail, skip := 0, 0, 0, 0, 0, 0
	// 全量模式：游标从头开始，Done 集合跳过已导出行，补上空类型人脸/passport 行。
	lastID := uuid.MustParse(progress.LastID)
	if os.Getenv("VERIFACE_PROBE_FULL_SCAN") == "1" {
		lastID = uuid.Nil
	}
	// 先轻量拉 id 列表（跳过已导出行时不必传输 MB 级密文列），再单行取数处理。
	for {
		var ids []uuid.UUID
		if err := db.Model(&IdentityProfileRow{}).
			Where("id > ? AND (passport_ciphertext IS NOT NULL OR certified_face_ciphertext IS NOT NULL)", lastID).
			Order("id ASC").Limit(exportBatchSize).Pluck("id", &ids).Error; err != nil {
			t.Fatalf("拉取 id 列表失败: %v", err)
		}
		if len(ids) == 0 {
			break
		}
		for _, id := range ids {
			lastID = id
			progress.LastID = id.String()
			if progress.Done[id.String()] {
				skip++
				continue
			}
			row, ok := fetchRowRetry(t, db, id)
			if !ok {
				fail++
				progress.Done[id.String()] = true
				continue
			}
			dirName := ""
			if row.DocumentType != nil {
				dirName = dirOf[strings.TrimSpace(*row.DocumentType)]
			}
			if row.PassportCiphertext != nil {
				if dirName == "" {
					fail++
					t.Logf("[失败] id=%s 未知证件类型 %q，跳过", row.ID, *row.DocumentType)
					progress.Done[row.ID.String()] = true
					continue
				}
				if err := exportOneRow(t, row, keys, exportDir, dirName, progress); err != nil {
					fail++
					t.Logf("[失败] id=%s type=%s: %v", row.ID, *row.DocumentType, err)
				} else {
					progress.Count++
					front++
					if row.DocumentBackCiphertext != nil {
						back++
					}
					fields++
				}
			} else {
				// 无证件档案：只有人脸照片（空类型行）。
				if err := exportFaceOnly(t, row, keys, exportDir, progress); err != nil {
					fail++
					t.Logf("[失败] id=%s face: %v", row.ID, err)
				} else {
					progress.Count++
					faces++
				}
			}
			progress.Done[row.ID.String()] = true
		}
		saveExportProgress(t, exportDir, progress)
	}
	t.Logf("导出完成: 本次新增 %d 张正面 / %d 张反面 / %d 份字段 / %d 张人脸, 跳过 %d, 失败 %d", front, back, fields, faces, skip, fail)
}

// fetchRowRetry 单行拉取（含密文列），网络闪断重试 3 次。
func fetchRowRetry(t *testing.T, db *gorm.DB, id uuid.UUID) (*IdentityProfileRow, bool) {
	t.Helper()
	for attempt := 1; attempt <= 3; attempt++ {
		var row IdentityProfileRow
		if err := db.Where("id = ?", id).Take(&row).Error; err != nil {
			t.Logf("拉取 %s 第 %d 次失败: %v", id, attempt, err)
			time.Sleep(time.Duration(attempt*2) * time.Second)
			continue
		}
		return &row, true
	}
	return nil, false
}

// exportFaceOnly 导出只有人脸照片的空档案行到 FACE/{seq}/。
func exportFaceOnly(t *testing.T, row *IdentityProfileRow, keys []string, exportDir string, progress *exportProgress) error {
	t.Helper()
	if row.CertifiedFaceCiphertext == nil {
		return fmt.Errorf("既无证件也无人脸")
	}
	faceBytes, err := OpenIDSWValue(*row.CertifiedFaceCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "face"))
	if err != nil {
		return fmt.Errorf("人脸: %w", err)
	}
	mime, ok := domain.DetectStoredImageMime(faceBytes)
	if !ok {
		return fmt.Errorf("人脸不是 jpeg/png (%d 字节)", len(faceBytes))
	}
	const dirName = "FACE"
	seq := progress.NextSeq[dirName]
	target := filepath.Join(exportDir, dirName, strconv.Itoa(seq))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png"}[mime]
	if err := os.WriteFile(filepath.Join(target, "人脸"+ext), faceBytes, 0o644); err != nil {
		return err
	}
	progress.NextSeq[dirName] = seq + 1
	return nil
}

// exportOpenProd 的只读变体：同样在连接参数层强制只读并核对库名，
// 但不再要求 go_history 不存在（veriface 上线后 AutoMigrate 已建 identity_history）。
func exportOpenReadOnly(t *testing.T, dsn string) *gorm.DB {
	t.Helper()
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal("连接串无法解析")
	}
	cfg.RuntimeParams["default_transaction_read_only"] = "on"
	cfg.RuntimeParams["statement_timeout"] = "300000"
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: stdlib.OpenDB(*cfg)}), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("连接失败: %v", err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal("连接池不可用")
	}
	pool.SetMaxOpenConns(2)

	var dbName, readOnly string
	db.Raw("SELECT current_database()").Scan(&dbName)
	db.Raw("SHOW default_transaction_read_only").Scan(&readOnly)
	var profiles int64
	db.Table("identity_profiles").Count(&profiles)
	t.Logf("连接身份: 库=%s 只读=%s 档案表 %d 行", dbName, readOnly, profiles)
	if dbName != probeProdDatabase || readOnly != "on" {
		t.Fatal("连接不是预期的只读库，停止")
	}
	return db
}

// exportOneRow 解密单行并写入 {dir}/{seq}/。
func exportOneRow(t *testing.T, row *IdentityProfileRow, keys []string, exportDir, dirName string, progress *exportProgress) error {
	frontBytes, err := OpenIDSWValue(*row.PassportCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "passport"))
	if err != nil {
		return fmt.Errorf("正面: %w", err)
	}
	var backBytes []byte
	if row.DocumentBackCiphertext != nil {
		backBytes, err = OpenIDSWValue(*row.DocumentBackCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "document-back"))
		if err != nil {
			return fmt.Errorf("反面: %w", err)
		}
	}
	fieldsBytes, err := OpenIDSWValue(*row.PassportFieldsCiphertext, keys, IDSWScope(row.DeveloperID, row.ID, "fields"))
	if err != nil {
		return fmt.Errorf("字段: %w", err)
	}

	seq := progress.NextSeq[dirName]
	target := filepath.Join(exportDir, dirName, strconv.Itoa(seq))
	if err := os.MkdirAll(target, 0o755); err != nil {
		return err
	}
	frontMime, ok := domain.DetectStoredImageMime(frontBytes)
	if !ok {
		return fmt.Errorf("正面不是 jpeg/png (%d 字节)", len(frontBytes))
	}
	ext := map[string]string{"image/jpeg": ".jpg", "image/png": ".png"}[frontMime]
	if err := os.WriteFile(filepath.Join(target, "正面"+ext), frontBytes, 0o644); err != nil {
		return err
	}
	if backBytes != nil {
		backMime, ok := domain.DetectStoredImageMime(backBytes)
		if !ok {
			return fmt.Errorf("反面不是 jpeg/png (%d 字节)", len(backBytes))
		}
		extB := map[string]string{"image/jpeg": ".jpg", "image/png": ".png"}[backMime]
		if err := os.WriteFile(filepath.Join(target, "反面"+extB), backBytes, 0o644); err != nil {
			return err
		}
	}
	var pretty map[string]any
	if json.Unmarshal(fieldsBytes, &pretty) == nil {
		if b, err := json.MarshalIndent(pretty, "", "  "); err == nil {
			_ = os.WriteFile(filepath.Join(target, "info.json"), b, 0o644)
		}
	} else {
		_ = os.WriteFile(filepath.Join(target, "info.json.txt"), fieldsBytes, 0o644)
	}
	progress.NextSeq[dirName] = seq + 1
	return nil
}

// loadExportProgress 读进度；首次运行或进度缺目录键时扫描现有目录确定起始序号。
func loadExportProgress(t *testing.T, exportDir string) *exportProgress {
	t.Helper()
	p := &exportProgress{NextSeq: map[string]int{}, Done: map[string]bool{}}
	raw, err := os.ReadFile(filepath.Join(exportDir, exportProgressFile))
	resumed := err == nil && json.Unmarshal(raw, p) == nil && p.NextSeq != nil && p.Done != nil && p.NextSeq["CIN"] > 0
	if !resumed {
		p.NextSeq = map[string]int{}
		p.Done = map[string]bool{}
		p.LastID = uuid.Nil.String()
	}
	for _, dirName := range []string{"CIN", "RG", "CNH", "PASSPORT", "FACE"} {
		if p.NextSeq[dirName] > 0 {
			continue
		}
		max := 0
		entries, err := os.ReadDir(filepath.Join(exportDir, dirName))
		if err == nil {
			for _, e := range entries {
				if n, err := strconv.Atoi(e.Name()); err == nil && n > max {
					max = n
				}
			}
		}
		p.NextSeq[dirName] = max + 1
	}
	if resumed {
		t.Logf("续跑: 上次进度 last_id=%s 已完成 %d 条", p.LastID, p.Count)
	} else {
		t.Logf("首次运行: 起始序号 CIN=%d RG=%d CNH=%d PASSPORT=%d FACE=%d",
			p.NextSeq["CIN"], p.NextSeq["RG"], p.NextSeq["CNH"], p.NextSeq["PASSPORT"], p.NextSeq["FACE"])
	}
	return p
}

func saveExportProgress(t *testing.T, exportDir string, p *exportProgress) {
	t.Helper()
	b, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(filepath.Join(exportDir, exportProgressFile), b, 0o644)
}
