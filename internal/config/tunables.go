package config

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
)

// RateLimitRules 是可在后台调整的 7 组固定窗口额度（不含可信代理网段）。
type RateLimitRules struct {
	Login        RateLimitRule
	Create       RateLimitRule
	PublicRead   RateLimitRule
	PublicToken  RateLimitRule
	QRCode       RateLimitRule
	MonitorHeart RateLimitRule
	MonitorPush  RateLimitRule
}

// Tunables 是「运行参数」：V3.9 起从环境变量迁移到后台管理。
//
// 保留在环境变量的只有引导/安全边界：监听地址、数据库、Token 密钥、
// 主密钥、可信代理网段、出站 SSRF 白名单、CORS Origin、运行模式与超时。
// 这些值要么在数据库可用前就必须存在，要么属于不允许通过后台改写的安全边界。
type Tunables struct {
	NotificationPollInterval   time.Duration
	NotificationAttemptTimeout time.Duration
	NotificationLeaseDuration  time.Duration
	NotificationBatchSize      int
	NotificationConcurrency    int
	NotificationMaxAttempts    int

	LifecyclePollInterval   time.Duration
	LifecycleAttemptTimeout time.Duration
	LifecycleBatchSize      int

	MonitorHeartbeatTimeout time.Duration
	MonitorSignTTL          time.Duration
	MonitorMatchSkew        time.Duration

	HistoryRetention time.Duration

	RateLimits RateLimitRules
}

// DefaultTunables 返回与历史环境变量默认值一致的运行参数。
func DefaultTunables() Tunables {
	return Tunables{
		NotificationPollInterval:   2 * time.Second,
		NotificationAttemptTimeout: 10 * time.Second,
		NotificationLeaseDuration:  45 * time.Second,
		NotificationBatchSize:      20,
		NotificationConcurrency:    4,
		NotificationMaxAttempts:    20,
		LifecyclePollInterval:      10 * time.Second,
		LifecycleAttemptTimeout:    10 * time.Second,
		LifecycleBatchSize:         100,
		MonitorHeartbeatTimeout:    3 * time.Minute,
		MonitorSignTTL:             5 * time.Minute,
		MonitorMatchSkew:           time.Minute,
		HistoryRetention:           30 * 24 * time.Hour,
		RateLimits: RateLimitRules{
			Login:        RateLimitRule{Limit: 10, Window: time.Minute},
			Create:       RateLimitRule{Limit: 30, Window: time.Minute},
			PublicRead:   RateLimitRule{Limit: 60, Window: time.Minute},
			PublicToken:  RateLimitRule{Limit: 60, Window: time.Minute},
			QRCode:       RateLimitRule{Limit: 30, Window: time.Minute},
			MonitorHeart: RateLimitRule{Limit: 120, Window: time.Minute},
			MonitorPush:  RateLimitRule{Limit: 60, Window: time.Minute},
		},
	}
}

