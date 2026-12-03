// UDPay 身份认证适配层入口（复刻 C# FaceService.Adapter.Udpay，设计稿 0006）：
// 独立部署的 /api/v2/identities/* 服务，引擎经 HTTP 复用，数据隔离于 udpay schema。
package main

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"veriface/internal/adapter/udpay"
	"veriface/internal/core/face"
	"veriface/internal/core/ocr"
)

func main() {
	cfg := udpay.LoadConfig()
	if cfg.DatabaseURL == "" {
		slog.Error("DATABASE_URL 未配置")
		os.Exit(1)
	}
	db, err := gorm.Open(postgres.Open(cfg.DatabaseURL), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Warn),
	})
	if err != nil {
		slog.Error("打开 UDPay 数据库失败", "err", err)
		os.Exit(1)
	}
	sqlDB, err := db.DB()
	if err != nil {
		slog.Error("数据库连接失败", "err", err)
		os.Exit(1)
	}
	sqlDB.SetMaxOpenConns(10)
	sqlDB.SetMaxIdleConns(2)
	sqlDB.SetConnMaxLifetime(time.Hour)

	if cfg.AutoMigrate {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		if err := db.WithContext(ctx).Exec(`CREATE SCHEMA IF NOT EXISTS udpay`).Error; err != nil {
			slog.Error("创建 udpay schema 失败", "err", err)
			os.Exit(1)
		}
		if err := db.WithContext(ctx).AutoMigrate(udpay.AllModels()...); err != nil {
			slog.Error("UDPay 表迁移失败", "err", err)
			os.Exit(1)
		}
		for _, index := range udpay.PartialIndexes {
			if err := db.WithContext(ctx).Exec(index).Error; err != nil {
				slog.Error("UDPay 部分索引创建失败", "err", err)
				os.Exit(1)
			}
		}
		cancel()
	}

	identityEngine, closeEngine, err := buildEngine(cfg)
	if err != nil {
		slog.Error("初始化身份引擎失败", "err", err)
		os.Exit(1)
	}
	if closeEngine != nil {
		defer closeEngine()
	}

	server := &udpay.Server{
		Config: cfg,
		Auth: &udpay.Authenticator{
			Config: cfg,
			DB:     db,
		},
		Service: &udpay.Service{
			DB:      db,
			Crypto:  udpay.NewCrypto(cfg.EncryptionKey),
			Engine:  identityEngine,
			Webhook: &udpay.WebhookClient{Config: cfg},
			Config:  cfg,
		},
		StaticRoot: cfg.StaticDir,
	}
	slog.Info("UDPay 适配层已启动", "addr", cfg.ListenAddr, "engine", "core(onnx+ocr)",
		"frontend", cfg.FrontendURL, "auth_mode", int(cfg.AuthMode))
	if err := http.ListenAndServe(cfg.ListenAddr, server.Handler()); err != nil {
		slog.Error("UDPay 适配层退出", "err", err)
		os.Exit(1)
	}
}

// buildEngine 只装配项目内的 CoreEngine：ONNX 人脸 + MiniCPM-OCR。
func buildEngine(cfg udpay.Config) (udpay.Engine, func(), error) {
	faceEngine, err := face.New(face.DefaultConfig(cfg.FaceModelDir))
	if err != nil {
		return nil, nil, err
	}
	// 模型别名固定为 MiniCPM OCR 服务启动时的 --alias（core/ocr 默认 minicpm-ocr）。
	ocrClient := ocr.New(ocr.Config{BaseURL: cfg.OCRBaseURL, Timeout: 5 * time.Minute})
	engine := &udpay.CoreEngine{Face: faceEngine, OCR: ocrClient}
	return engine, faceEngine.Close, nil
}
