package config

import (
	"strings"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
)

func TestParseTunablesFallsBackToDefaults(t *testing.T) {
	got, err := ParseTunables(map[string]string{}, DefaultTunables())
	if err != nil {
		t.Fatalf("空设置应回落到默认值: %v", err)
	}
	want := DefaultTunables()
	if got.NotificationPollInterval != want.NotificationPollInterval ||
		got.NotificationMaxAttempts != want.NotificationMaxAttempts ||
		got.MonitorSignTTL != want.MonitorSignTTL ||
		got.RateLimits.Login != want.RateLimits.Login {
		t.Fatalf("默认值不完整: %+v", got)
	}
}

func TestParseTunablesAppliesOverrides(t *testing.T) {
	values := map[string]string{
		setting.NotifyPollIntervalKey: "3s",
		setting.NotifyMaxAttemptsKey:  "50",
		setting.LifecycleBatchSizeKey: "200",
		setting.MonitorSignTTLKey:     "2m",
		setting.MonitorMatchSkewKey:   "30s",
		setting.HistoryRetentionKey:   "0",
		setting.RateLoginLimitKey:     "5",
		setting.RateLoginWindowKey:    "30s",
		setting.NotifyConcurrencyKey:  "8",
		setting.NotifyBatchSizeKey:    "10",
	}
	got, err := ParseTunables(values, DefaultTunables())
	if err != nil {
		t.Fatalf("合法设置不应报错: %v", err)
	}
	if got.NotificationPollInterval != 3*time.Second || got.NotificationMaxAttempts != 50 {
		t.Fatalf("通知参数未生效: %+v", got)
	}
	if got.LifecycleBatchSize != 200 {
		t.Fatalf("生命周期参数未生效: %+v", got)
	}
	if got.MonitorSignTTL != 2*time.Minute || got.MonitorMatchSkew != 30*time.Second {
		t.Fatalf("监控参数未生效: %+v", got)
	}
	if got.HistoryRetention != 0 {
		t.Fatalf("保留时长 0 应表示不清理，实际 %v", got.HistoryRetention)
	}
	if got.RateLimits.Login.Limit != 5 || got.RateLimits.Login.Window != 30*time.Second {
		t.Fatalf("限流参数未生效: %+v", got.RateLimits.Login)
	}
	// 并发大于批次时自动收敛，避免启动时出现「批次已空但协程仍在跑」的无效并发。
	if got.NotificationConcurrency != 8 {
		t.Fatalf("并发生效值应为 8，实际 %d", got.NotificationConcurrency)
	}
}

func TestParseTunablesRejectsInvalidValues(t *testing.T) {
	cases := []struct {
		name   string
		values map[string]string
		want   string
	}{
		{"负数限流", map[string]string{setting.RateLoginLimitKey: "-1"}, setting.RateLoginLimitKey},
		{"非法窗口", map[string]string{setting.RateLoginWindowKey: "abc"}, setting.RateLoginWindowKey},
		{"批次为 0", map[string]string{setting.NotifyBatchSizeKey: "0"}, setting.NotifyBatchSizeKey},
		{"租约不大于超时", map[string]string{
			setting.NotifyAttemptTimeoutKey: "20s",
			setting.NotifyLeaseDurationKey:  "20s",
		}, setting.NotifyLeaseDurationKey},
		{"匹配偏差大于签名窗口", map[string]string{
			setting.MonitorSignTTLKey:   "10s",
			setting.MonitorMatchSkewKey: "1m",
		}, setting.MonitorMatchSkewKey},
		{"遗留字段不是时长", map[string]string{setting.HistoryRetentionKey: "30d"}, setting.HistoryRetentionKey},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseTunables(tc.values, DefaultTunables())
			if err == nil {
				t.Fatal("非法值必须报错")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("错误信息应包含 %q，实际 %v", tc.want, err)
			}
		})
	}
}

func TestTunablesSettingsMapRoundTrip(t *testing.T) {
	custom := DefaultTunables()
	custom.NotificationPollInterval = 5 * time.Second
	custom.NotificationBatchSize = 42
	custom.NotificationConcurrency = 7
	custom.NotificationMaxAttempts = 33
	custom.LifecycleBatchSize = 150
	custom.MonitorSignTTL = 4 * time.Minute
	custom.MonitorMatchSkew = 45 * time.Second
	custom.HistoryRetention = 24 * time.Hour
	custom.RateLimits.PublicToken = RateLimitRule{Limit: 12, Window: 10 * time.Second}

	parsed, err := ParseTunables(custom.SettingsMap(), DefaultTunables())
	if err != nil {
		t.Fatalf("SettingsMap 结果必须可被自身解析: %v", err)
	}
	if parsed.NotificationPollInterval != custom.NotificationPollInterval ||
		parsed.NotificationBatchSize != custom.NotificationBatchSize ||
		parsed.NotificationConcurrency != custom.NotificationConcurrency ||
		parsed.NotificationMaxAttempts != custom.NotificationMaxAttempts ||
		parsed.LifecycleBatchSize != custom.LifecycleBatchSize ||
		parsed.MonitorSignTTL != custom.MonitorSignTTL ||
		parsed.MonitorMatchSkew != custom.MonitorMatchSkew ||
		parsed.HistoryRetention != custom.HistoryRetention ||
		parsed.RateLimits.PublicToken != custom.RateLimits.PublicToken {
		t.Fatalf("往返后参数不一致:\n got=%+v\nwant=%+v", parsed, custom)
	}
}
