package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/admin"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

type settingsTestCredentials struct {
	value admin.Credential
}

func (c *settingsTestCredentials) Get(context.Context) (admin.Credential, error) {
	return c.value, nil
}

func (c *settingsTestCredentials) GetForUpdate(context.Context) (admin.Credential, error) {
	return c.value, nil
}

func (c *settingsTestCredentials) Update(_ context.Context, value admin.Credential) error {
	c.value = value
	return nil
}

func (c *settingsTestCredentials) Save(_ context.Context, value admin.Credential) error {
	c.value = value
	return nil
}

type settingsTestPasswords struct{}

func (settingsTestPasswords) Hash(password string) (string, error) { return "hash:" + password, nil }

func (settingsTestPasswords) Verify(string, string) (bool, error) { return true, nil }

type settingsTestTunables struct {
	current config.Tunables
	reloads int
}

func (t *settingsTestTunables) Current() config.Tunables { return t.current }

func (t *settingsTestTunables) Reload(context.Context) error {
	t.reloads++
	return nil
}

func newSettingsServiceUnderTest(t *testing.T, tunableProvider *settingsTestTunables) (*SettingsService, *mapSettings, *settingsTestCredentials) {
	t.Helper()
	credentials := &settingsTestCredentials{value: admin.Credential{
		ID: admin.SingletonID, Username: "admin", PasswordHash: "hash", Enabled: true,
	}}
	settings := newMapSettings(map[string]string{})
	service, err := NewSettingsService(SettingsServiceDeps{
		Transactions: &passthroughTransactions{},
		Credentials:  credentials,
		Passwords:    settingsTestPasswords{},
		Settings:     settings,
		Clock:        fakeClock{now: time.Unix(1_700_000_000, 0)},
		Tunables:     tunableProvider,
		Reloader:     tunableProvider,
	})
	if err != nil {
		t.Fatalf("构造设置用例失败: %v", err)
	}
	return service, settings, credentials
}

// TestSettingsGetShowsEffectiveTunables 锁定后台读取口径：
// 数据库里没有运行参数行时，也要展示当前生效值（环境变量/默认值），而不是空白。
func TestSettingsGetShowsEffectiveTunables(t *testing.T) {
	provider := &settingsTestTunables{current: config.DefaultTunables()}
	service, _, _ := newSettingsServiceUnderTest(t, provider)

	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if view.Values[setting.RateLoginLimitKey] != "10" {
		t.Fatalf("默认限流值应可见，实际 %q", view.Values[setting.RateLoginLimitKey])
	}
	if view.Values[setting.NotifyPollIntervalKey] != "2s" {
		t.Fatalf("默认扫描周期应可见，实际 %q", view.Values[setting.NotifyPollIntervalKey])
	}
}

// TestSettingsUpdatePersistsTunablesAndReloads 锁定保存链路：
// 只提交本次修改的键时，其余键沿用当前生效值，并在事务提交后触发一次热加载。
func TestSettingsUpdatePersistsTunablesAndReloads(t *testing.T) {
	current := config.DefaultTunables()
	current.NotificationMaxAttempts = 99
	provider := &settingsTestTunables{current: current}
	service, settings, _ := newSettingsServiceUnderTest(t, provider)

	err := service.Update(context.Background(), UpdateSettingsInput{
		MerchantKey:  "comm-key",
		CloseMinutes: "5",
		Tunables: map[string]string{
			setting.RateLoginLimitKey:     "5",
			setting.NotifyPollIntervalKey: "3s",
		},
	})
	if err != nil {
		t.Fatalf("保存运行参数失败: %v", err)
	}
	if provider.reloads != 1 {
		t.Fatalf("保存成功后应触发一次热加载，实际 %d", provider.reloads)
	}
	if settings.values[setting.RateLoginLimitKey] != "5" {
		t.Fatalf("限流值未落库，实际 %q", settings.values[setting.RateLoginLimitKey])
	}
	if settings.values[setting.NotifyPollIntervalKey] != "3s" {
		t.Fatalf("扫描周期未落库，实际 %q", settings.values[setting.NotifyPollIntervalKey])
	}
	if settings.values[setting.NotifyMaxAttemptsKey] != "99" {
		t.Fatalf("未提交的键应沿用当前值 99，实际 %q", settings.values[setting.NotifyMaxAttemptsKey])
	}
	if settings.values[setting.MerchantKey] != "comm-key" {
		t.Fatalf("通讯密钥未落库")
	}
}

