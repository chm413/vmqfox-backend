package mysql

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
)

// 启动期 schema 版本比对与自动迁移。
//
// 设计取舍：
//   - 版本号取 schema_migrations 已应用的最大版本，目标版本取编译进二进制的迁移序列最大值；
//   - 数据库版本落后 → 按序补齐；数据库版本高于程序 → 拒绝启动（旧程序写新库）；
//   - 迁移记录出现缺口（如 001、003 但缺 002）→ 拒绝启动，不替人猜顺序；
//   - shadow 只读实例不写库，迁移交由 writer 实例或 -migrate 完成；
//   - 多实例同时启动用 MySQL GET_LOCK 串行化，避免并发 DDL。
const schemaMigrationLockName = "vmqfox:schema_migrate"

// SchemaStatus 是一次版本比对的结果。
type SchemaStatus struct {
	// CurrentVersion 是已应用迁移中的最高版本（无版本表时为 0）。
	CurrentVersion int
	// TargetVersion 是当前二进制内嵌迁移序列的最高版本。
	TargetVersion int
	// Pending 是尚未应用的版本号（升序）。
	Pending []int
	// Unknown 是数据库里有、但当前二进制不认识的版本号（说明库比程序新）。
	Unknown []int
	// Inconsistent 表示已应用记录不是目标序列的前缀（存在缺口或乱序应用）。
	Inconsistent bool
	// HasVersionTable 表示 schema_migrations 是否存在。
	HasVersionTable bool
}

// UpToDate 判断数据库是否已处于目标版本且无异常。
func (s SchemaStatus) UpToDate() bool {
	return len(s.Pending) == 0 && len(s.Unknown) == 0 && !s.Inconsistent
}

// MigrationResult 描述一次启动迁移的结果。
type MigrationResult struct {
	From    int
	To      int
	Applied int
}

// PrepareOptions 控制启动迁移策略。
type PrepareOptions struct {
	// AutoMigrate=false 时只比对版本，落后即返回错误（运维显式迁移的部署）。
	AutoMigrate bool
	// AllowWrite=false（shadow 模式）时禁止启动期写库。
	AllowWrite bool
}

// InspectSchema 读取数据库版本并和当前二进制的迁移序列比对。
func InspectSchema(db *gorm.DB) (SchemaStatus, error) {
	if db == nil {
		return SchemaStatus{}, errors.New("数据库连接未初始化")
	}
	steps, err := migrationSteps()
	if err != nil {
		return SchemaStatus{}, fmt.Errorf("加载迁移失败: %w", err)
	}

	applied := make(map[int]struct{})
	hasVersionTable := db.Migrator().HasTable(schemaMigrationsTable)
	if hasVersionTable {
		applied, err = appliedMigrationVersions(db)
		if err != nil {
			return SchemaStatus{}, err
		}
	}
	return buildSchemaStatus(steps, applied, hasVersionTable), nil
}

// buildSchemaStatus 是纯函数，便于在没有 MySQL 的环境里覆盖版本比对规则。
func buildSchemaStatus(steps []migrationStep, applied map[int]struct{}, hasVersionTable bool) SchemaStatus {
	status := SchemaStatus{HasVersionTable: hasVersionTable}
	known := make(map[int]struct{}, len(steps))
	seenMissing := false
	for _, step := range steps {
		known[step.version] = struct{}{}
		if _, done := applied[step.version]; done {
			if seenMissing {
				// 例如已应用 001、003 但缺 002：顺序已破坏，不能自动补。
				status.Inconsistent = true
			}
			status.CurrentVersion = step.version
			continue
		}
		seenMissing = true
		status.Pending = append(status.Pending, step.version)
	}
	if len(steps) > 0 {
		status.TargetVersion = steps[len(steps)-1].version
	}
	for version := range applied {
		if _, ok := known[version]; !ok {
			status.Unknown = append(status.Unknown, version)
		}
	}
	sort.Ints(status.Unknown)
	return status
}

