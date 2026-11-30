package app

// 启动前的 schema 准备。
//
// V3.10 起不再只是「缺表就拒绝」：启动时先比对 schema_migrations 与二进制内嵌迁移序列，
// writer 模式下按需自动补齐；数据库版本高于程序、迁移记录有缺口、shadow 只读实例
// 或显式关闭自动迁移时，一律拒绝启动并返回可执行的修复指令。
//
// 自动迁移仍然只在启动阶段、拿到 MySQL advisory lock 后执行，避免多副本滚动发布时并发 DDL；
// 空库不会被隐式初始化，必须先用 -init-db 建表。

import (
	"errors"
	"fmt"
	"log"
	"strings"

	"github.com/hulisang/vmqfox-backend/internal/adapter/mysql"
	"github.com/hulisang/vmqfox-backend/internal/config"
	"gorm.io/gorm"
)

// PrepareSchema 是服务启动前的数据库准备入口：
// 先比对 schema 版本并按需自动迁移，再确认关键表存在。
//
// 自动迁移只在 writer 模式且 VMQ_AUTO_MIGRATE=true 时执行；
// shadow 只读实例会拒绝写库，避免滚动发布时两边同时 DDL。
func PrepareSchema(db *gorm.DB, cfg config.Config, logger *log.Logger) error {
	result, err := mysql.PrepareSchema(db, mysql.PrepareOptions{
		AutoMigrate: cfg.Runtime.AutoMigrate,
		AllowWrite:  cfg.Runtime.CanWrite(),
	})
	if err != nil {
		return err
	}
	if logger != nil {
		if result.Applied > 0 {
			logger.Printf("数据库自动迁移完成：schema %d → %d，本次应用 %d 条迁移", result.From, result.To, result.Applied)
		} else {
			logger.Printf("数据库 schema 已是最新（版本 %d）", result.To)
		}
	}
	return EnsureSchema(db)
}

// requiredSchemaTables 是服务能正常工作的最小表集合。
//
// 只列「缺了必然导致运行时错误」的表：settings 与 orders 是核心，merchants 与
// merchant_keys 是 EPay 多商户引入的（生命周期任务每轮都会读商户关单窗口）。
// 不列 payment_events/notification_outbox 这类可选链路表——缺它们只影响通知，
// 不该拦住整个服务启动。
var requiredSchemaTables = []string{"settings", "orders", "merchants", "merchant_keys"}

// EnsureSchema 在启动前确认关键表存在，缺失时返回带修复指令的错误。
func EnsureSchema(db *gorm.DB) error {
	if db == nil {
		return errors.New("数据库连接未初始化")
	}
	missing := missingSchemaTables(func(table string) bool {
		return db.Migrator().HasTable(table)
	})
	if len(missing) > 0 {
		return fmt.Errorf(
			"数据库缺少关键表 [%s]：请先执行 `vmqfox-api -migrate` 完成迁移（全新库请用 `-init-db` 或 `-init-admin`）",
			strings.Join(missing, ", "),
		)
	}
	return nil
}

// missingSchemaTables 抽成纯函数便于单测：只依赖一个「表是否存在」的判定，
// 不需要真库也能覆盖「缺哪张表、怎么排序」这些逻辑。
func missingSchemaTables(exists func(string) bool) []string {
	missing := make([]string, 0, len(requiredSchemaTables))
	for _, table := range requiredSchemaTables {
		if !exists(table) {
			missing = append(missing, table)
		}
	}
	return missing
}
