package mysql

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"
)

// TestBuildSchemaStatus 锁定版本比对规则（纯函数，无需数据库）。
func TestBuildSchemaStatus(t *testing.T) {
	steps := []migrationStep{
		{version: 1, name: "a"},
		{version: 2, name: "b"},
		{version: 3, name: "c"},
		{version: 4, name: "d"},
	}
	cases := []struct {
		name       string
		applied    []int
		wantCur    int
		wantPend   []int
		wantUnk    []int
		wantIncons bool
	}{
		{"空库", nil, 0, []int{1, 2, 3, 4}, nil, false},
		{"落后一条", []int{1, 2, 3}, 3, []int{4}, nil, false},
		{"已最新", []int{1, 2, 3, 4}, 4, nil, nil, false},
		{"库比程序新", []int{1, 2, 3, 4, 5}, 4, nil, []int{5}, false},
		{"中间缺一条", []int{1, 3}, 3, []int{2, 4}, nil, true},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			applied := make(map[int]struct{}, len(testCase.applied))
			for _, version := range testCase.applied {
				applied[version] = struct{}{}
			}
			status := buildSchemaStatus(steps, applied, len(applied) > 0)
			if status.CurrentVersion != testCase.wantCur {
				t.Fatalf("当前版本期望 %d，实际 %d", testCase.wantCur, status.CurrentVersion)
			}
			if status.TargetVersion != 4 {
				t.Fatalf("目标版本期望 4，实际 %d", status.TargetVersion)
			}
			if fmt.Sprint(status.Pending) != fmt.Sprint(testCase.wantPend) {
				t.Fatalf("待应用版本期望 %v，实际 %v", testCase.wantPend, status.Pending)
			}
			if fmt.Sprint(status.Unknown) != fmt.Sprint(testCase.wantUnk) {
				t.Fatalf("未知版本期望 %v，实际 %v", testCase.wantUnk, status.Unknown)
			}
			if status.Inconsistent != testCase.wantIncons {
				t.Fatalf("Inconsistent 期望 %v，实际 %v", testCase.wantIncons, status.Inconsistent)
			}
			if status.UpToDate() != (len(testCase.wantPend) == 0 && len(testCase.wantUnk) == 0 && !testCase.wantIncons) {
				t.Fatalf("UpToDate 判定与期望不符: %+v", status)
			}
		})
	}
}

// prepareStartupTestDatabase 构造「老库待升级」场景：
// 全量基础表存在，但 orders 是改造前结构、merchants/版本表不存在、004 索引被移除。
func prepareStartupTestDatabase(t *testing.T, db *gorm.DB) {
	t.Helper()
	resetMigrationState(t, db)
	for _, item := range []struct {
		table string
		index string
	}{
		{"payment_events", paymentEventsCreatedIndex},
		{"notification_outbox", outboxDeliveredIndex},
	} {
		if db.Migrator().HasIndex(item.table, item.index) {
			if err := db.Exec("ALTER TABLE " + item.table + " DROP INDEX " + item.index).Error; err != nil {
				t.Fatalf("移除索引 %s 失败: %v", item.index, err)
			}
		}
	}
}

// TestPrepareSchemaAppliesPendingMigrations 覆盖启动自动迁移的主路径与幂等性。
func TestPrepareSchemaAppliesPendingMigrations(t *testing.T) {
	db := openTestDatabase(t)
	prepareStartupTestDatabase(t, db)

	status, err := InspectSchema(db)
	if err != nil {
		t.Fatalf("读取 schema 状态失败: %v", err)
	}
	if status.CurrentVersion != 0 || len(status.Pending) != 4 || status.TargetVersion != 4 {
		t.Fatalf("老库初始状态不正确: %+v", status)
	}

	result, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: true})
	if err != nil {
		t.Fatalf("启动自动迁移应成功: %v", err)
	}
	if result.Applied != 4 || result.From != 0 || result.To != 4 {
		t.Fatalf("迁移结果不正确: %+v", result)
	}
	for _, table := range []string{"merchants", "merchant_keys", schemaMigrationsTable} {
		if !migrationTableExists(t, db, table) {
			t.Fatalf("迁移后应存在表 %s", table)
		}
	}
	for _, index := range []string{paymentEventsCreatedIndex, outboxDeliveredIndex} {
		if index == paymentEventsCreatedIndex && !db.Migrator().HasIndex("payment_events", index) {
			t.Fatalf("payment_events 应存在索引 %s", index)
		}
		if index == outboxDeliveredIndex && !db.Migrator().HasIndex("notification_outbox", index) {
			t.Fatalf("notification_outbox 应存在索引 %s", index)
		}
	}

	// 再启动一次：不应重复执行任何迁移。
	second, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: true})
	if err != nil {
		t.Fatalf("重复启动迁移应成功: %v", err)
	}
	if second.Applied != 0 || second.From != 4 || second.To != 4 {
		t.Fatalf("重复启动不应再应用迁移，实际 %+v", second)
	}
}

