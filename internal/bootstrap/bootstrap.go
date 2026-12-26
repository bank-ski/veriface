// Package bootstrap 是 UDPay 身份认证适配层的组合根：加载配置、校验密钥、
// 打开数据库与迁移、装配引擎与各层实现、启动 HTTP 服务并优雅退出。
package bootstrap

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

	"veriface/internal/api"
	"veriface/internal/app"
	"veriface/internal/core/face"
	"veriface/internal/core/llm/openai"
	"veriface/internal/core/ocr/direction"
	ocrengine "veriface/internal/core/ocr/onnx"
	"veriface/internal/domain"
	"veriface/internal/infra"
)

// Run 运行 UDPay 适配层；返回非 nil 表示启动或运行失败。
func Run(version, revision string) error {
	cfg := infra.LoadConfig()
	if cfg.DatabaseURL == "" {
		return errors.New("DATABASE_URL 未配置：镜像不含数据库，必须传外部 PostgreSQL 连接串")
	}

	// 迁移 Job：与 API 同一镜像，设置 UDPAY_MIGRATE_ONLY=1 执行后退出；
	// 只依赖 DATABASE_URL，不要求 API 密钥。
	if os.Getenv("UDPAY_MIGRATE_ONLY") == "1" {
		db, err := infra.OpenDatabase(cfg.DatabaseURL)
		if err != nil {
			return fmt.Errorf("打开 UDPay 数据库失败: %w", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		if err := db.Migrate(ctx); err != nil {
			return fmt.Errorf("UDPay 迁移失败: %w", err)
		}
		slog.Info("UDPay 迁移完成", "version", version, "revision", revision)
		return nil
	}

	// 配置校验先于数据库连接：密钥/模式错误无需等 DB 即可暴露。
	if err := validateSecrets(cfg); err != nil {
		return fmt.Errorf("启动配置不完整: %w", err)
	}
	db, err := infra.OpenDatabase(cfg.DatabaseURL)
	if err != nil {
		return fmt.Errorf("打开 UDPay 数据库失败: %w", err)
	}

	if cfg.AutoMigrate {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		err := db.Migrate(ctx)
		cancel()
		if err != nil {
			return fmt.Errorf("UDPay 启动迁移失败: %w", err)
		}
	}

	identityEngine, closeEngine, err := buildEngine(cfg)
	if err != nil {
		return fmt.Errorf("初始化身份引擎失败: %w", err)
	}
	defer closeEngine()

	server := newServer(cfg, db, identityEngine, version, revision)
	slog.Info("UDPay 适配层已启动", "addr", cfg.ListenAddr, "engine", "core(onnx+ocr)",
		"frontend", cfg.App.FrontendURL, "auth", "static", "profile_store", "identity_profiles",
		"addr_source", cfg.AddrSource,
		"ocr_provider", cfg.OCRProvider, "ocr_image_mode", cfg.OCRImageMode,
		"cors_source", cfg.CORSOriginsSource, "rate_limit_source", cfg.RateLimitSource,
		"webhook_host_source", cfg.WebhookHostSource, "container_runtime", cfg.App.InContainer,
		"version", version, "revision", revision)

	if err := serve(cfg.ListenAddr, server.Handler()); err != nil {
		return err
	}
	slog.Info("UDPay 适配层已停止", "version", version)
	return nil
}

// newServer 装配各层实现：仓储与端口绑定 infra，用例编排在 app，HTTP 协议接入在 api。
func newServer(cfg infra.Config, db *infra.Database, engine app.Engine, version, revision string) *api.Server {
	profiles := infra.NewProfileRepository(db.DB, cfg.EncryptionKey, cfg.EncryptionKeyPrevious)
	service := &app.Service{
		Config:        cfg.App,
		Repos:         infra.NewRepositories(db.DB, profiles),
		Tx:            infra.NewTxManager(db.DB, profiles),
		Crypto:        infra.NewCrypto(cfg.EncryptionKey),
		Engine:        engine,
		Webhook:       infra.NewWebhookClient(cfg.App),
		Archiver:      infra.NewArchiver(),
		CallbackHosts: infra.CallbackHostValidator{},
	}
	return &api.Server{
		Config: api.Config{
			RateLimitPerMinute: cfg.RateLimitPerMinute,
			RateLimitEnabled:   cfg.RateLimitEnabled,
			CorsAllowOrigins:   cfg.CorsAllowOrigins,
		},
		Auth:       infra.NewAuthenticator(cfg),
		Service:    service,
		Ready:      db,
		StaticRoot: cfg.StaticDir,
		Version:    version,
		Revision:   revision,
	}
}

// validateSecrets 在启动时拒绝缺失的关键密钥，避免 Pod 起来后才在请求路径
// 报错，或加密密钥随机生成导致重启后旧数据无法解密。
func validateSecrets(cfg infra.Config) error {
	if cfg.OCRImageModeInvalid != "" {
		return fmt.Errorf("OCR_IMAGE_MODE 仅支持 multi/single，当前为 %q", cfg.OCRImageModeInvalid)
	}
	provider, err := openai.LookupProvider(cfg.OCRProvider)
	if err != nil {
		return err
	}
	if provider.RequiresAPIKey && strings.TrimSpace(cfg.OCRAPIKey) == "" {
		return fmt.Errorf("OCR_PROVIDER=%s 需要配置 OCR_API_KEY", provider.Name)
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
	if strings.TrimSpace(cfg.App.APIKeySecret) == "" {
		return fmt.Errorf("证件号指纹需要 API_KEY_SECRET")
	}
	if err := domain.ValidateLivenessSettings(cfg.App.LivenessActionsCount, cfg.App.LivenessFramesPerAction, cfg.App.LivenessActionPassRatio); err != nil {
		return fmt.Errorf("活体动作配置无效: %w", err)
	}
	return nil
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
func buildEngine(cfg infra.Config) (app.Engine, func(), error) {
	provider, err := openai.LookupProvider(cfg.OCRProvider)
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
	ocrClient, err := openai.NewClient(context.Background(), openai.Config{
		Provider: provider, BaseURL: cfg.OCRBaseURL, Model: cfg.OCRModel,
		APIKey: cfg.OCRAPIKey, Timeout: cfg.OCRTimeout,
	})
	if err != nil {
		for _, closeFn := range closers {
			closeFn()
		}
		return nil, nil, err
	}
	closeAll := func() {
		for _, closeFn := range closers {
			closeFn()
		}
	}
	engine := &infra.CoreEngine{Face: faceEngine, OCR: ocrClient, Orient: orient,
		ImageMode: cfg.OCRImageMode, PromptTemplate: provider.PromptTemplate}
	return engine, closeAll, nil
}
