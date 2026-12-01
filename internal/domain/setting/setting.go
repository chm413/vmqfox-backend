package setting

const (
	MerchantKey     = "key"
	LastHeartKey    = "lastheart"
	LastPayKey      = "lastpay"
	MonitorStateKey = "jkstate"
	CloseMinutesKey = "close"
	WechatPayURLKey = "wxpay"
	AlipayPayURLKey = "zfbpay"
	// AlipayUserIDKey 是收款人支付宝 UID（2088 开头），仅用于生成「转账到账户」
	// 深度链接；留空时收银台退回二维码扫码，行为与未配置前完全一致。
	// 手机号/邮箱不是 userId，不能用于该 scheme。
	AlipayUserIDKey = "alipayUserId"
	// LegacyAlipayAccountKey 是旧版「收款账号」键（手机号/邮箱 + account 参数），
	// V3.11 起不再参与 scheme 生成；保留仅用于读取旧库中已是 2088 UID 的值并迁移。
	LegacyAlipayAccountKey = "alipayAccount"

	// 以下为「运行参数」：V3.9 起可在后台修改，环境变量只作为首次启动的默认值。
	// 密钥、数据库、监听地址、可信网段/出站白名单仍留在环境变量，避免把安全边界搬进数据库。
	RateLoginLimitKey         = "rateLoginLimit"
	RateLoginWindowKey        = "rateLoginWindow"
	RateCreateLimitKey        = "rateCreateLimit"
	RateCreateWindowKey       = "rateCreateWindow"
	RatePublicReadLimitKey    = "ratePublicReadLimit"
	RatePublicReadWindowKey   = "ratePublicReadWindow"
	RatePublicTokenLimitKey   = "ratePublicTokenLimit"
	RatePublicTokenWindowKey  = "ratePublicTokenWindow"
	RateQRCodeLimitKey        = "rateQrcodeLimit"
	RateQRCodeWindowKey       = "rateQrcodeWindow"
	RateMonitorHeartLimitKey  = "rateMonitorHeartLimit"
	RateMonitorHeartWindowKey = "rateMonitorHeartWindow"
	RateMonitorPushLimitKey   = "rateMonitorPushLimit"
	RateMonitorPushWindowKey  = "rateMonitorPushWindow"

	NotifyPollIntervalKey      = "notifyPollInterval"
	NotifyAttemptTimeoutKey    = "notifyAttemptTimeout"
	NotifyLeaseDurationKey     = "notifyLeaseDuration"
	NotifyBatchSizeKey         = "notifyBatchSize"
	NotifyConcurrencyKey       = "notifyConcurrency"
	NotifyMaxAttemptsKey       = "notifyMaxAttempts"
	LifecyclePollIntervalKey   = "lifecyclePollInterval"
	LifecycleAttemptTimeoutKey = "lifecycleAttemptTimeout"
	LifecycleBatchSizeKey      = "lifecycleBatchSize"
	MonitorHeartbeatTimeoutKey = "monitorHeartbeatTimeout"
	MonitorSignTTLKey          = "monitorSignTtl"
	MonitorMatchSkewKey        = "monitorMatchSkew"
	HistoryRetentionKey        = "historyRetention"

	// MasterKeyFingerprintKey 是主密钥自检指纹（HMAC 前 8 字节的十六进制）。
	// 它由系统在首次启用主密钥时写入，仅用于启动期比对「环境里的主密钥是否还是
	// 当初那一把」；本身不含密钥材料，也不参与任何加解密，因此归为非敏感项。
	// 管理端 Update 的白名单不含它，普通保存设置不会覆盖；若有人直接用 SQL 改错，
	// 服务会在下次启动时拒绝启动——这是刻意的：主密钥配错的后果是所有商户密钥
	// 静默解不开，比启动失败难排查得多。
	MasterKeyFingerprintKey = "masterKeyFingerprint"
)

// tunableKeys 是「运行参数」的完整 key 列表。
// 顺序与后台表单一致：限流 → 通知投递 → 生命周期 → 监控匹配 → 历史保留。
func tunableKeys() []string {
	return []string{
		RateLoginLimitKey, RateLoginWindowKey,
		RateCreateLimitKey, RateCreateWindowKey,
		RatePublicReadLimitKey, RatePublicReadWindowKey,
		RatePublicTokenLimitKey, RatePublicTokenWindowKey,
		RateQRCodeLimitKey, RateQRCodeWindowKey,
		RateMonitorHeartLimitKey, RateMonitorHeartWindowKey,
		RateMonitorPushLimitKey, RateMonitorPushWindowKey,
		NotifyPollIntervalKey, NotifyAttemptTimeoutKey, NotifyLeaseDurationKey,
		NotifyBatchSizeKey, NotifyConcurrencyKey, NotifyMaxAttemptsKey,
		LifecyclePollIntervalKey, LifecycleAttemptTimeoutKey, LifecycleBatchSizeKey,
		MonitorHeartbeatTimeoutKey, MonitorSignTTLKey, MonitorMatchSkewKey,
		HistoryRetentionKey,
	}
}

// TunableKeys 返回运行参数 key 的副本，供配置加载/后台表单使用。
func TunableKeys() []string {
	return append([]string(nil), tunableKeys()...)
}

// IsTunableKey 判断某个设置键是否属于运行参数。
func IsTunableKey(key string) bool {
	for _, item := range tunableKeys() {
		if item == key {
			return true
		}
	}
	return false
}

var allKeys = append([]string{
	MerchantKey,
	LastHeartKey,
	LastPayKey,
	MonitorStateKey,
	CloseMinutesKey,
	WechatPayURLKey,
	AlipayPayURLKey,
	AlipayUserIDKey,
	LegacyAlipayAccountKey,
	MasterKeyFingerprintKey,
}, tunableKeys()...)

func AllKeys() []string {
	return append([]string(nil), allKeys...)
}

func IsSensitiveKey(key string) bool {
	switch key {
	case MerchantKey, WechatPayURLKey, AlipayPayURLKey:
		return true
	default:
		return false
	}
}