// TestPrepareSchemaRejectsWhenAutoMigrateDisabled 覆盖 VMQ_AUTO_MIGRATE=false 的显式运维模式。
func TestPrepareSchemaRejectsWhenAutoMigrateDisabled(t *testing.T) {
	db := openTestDatabase(t)
	prepareStartupTestDatabase(t, db)

	_, err := PrepareSchema(db, PrepareOptions{AutoMigrate: false, AllowWrite: true})
	if err == nil {
		t.Fatal("自动迁移关闭且版本落后时必须拒绝启动")
	}
	if !strings.Contains(err.Error(), "VMQ_AUTO_MIGRATE") || !strings.Contains(err.Error(), "-migrate") {
		t.Fatalf("错误信息必须给出关闭项与修复命令，实际 %v", err)
	}
	if migrationTableExists(t, db, "merchants") {
		t.Fatal("自动迁移关闭时不应写入任何表")
	}
}

// TestPrepareSchemaRejectsShadowWrites 覆盖 shadow 只读实例不能自动迁移。
func TestPrepareSchemaRejectsShadowWrites(t *testing.T) {
	db := openTestDatabase(t)
	prepareStartupTestDatabase(t, db)

	_, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: false})
	if err == nil {
		t.Fatal("shadow 模式落后时必须拒绝启动")
	}
	if !strings.Contains(err.Error(), "shadow") {
		t.Fatalf("错误信息应说明 shadow 只读限制，实际 %v", err)
	}
}

// TestPrepareSchemaRejectsNewerDatabase 覆盖「旧程序连接新库」：
// 数据库存在程序不认识的版本时必须拒绝启动，不能降级写入。
func TestPrepareSchemaRejectsNewerDatabase(t *testing.T) {
	db := openTestDatabase(t)
	prepareStartupTestDatabase(t, db)
	if _, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: true}); err != nil {
		t.Fatalf("先完成全量迁移失败: %v", err)
	}
	record := SchemaMigrationRow{Version: 999, Name: "from_the_future", AppliedAt: time.Now().UTC()}
	if err := db.Create(&record).Error; err != nil {
		t.Fatalf("写入未来版本失败: %v", err)
	}
	t.Cleanup(func() {
		_ = db.Where("version = ?", 999).Delete(&SchemaMigrationRow{}).Error
	})

	_, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: true})
	if err == nil {
		t.Fatal("数据库版本高于程序时必须拒绝启动")
	}
	if !strings.Contains(err.Error(), "999") || !strings.Contains(err.Error(), "高于") {
		t.Fatalf("错误信息应包含未知版本与原因，实际 %v", err)
	}
}

// TestPrepareSchemaRejectsInconsistentHistory 覆盖版本记录缺口：
// 001、003 已应用但缺 002 时不能替人猜顺序。
func TestPrepareSchemaRejectsInconsistentHistory(t *testing.T) {
	db := openTestDatabase(t)
	prepareStartupTestDatabase(t, db)
	if err := db.Exec(schemaMigrationsDDL).Error; err != nil {
		t.Fatalf("创建版本表失败: %v", err)
	}
	for _, version := range []int{1, 3} {
		if err := db.Create(&SchemaMigrationRow{Version: version, Name: "x", AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatalf("写入版本 %d 失败: %v", version, err)
		}
	}
	_, err := PrepareSchema(db, PrepareOptions{AutoMigrate: true, AllowWrite: true})
	if err == nil || !strings.Contains(err.Error(), "不连续") {
		t.Fatalf("版本缺口必须拒绝启动，实际 %v", err)
	}
}

// TestPrepareSchemaRejectsNilDB 锁定空连接不允许被当成「已就绪」。
func TestPrepareSchemaRejectsNilDB(t *testing.T) {
	if _, err := PrepareSchema(nil, PrepareOptions{AutoMigrate: true, AllowWrite: true}); err == nil {
		t.Fatal("nil 数据库必须报错")
	}
}
