// UDPay 身份认证适配层入口（复刻 C# FaceService.Adapter.Udpay，设计稿 0006）：
// 独立部署的 /api/v2/identities/* 服务，引擎经 HTTP 复用，数据隔离于 udpay schema。
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"veriface/internal/adapter/udpay"
	"veriface/internal/core/face"
	"veriface/internal/core/ocr/direction"
	"veriface/internal/core/ocr/llm/einodriver"
	ocrengine "veriface/internal/core/ocr/onnx"
)

// 构建时由 -ldflags -X 注入；/health/live 与启动日志会带上，便于确认线上版本。
var (
	buildVersion  = "dev"
	buildRevision = "unknown"
)

// migrationLockKey 是 udpay 迁移的固定 advisory lock key，避免多副本滚动更新时
// 同时执行 DDL。与 idswyft 的 _migrations 锁语义相同，但使用独立 key。
const migrationLockKey int64 = 0x1d59f73c

func main() {
	cfg := udpay.LoadConfig()
	if cfg.DatabaseURL == "" {
		slog.Error("DATABASE_URL 未配置：镜像不含数据库，必须传外部 PostgreSQL 连接串")
		os.Exit(1)
	}

	// 迁移 Job：与 API 同一镜像，设置 UDPAY_MIGRATE_ONLY=1 执行后退出；
	// 只依赖 DATABASE_URL，不要求 API 密钥。
	if os.Getenv("UDPAY_MIGRATE_ONLY") == "1" {
		db, err := openDatabase(cfg.DatabaseURL)
		if err != nil {
			slog.Error("打开 UDPay 数据库失败", "err", err)
			os.Exit(1)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := migrate(ctx, db); err != nil {
			slog.Error("UDPay 迁移失败", "err", err)
			os.Exit(1)
		}
		slog.Info("UDPay 迁移完成", "version", buildVersion, "revision", buildRevision)
		return
	}

	// 配置校验先于数据库连接：密钥/模式错误无需等 DB 即可暴露。
	if err := validateSecrets(cfg); err != nil {
		slog.Error("启动配置不完整", "err", err)
		os.Exit(1)
	}
	db, err := openDatabase(cfg.DatabaseURL)
	if err != nil {
		slog.Error("打开 UDPay 数据库失败", "err", err)
		os.Exit(1)
	}

	if cfg.AutoMigrate {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		if err := migrate(ctx, db); err != nil {
			cancel()
			slog.Error("UDPay 启动迁移失败", "err", err)
			os.Exit(1)
		}
		cancel()
	}

	identityEngine, closeEngine, err := buildEngine(cfg)
	if err != nil {
		slog.Error("初始化身份引擎失败", "err", err)
		os.Exit(1)
	}

	server := &udpay.Server{
		Config: cfg,
		Auth:   &udpay.Authenticator{Config: cfg},
		Service: &udpay.Service{
			DB:       db,
			Crypto:   udpay.NewCrypto(cfg.EncryptionKey),
			Engine:   identityEngine,
			Webhook:  &udpay.WebhookClient{Config: cfg},
			Config:   cfg,
			Profiles: udpay.NewLegacyProfiles(db, cfg.EncryptionKey, cfg.EncryptionKeyPrevious, cfg.APIKeySecret),
		},
		StaticRoot: cfg.StaticDir,
		Version:    buildVersion,
		Revision:   buildRevision,
	}
	slog.Info("UDPay 适配层已启动", "addr", cfg.ListenAddr, "engine", "core(onnx+ocr)",
		"frontend", cfg.FrontendURL, "auth", "static", "profile_store", "identity_profiles",
		"addr_source", cfg.AddrSource,
		"ocr_provider", cfg.OCRProvider, "ocr_image_mode", cfg.OCRImageMode,
		"cors_source", cfg.CORSOriginsSource, "rate_limit_source", cfg.RateLimitSource,
		"webhook_host_source", cfg.WebhookHostSource, "container_runtime", cfg.InContainer,
		"version", buildVersion, "revision", buildRevision)

	if err := serve(cfg.ListenAddr, server.Handler()); err != nil {
		slog.Error("UDPay 适配层退出", "err", err)
		if closeEngine != nil {
			closeEngine()
		}
		os.Exit(1)
	}
	if closeEngine != nil {
		closeEngine()
	}
	slog.Info("UDPay 适配层已停止", "version", buildVersion)
}

// openDatabase 打开连接池；连接参数对 API 与迁移 Job 共用。
func openDatabase(dsn string) (*gorm.DB, error) {
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Warn),
	})
	if err != nil {
		return nil, err
	}
	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(2)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return db, nil
}