// PrepareSchema 在服务启动前比对版本并按需自动迁移。
//
// 返回的错误都带「怎么修」的指令：启动失败却看不出下一步，是比不迁移更糟的运维体验。
func PrepareSchema(db *gorm.DB, options PrepareOptions) (MigrationResult, error) {
	if db == nil {
		return MigrationResult{}, errors.New("数据库连接未初始化")
	}
	status, err := InspectSchema(db)
	if err != nil {
		return MigrationResult{}, err
	}
	result := MigrationResult{From: status.CurrentVersion, To: status.TargetVersion}

	if status.Inconsistent {
		return result, fmt.Errorf(
			"schema_migrations 记录不连续（已应用版本必须是迁移序列的前缀）：请人工核对版本表后再启动",
		)
	}
	if len(status.Unknown) > 0 {
		return result, fmt.Errorf(
			"数据库 schema 版本 %v 高于当前程序目标 %d：当前二进制过旧，请升级程序或回滚数据库",
			status.Unknown, status.TargetVersion,
		)
	}
	if status.UpToDate() {
		return result, nil
	}
	if isEmptyDatabase(db, status) {
		return result, fmt.Errorf("数据库尚未初始化（缺少 orders/settings/merchants），请先执行 `vmqfox-api -init-db`")
	}
	if !options.AutoMigrate {
		return result, fmt.Errorf(
			"数据库 schema 落后（已应用 %d，目标 %d，待执行 %v），且自动迁移已关闭（VMQ_AUTO_MIGRATE=false）：请执行 `vmqfox-api -migrate`",
			status.CurrentVersion, status.TargetVersion, status.Pending,
		)
	}
	if !options.AllowWrite {
		return result, fmt.Errorf(
			"数据库 schema 落后（已应用 %d，目标 %d，待执行 %v），但当前为 shadow 只读模式，不能自动迁移：请由 writer 实例或 `vmqfox-api -migrate` 完成",
			status.CurrentVersion, status.TargetVersion, status.Pending,
		)
	}

	// 多实例同时启动时串行化：GET_LOCK 只在同一连接内有效，用 Connection 固定连接。
	err = db.Connection(func(conn *gorm.DB) error {
		var acquired int
		if lockErr := conn.Raw("SELECT GET_LOCK(?, 30)", schemaMigrationLockName).Scan(&acquired).Error; lockErr != nil {
			return fmt.Errorf("获取迁移锁失败: %w", lockErr)
		}
		if acquired != 1 {
			return fmt.Errorf("等待迁移锁超时：另一个实例正在执行数据库迁移，请稍后重试")
		}
		defer func() {
			_ = conn.Exec("SELECT RELEASE_LOCK(?)", schemaMigrationLockName).Error
		}()

		// 拿到锁后必须重新比对：等待期间别的实例可能已经迁移完成。
		lockedStatus, inspectErr := InspectSchema(conn)
		if inspectErr != nil {
			return inspectErr
		}
		if lockedStatus.Inconsistent || len(lockedStatus.Unknown) > 0 {
			return fmt.Errorf("等待迁移锁后发现版本状态异常，请人工核对 schema_migrations")
		}
		if lockedStatus.UpToDate() {
			return nil
		}
		applied, migrateErr := Migrate(conn)
		if migrateErr != nil {
			return migrateErr
		}
		result.Applied = applied
		return nil
	})
	if err != nil {
		return result, err
	}

	finalStatus, err := InspectSchema(db)
	if err != nil {
		return result, err
	}
	if !finalStatus.UpToDate() {
		return result, fmt.Errorf("自动迁移后 schema 仍未达到目标版本：已应用 %d，目标 %d", finalStatus.CurrentVersion, finalStatus.TargetVersion)
	}
	return result, nil
}

// isEmptyDatabase 只把「连 orders/settings/merchants 都没有、也没有版本表」判为空库。
// 老版本库（有 orders 但还没有 schema_migrations）必须走迁移路径，不能被误判为空。
func isEmptyDatabase(db *gorm.DB, status SchemaStatus) bool {
	if status.HasVersionTable {
		return false
	}
	return !db.Migrator().HasTable("orders") &&
		!db.Migrator().HasTable("settings") &&
		!db.Migrator().HasTable("merchants")
}

// FormatPending 把版本列表格式化为便于日志阅读的字符串。
func FormatPending(values []int) string {
	if len(values) == 0 {
		return "无"
	}
	parts := make([]string, 0, len(values))
	for _, value := range values {
		parts = append(parts, fmt.Sprintf("%03d", value))
	}
	return strings.Join(parts, ",")
}
