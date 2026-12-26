package infra

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// migrationLockKey 是 udpay 迁移的固定 advisory lock key，避免多副本滚动更新时
// 同时执行 DDL。与 idswyft 的 _migrations 锁语义相同，但使用独立 key。
const migrationLockKey int64 = 0x1d59f73c

// Database 包装 GORM 连接池，提供就绪检查与迁移。
type Database struct {
	DB *gorm.DB
}

// OpenDatabase 打开连接池；连接参数对 API 与迁移 Job 共用。
func OpenDatabase(dsn string) (*Database, error) {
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
	return &Database{DB: db}, nil
}

// Ping 检查数据库可用性，供就绪探针使用。
func (d *Database) Ping(ctx context.Context) error {
	if d == nil || d.DB == nil {
		return errors.New("数据库未初始化")
	}
	sqlDB, err := d.DB.DB()
	if err != nil {
		return err
	}
	return sqlDB.PingContext(ctx)
}

// Migrate 在单个事务内持有 PostgreSQL advisory lock，保证多副本/Job 并发启动时
// 只有一个实例执行 DDL；事务结束自动释放锁。
func (d *Database) Migrate(ctx context.Context) error {
	if d == nil || d.DB == nil {
		return errors.New("数据库未初始化")
	}
	return d.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`SELECT pg_advisory_xact_lock(?)`, migrationLockKey).Error; err != nil {
			return fmt.Errorf("获取迁移锁: %w", err)
		}
		if err := tx.AutoMigrate(AllModels()...); err != nil {
			return fmt.Errorf("UDPay 表迁移: %w", err)
		}
		for _, index := range PartialIndexes {
			if err := tx.Exec(index).Error; err != nil {
				return fmt.Errorf("UDPay 部分索引: %w", err)
			}
		}
		return nil
	})
}