// validateSecrets 在启动时拒绝缺失的关键密钥，避免 Pod 起来后才在请求路径
// 报错，或加密密钥随机生成导致重启后旧数据无法解密。
func validateSecrets(cfg udpay.Config) error {
	if cfg.OCRImageModeInvalid != "" {
		return fmt.Errorf("OCR_IMAGE_MODE 仅支持 multi/single，当前为 %q", cfg.OCRImageModeInvalid)
	}
	profile, err := einodriver.Lookup(cfg.OCRProvider)
	if err != nil {
		return err
	}
	if profile.RequiresKey && strings.TrimSpace(cfg.OCRAPIKey) == "" {
		return fmt.Errorf("OCR_PROVIDER=%s 需要配置 OCR_API_KEY", profile.Name)
	}
	if len(strings.TrimSpace(cfg.EncryptionKey)) < 32 {
		return fmt.Errorf("ENCRYPTION_KEY 必须至少 32 字符")
	}
	if strings.TrimSpace(cfg.DefaultAPIKey) == "" || strings.TrimSpace(cfg.DefaultTenantID) == "" {
		return fmt.Errorf("需要 DEFAULT_API_KEY 与 DEFAULT_TENANT_ID")
	}
	if _, err := uuid.Parse(strings.TrimSpace(cfg.DefaultTenantID)); err != nil {
		return fmt.Errorf("DEFAULT_TENANT_ID 必须是 UUID")
	}
	if strings.TrimSpace(cfg.APIKeySecret) == "" {
		return fmt.Errorf("证件号指纹需要 API_KEY_SECRET")
	}
	return nil
}

// migrate 在单个事务内持有 PostgreSQL advisory lock，保证多副本/Job 并发启动时
// 只有一个实例执行 DDL；事务结束自动释放锁。
func migrate(ctx context.Context, db *gorm.DB) error {
	return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, migrationLockKey).Error; err != nil {
			return fmt.Errorf("获取迁移锁: %w", err)
		}
		if err := tx.AutoMigrate(udpay.AllModels()...); err != nil {
			return fmt.Errorf("UDPay 表迁移: %w", err)
		}
		for _, index := range udpay.PartialIndexes {
			if err := tx.Exec(index).Error; err != nil {
				return fmt.Errorf("UDPay 部分索引: %w", err)
			}
		}
		return nil
	})
}

// serve 启动 HTTP 服务并处理 SIGTERM/SIGINT，给滚动更新留出 25 秒排空时间。
func serve(addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- srv.ListenAndServe()
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	select {
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	slog.Info("收到退出信号，开始排空", "timeout", "25s")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("优雅退出: %w", err)
	}
	return nil
}

// buildEngine 只装配项目内的 CoreEngine：ONNX 人脸 + 大模型 OCR；
// doc-ori 方向分类模型用于 OCR 前置方向归一，缺失时告警并降级为不旋转。
func buildEngine(cfg udpay.Config) (udpay.Engine, func(), error) {
	profile, err := einodriver.Lookup(cfg.OCRProvider)
	if err != nil {
		return nil, nil, err
	}
	faceEngine, err := face.New(face.DefaultConfig(cfg.FaceModelDir))
	if err != nil {
		return nil, nil, err
	}
	var orient *direction.Normalizer
	closers := []func(){faceEngine.Close}
	if runner, derr := ocrengine.OpenDocOri(cfg.OCRModelDir); derr != nil {
		slog.Warn("文档方向模型未加载，OCR 方向归一降级为不旋转",
			"dir", cfg.OCRModelDir, "err", derr)
	} else {
		orient = direction.New(runner)
		closers = append(closers, runner.Close)
	}
	ocrClient, err := einodriver.New(context.Background(), einodriver.Config{
		Profile: profile, BaseURL: cfg.OCRBaseURL, Model: cfg.OCRModel,
		APIKey: cfg.OCRAPIKey, Timeout: cfg.OCRTimeout,
	})
	if err != nil {
		for _, closeFn := range closers {
			closeFn()
		}
		return nil, nil, err
	}
	engine := &udpay.CoreEngine{Face: faceEngine, OCR: ocrClient, Orient: orient,
		ImageMode: cfg.OCRImageMode, PromptFamily: profile.PromptFamily}
	return engine, func() {
		for _, closeFn := range closers {
			closeFn()
		}
	}, nil
}
