package mysql

import (
	"fmt"

	"gorm.io/gorm"
)

// 迁移 004：为历史清理补索引。
//
// 生命周期任务按 created_at / delivered_at 批量删除：
// payment_events 只有主键 event_key，notification_outbox 的扫描索引不含 delivered_at，
// 数据量上去后会退化成全表扫描。这里的索引不影响业务语义，可安全在线添加。
const (
	paymentEventsCreatedIndex = "idx_payment_events_created_at"
	outboxDeliveredIndex      = "idx_outbox_delivered_at"
)

// retentionMigrations 注册历史清理相关的 Go 迁移。
func retentionMigrations() []GoMigration {
	return []GoMigration{
		{Version: 4, Name: "retention_indexes", Up: upRetentionIndexes},
	}
}

// upRetentionIndexes 用 information_schema 探测已有索引，保证迁移可重复执行。
func upRetentionIndexes(db *gorm.DB) error {
	indexes := []struct {
		table      string
		index      string
		definition string
	}{
		{"payment_events", paymentEventsCreatedIndex, "ALTER TABLE payment_events ADD KEY " + paymentEventsCreatedIndex + " (created_at)"},
		{"notification_outbox", outboxDeliveredIndex, "ALTER TABLE notification_outbox ADD KEY " + outboxDeliveredIndex + " (delivered_at)"},
	}
	for _, item := range indexes {
		if !db.Migrator().HasTable(item.table) {
			return fmt.Errorf("迁移 004 需要表 %s，但当前库不存在：请先完成基础 schema 初始化", item.table)
		}
		if db.Migrator().HasIndex(item.table, item.index) {
			continue
		}
		if err := db.Exec(item.definition).Error; err != nil {
			return fmt.Errorf("创建索引 %s 失败: %w", item.index, err)
		}
	}
	return nil
}
