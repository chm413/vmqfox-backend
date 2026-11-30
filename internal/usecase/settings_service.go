package usecase

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/admin"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

type SettingsView struct {
	Username string
	Values   map[string]string
}

// TunableProvider 提供当前生效的运行参数快照（由 tunables.Store 实现）。
// 为 nil 时后台读取/保存仍可用，但只能看到数据库里的原始值。
type TunableProvider interface {
	Current() config.Tunables
}

// TunableReloader 在保存成功后立即刷新快照；失败由后台周期刷新兜底。
type TunableReloader interface {
	Reload(context.Context) error
}

type UpdateSettingsInput struct {
	Username     string
	Password     string
	MerchantKey  string
	CloseMinutes string
	WechatPayURL string
	AlipayPayURL string
	// AlipayAccount 是收款方支付宝账号，用于生成转账确认单深度链接。
	// 允许为空：为空时收银台退回二维码扫码，不影响既有下单与到账匹配。
	AlipayAccount string
	// Tunables 是本次提交的运行参数原始文本（key 必须是 setting.IsTunableKey）。
	// 未提交的键沿用当前生效值，因此后台可以分段保存。
	Tunables map[string]string
}

type SettingsServiceDeps struct {
	Transactions port.TransactionManager
	Credentials  port.AdminCredentialRepository
	Passwords    port.PasswordHasher
	Settings     port.SettingRepository
	Clock        port.Clock
	Tunables     TunableProvider
	Reloader     TunableReloader
}

type SettingsService struct {
	transactions port.TransactionManager
	credentials  port.AdminCredentialRepository
	passwords    port.PasswordHasher
	settings     port.SettingRepository
	clock        port.Clock
	tunables     TunableProvider
	reloader     TunableReloader
}

func NewSettingsService(deps SettingsServiceDeps) (*SettingsService, error) {
	if deps.Transactions == nil || deps.Credentials == nil || deps.Passwords == nil || deps.Settings == nil || deps.Clock == nil {
		return nil, errors.New("设置用例依赖不完整")
	}
	return &SettingsService{
		transactions: deps.Transactions,
		credentials:  deps.Credentials,
		passwords:    deps.Passwords,
		settings:     deps.Settings,
		clock:        deps.Clock,
		tunables:     deps.Tunables,
		reloader:     deps.Reloader,
	}, nil
}

// currentTunables 返回当前生效值；未装配快照时回落到编译期默认值。
func (s *SettingsService) currentTunables() config.Tunables {
	if s.tunables != nil {
		return s.tunables.Current()
	}
	return config.DefaultTunables()
}

func (s *SettingsService) Get(ctx context.Context) (SettingsView, error) {
	credential, err := s.credentials.Get(ctx)
	if errors.Is(err, port.ErrNotFound) {
		return SettingsView{}, fail(CodeConfiguration, "管理员凭据未初始化")
	}
	if err != nil {
		return SettingsView{}, wrap(CodeDependency, "读取管理员凭据失败", err)
	}
	values, err := s.settings.GetMany(ctx, setting.AllKeys())
	if err != nil {
		return SettingsView{}, wrap(CodeDependency, "读取系统设置失败", err)
	}
	// 运行参数以「当前生效快照」为准：数据库里缺失的键会回落到环境变量/默认值，
	// 后台打开设置页时看到的必须是实际生效值，而不是空白。
	for key, value := range s.currentTunables().SettingsMap() {
		values[key] = value
	}
	return SettingsView{Username: credential.Username, Values: values}, nil
}

func (s *SettingsService) Update(ctx context.Context, input UpdateSettingsInput) error {
	username := admin.NormalizeUsername(input.Username)
	if username != "" && len([]byte(username)) > 128 {
		return fail(CodeInvalidArgument, "管理员账号长度不能超过 128 个字节")
	}
	if input.MerchantKey == "" {
		return fail(CodeInvalidArgument, "通讯密钥不能为空")
	}
	closeMinutes, err := strconv.Atoi(input.CloseMinutes)
	if err != nil || closeMinutes <= 0 {
		return fail(CodeInvalidArgument, "订单有效期无效")
	}
	alipayAccount := strings.TrimSpace(input.AlipayAccount)
	if len([]byte(alipayAccount)) > 128 {
		return fail(CodeInvalidArgument, "支付宝收款账号长度不能超过 128 个字节")
	}
	if strings.ContainsAny(alipayAccount, " \t\r\n") {
		return fail(CodeInvalidArgument, "支付宝收款账号不能包含空白字符")
	}

	// 运行参数：在「当前生效值」之上覆盖本次提交的键，再整体校验。
	// 这样后台可以只保存一张卡片，而不必把 27 个字段全部回传。
	tunableValues := s.currentTunables().SettingsMap()
	for key, value := range input.Tunables {
		if setting.IsTunableKey(key) {
			tunableValues[key] = value
		}
	}
	tunables, err := config.ParseTunables(tunableValues, s.currentTunables())
	if err != nil {
		return fail(CodeInvalidArgument, "运行参数无效："+err.Error())
	}

	passwordHash := ""
	if input.Password != "" {
		passwordHash, err = s.passwords.Hash(input.Password)
		if err != nil {
			return wrap(CodeInvalidArgument, "管理员密码不符合要求", err)
		}
	}

	now := s.clock.Now()
	settingsToWrite := tunables.SettingsMap()
	settingsToWrite[setting.MerchantKey] = input.MerchantKey
	settingsToWrite[setting.CloseMinutesKey] = strconv.Itoa(closeMinutes)
	settingsToWrite[setting.WechatPayURLKey] = input.WechatPayURL
	settingsToWrite[setting.AlipayPayURLKey] = input.AlipayPayURL
	settingsToWrite[setting.AlipayAccountKey] = alipayAccount

	if err := s.transactions.WithinTransaction(ctx, func(txCtx context.Context) error {
		credential, err := s.credentials.GetForUpdate(txCtx)
		if errors.Is(err, port.ErrNotFound) {
			return fail(CodeConfiguration, "管理员凭据未初始化")
		}
		if err != nil {
			return wrap(CodeDependency, "读取管理员凭据失败", err)
		}
		if username != "" {
			credential.Username = username
		}
		credential.UpdatedAt = now
		if passwordHash != "" {
			credential.PasswordHash = passwordHash
		}
		if err := s.credentials.Update(txCtx, credential); err != nil {
			return wrap(CodeDependency, "更新管理员凭据失败", err)
		}

		if err := s.settings.SetMany(txCtx, settingsToWrite); err != nil {
			return wrap(CodeDependency, "更新系统设置失败", err)
		}
		return nil
	}); err != nil {
		return err
	}

	// 保存成功后立即刷新快照；即便这里失败，后台 10 秒轮询也会把它纠正。
	// 这里刻意不把刷新错误返回给管理端：数据已提交，回滚不了，报错只会让管理员误以为没保存。
	if s.reloader != nil {
		_ = s.reloader.Reload(ctx)
	}
	return nil
}

func (s *SettingsService) UpdateMonitorState(ctx context.Context, state string) error {
	if state != "1" && state != "0" && state != "-1" {
		return fail(CodeInvalidArgument, "监控状态无效")
	}
	return s.transactions.WithinTransaction(ctx, func(txCtx context.Context) error {
		if err := s.settings.Set(txCtx, setting.MonitorStateKey, state); err != nil {
			return wrap(CodeDependency, "更新系统设置失败", err)
		}
		return nil
	})
}