// ParseTunables 用「默认值 + 已存的设置值」解析出运行参数。
// 缺失或空串的键沿用 defaults（首次部署时即环境变量里的值），
// 非法值不会静默回退：返回聚合错误，由调用方决定拒绝保存或保留旧快照。
func ParseTunables(values map[string]string, defaults Tunables) (Tunables, error) {
	result := defaults
	var errs []error

	pick := func(key string) (string, bool) {
		raw, ok := values[key]
		return strings.TrimSpace(raw), ok && strings.TrimSpace(raw) != ""
	}
	durationValue := func(key string, target *time.Duration, min, max time.Duration, allowZero bool) {
		raw, ok := pick(key)
		if !ok {
			return
		}
		parsed, err := time.ParseDuration(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s 不是合法时长（示例：30s、5m、720h）", key))
			return
		}
		if allowZero && parsed == 0 {
			*target = 0
			return
		}
		if parsed < min || parsed > max {
			errs = append(errs, fmt.Errorf("%s 必须在 %s 到 %s 之间", key, min, max))
			return
		}
		*target = parsed
	}
	intValue := func(key string, target *int, min, max int) {
		raw, ok := pick(key)
		if !ok {
			return
		}
		parsed, err := strconv.Atoi(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s 必须是整数", key))
			return
		}
		if parsed < min || parsed > max {
			errs = append(errs, fmt.Errorf("%s 必须在 %d 到 %d 之间", key, min, max))
			return
		}
		*target = parsed
	}
	rateValue := func(limitKey, windowKey string, rule *RateLimitRule) {
		intValue(limitKey, &rule.Limit, 0, 1000000)
		durationValue(windowKey, &rule.Window, time.Second, 24*time.Hour, false)
	}

	rateValue(setting.RateLoginLimitKey, setting.RateLoginWindowKey, &result.RateLimits.Login)
	rateValue(setting.RateCreateLimitKey, setting.RateCreateWindowKey, &result.RateLimits.Create)
	rateValue(setting.RatePublicReadLimitKey, setting.RatePublicReadWindowKey, &result.RateLimits.PublicRead)
	rateValue(setting.RatePublicTokenLimitKey, setting.RatePublicTokenWindowKey, &result.RateLimits.PublicToken)
	rateValue(setting.RateQRCodeLimitKey, setting.RateQRCodeWindowKey, &result.RateLimits.QRCode)
	rateValue(setting.RateMonitorHeartLimitKey, setting.RateMonitorHeartWindowKey, &result.RateLimits.MonitorHeart)
	rateValue(setting.RateMonitorPushLimitKey, setting.RateMonitorPushWindowKey, &result.RateLimits.MonitorPush)

	durationValue(setting.NotifyPollIntervalKey, &result.NotificationPollInterval, time.Second, time.Hour, false)
	durationValue(setting.NotifyAttemptTimeoutKey, &result.NotificationAttemptTimeout, time.Second, 5*time.Minute, false)
	durationValue(setting.NotifyLeaseDurationKey, &result.NotificationLeaseDuration, time.Second, time.Hour, false)
	intValue(setting.NotifyBatchSizeKey, &result.NotificationBatchSize, 1, 100)
	intValue(setting.NotifyConcurrencyKey, &result.NotificationConcurrency, 1, 100)
	intValue(setting.NotifyMaxAttemptsKey, &result.NotificationMaxAttempts, 1, 1000)

	durationValue(setting.LifecyclePollIntervalKey, &result.LifecyclePollInterval, time.Second, time.Hour, false)
	durationValue(setting.LifecycleAttemptTimeoutKey, &result.LifecycleAttemptTimeout, time.Second, 5*time.Minute, false)
	intValue(setting.LifecycleBatchSizeKey, &result.LifecycleBatchSize, 1, 500)

	durationValue(setting.MonitorHeartbeatTimeoutKey, &result.MonitorHeartbeatTimeout, 30*time.Second, time.Hour, false)
	durationValue(setting.MonitorSignTTLKey, &result.MonitorSignTTL, 10*time.Second, time.Hour, false)
	durationValue(setting.MonitorMatchSkewKey, &result.MonitorMatchSkew, 0, time.Hour, true)
	durationValue(setting.HistoryRetentionKey, &result.HistoryRetention, time.Hour, 8760*time.Hour, true)

	if result.NotificationLeaseDuration <= result.NotificationAttemptTimeout {
		errs = append(errs, fmt.Errorf("%s 必须大于 %s", setting.NotifyLeaseDurationKey, setting.NotifyAttemptTimeoutKey))
	}
	if result.MonitorMatchSkew > result.MonitorSignTTL {
		errs = append(errs, fmt.Errorf("%s 不能大于 %s", setting.MonitorMatchSkewKey, setting.MonitorSignTTLKey))
	}
	if result.NotificationConcurrency > result.NotificationBatchSize {
		result.NotificationConcurrency = result.NotificationBatchSize
	}

	if len(errs) > 0 {
		return Tunables{}, errors.Join(errs...)
	}
	return result, nil
}