// TestSettingsUpdateRejectsInvalidTunables 锁定校验：非法运行参数必须整体拒绝，且不触发热加载。
func TestSettingsUpdateRejectsInvalidTunables(t *testing.T) {
	provider := &settingsTestTunables{current: config.DefaultTunables()}
	service, settings, _ := newSettingsServiceUnderTest(t, provider)

	err := service.Update(context.Background(), UpdateSettingsInput{
		MerchantKey:  "comm-key",
		CloseMinutes: "5",
		Tunables:     map[string]string{setting.NotifyBatchSizeKey: "0"},
	})
	if err == nil {
		t.Fatal("非法运行参数必须拒绝")
	}
	if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("应为 CodeInvalidArgument，实际 %v", code)
	}
	if provider.reloads != 0 {
		t.Fatalf("校验失败不应触发热加载，实际 %d", provider.reloads)
	}
	if len(settings.values) != 0 {
		t.Fatalf("校验失败不得写入任何设置，实际 %+v", settings.values)
	}
}

var _ port.SettingRepository = (*mapSettings)(nil)
var _ port.AdminCredentialRepository = (*settingsTestCredentials)(nil)
var _ port.PasswordHasher = settingsTestPasswords{}

// TestSettingsUpdateValidatesAlipayUserID 锁定支付宝 UID 校验：
// 手机号/邮箱不是 userId，必须在保存期拒绝；合法 UID 落新键并清空旧键。
func TestSettingsUpdateValidatesAlipayUserID(t *testing.T) {
	provider := &settingsTestTunables{current: config.DefaultTunables()}
	service, settings, _ := newSettingsServiceUnderTest(t, provider)

	err := service.Update(context.Background(), UpdateSettingsInput{
		MerchantKey:  "comm-key",
		CloseMinutes: "5",
		AlipayUserID: "pay@example.com",
	})
	if err == nil {
		t.Fatal("邮箱不是支付宝 UID，保存必须失败")
	}
	if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("应为 CodeInvalidArgument，实际 %v", code)
	}
	if _, exists := settings.values[setting.AlipayUserIDKey]; exists {
		t.Fatal("校验失败不得写入 UID")
	}

	err = service.Update(context.Background(), UpdateSettingsInput{
		MerchantKey:  "comm-key",
		CloseMinutes: "5",
		AlipayUserID: " 2088123456789012 ",
	})
	if err != nil {
		t.Fatalf("合法 UID 保存失败: %v", err)
	}
	if got := settings.values[setting.AlipayUserIDKey]; got != "2088123456789012" {
		t.Fatalf("UID 未去除空格落库，实际 %q", got)
	}
	if got := settings.values[setting.LegacyAlipayAccountKey]; got != "" {
		t.Fatalf("旧键应被清空，实际 %q", got)
	}
}

// TestSettingsGetMigratesLegacyUID 锁定旧库兼容：旧键里已经是 2088 UID 时，读取展示到新键。
func TestSettingsGetMigratesLegacyUID(t *testing.T) {
	provider := &settingsTestTunables{current: config.DefaultTunables()}
	service, settings, _ := newSettingsServiceUnderTest(t, provider)
	settings.values[setting.LegacyAlipayAccountKey] = "2088999999999999"

	view, err := service.Get(context.Background())
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if got := view.Values[setting.AlipayUserIDKey]; got != "2088999999999999" {
		t.Fatalf("旧键中的合法 UID 应回显到新键，实际 %q", got)
	}

	settings.values[setting.LegacyAlipayAccountKey] = "pay@example.com"
	view, err = service.Get(context.Background())
	if err != nil {
		t.Fatalf("读取设置失败: %v", err)
	}
	if got := view.Values[setting.AlipayUserIDKey]; got != "" {
		t.Fatalf("旧键中的邮箱不得迁移为 UID，实际 %q", got)
	}
}