// SettingsMap 把运行参数格式化为设置表可直接落库的字符串。
func (t Tunables) SettingsMap() map[string]string {
	return map[string]string{
		setting.RateLoginLimitKey:         strconv.Itoa(t.RateLimits.Login.Limit),
		setting.RateLoginWindowKey:        t.RateLimits.Login.Window.String(),
		setting.RateCreateLimitKey:        strconv.Itoa(t.RateLimits.Create.Limit),
		setting.RateCreateWindowKey:       t.RateLimits.Create.Window.String(),
		setting.RatePublicReadLimitKey:    strconv.Itoa(t.RateLimits.PublicRead.Limit),
		setting.RatePublicReadWindowKey:   t.RateLimits.PublicRead.Window.String(),
		setting.RatePublicTokenLimitKey:   strconv.Itoa(t.RateLimits.PublicToken.Limit),
		setting.RatePublicTokenWindowKey:  t.RateLimits.PublicToken.Window.String(),
		setting.RateQRCodeLimitKey:        strconv.Itoa(t.RateLimits.QRCode.Limit),
		setting.RateQRCodeWindowKey:       t.RateLimits.QRCode.Window.String(),
		setting.RateMonitorHeartLimitKey:  strconv.Itoa(t.RateLimits.MonitorHeart.Limit),
		setting.RateMonitorHeartWindowKey: t.RateLimits.MonitorHeart.Window.String(),
		setting.RateMonitorPushLimitKey:   strconv.Itoa(t.RateLimits.MonitorPush.Limit),
		setting.RateMonitorPushWindowKey:  t.RateLimits.MonitorPush.Window.String(),

		setting.NotifyPollIntervalKey:      t.NotificationPollInterval.String(),
		setting.NotifyAttemptTimeoutKey:    t.NotificationAttemptTimeout.String(),
		setting.NotifyLeaseDurationKey:     t.NotificationLeaseDuration.String(),
		setting.NotifyBatchSizeKey:         strconv.Itoa(t.NotificationBatchSize),
		setting.NotifyConcurrencyKey:       strconv.Itoa(t.NotificationConcurrency),
		setting.NotifyMaxAttemptsKey:       strconv.Itoa(t.NotificationMaxAttempts),
		setting.LifecyclePollIntervalKey:   t.LifecyclePollInterval.String(),
		setting.LifecycleAttemptTimeoutKey: t.LifecycleAttemptTimeout.String(),
		setting.LifecycleBatchSizeKey:      strconv.Itoa(t.LifecycleBatchSize),
		setting.MonitorHeartbeatTimeoutKey: t.MonitorHeartbeatTimeout.String(),
		setting.MonitorSignTTLKey:          t.MonitorSignTTL.String(),
		setting.MonitorMatchSkewKey:        t.MonitorMatchSkew.String(),
		setting.HistoryRetentionKey:        t.HistoryRetention.String(),
	}
}

// RateLimitRules 返回当前限流额度。
func (t Tunables) RateLimitRules() RateLimitRules {
	return t.RateLimits
}

// Rules 返回静态配置里的限流额度（环境变量/测试构造时使用）。
func (c RateLimitConfig) Rules() RateLimitRules {
	return RateLimitRules{
		Login:        c.Login,
		Create:       c.Create,
		PublicRead:   c.PublicRead,
		PublicToken:  c.PublicToken,
		QRCode:       c.QRCode,
		MonitorHeart: c.MonitorHeart,
		MonitorPush:  c.MonitorPush,
	}
}

// TunablesFromConfig 把环境变量解析出的配置转成运行参数快照（作为后台值的默认层）。
func (c Config) TunablesFromConfig() Tunables {
	t := DefaultTunables()
	t.NotificationPollInterval = c.Jobs.NotificationPollInterval
	t.NotificationAttemptTimeout = c.Jobs.NotificationAttemptTimeout
	t.NotificationLeaseDuration = c.Jobs.NotificationLeaseDuration
	t.NotificationBatchSize = c.Jobs.NotificationBatchSize
	t.NotificationConcurrency = c.Jobs.NotificationConcurrency
	t.NotificationMaxAttempts = c.Jobs.NotificationMaxAttempts
	t.LifecyclePollInterval = c.Jobs.LifecyclePollInterval
	t.LifecycleAttemptTimeout = c.Jobs.LifecycleAttemptTimeout
	t.LifecycleBatchSize = c.Jobs.LifecycleBatchSize
	t.MonitorHeartbeatTimeout = c.Jobs.MonitorHeartbeatTimeout
	t.MonitorSignTTL = c.Jobs.MonitorSignTTL
	t.MonitorMatchSkew = c.Jobs.MonitorMatchSkew
	t.HistoryRetention = c.Jobs.HistoryRetention
	t.RateLimits = c.RateLimit.Rules()
	return t
}
