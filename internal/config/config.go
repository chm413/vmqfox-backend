package config

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type RuntimeMode string

const (
	RuntimeShadow RuntimeMode = "shadow"
	RuntimeWriter RuntimeMode = "writer"
)

type Config struct {
	Server    ServerConfig
	Database  DatabaseConfig
	Token     TokenConfig
	Runtime   RuntimeConfig
	Jobs      JobConfig
	Outbound  OutboundConfig
	RateLimit RateLimitConfig
	MasterKey MasterKeyConfig
}

// MasterKeyConfig 是 AES-256-GCM 主密钥集合。
//
// Keys 以主密钥版本号为键：写入密文时用 WriteVersion，读取时按密文行内的 key_version 选键，
// 而不是「试哪把能解开」——后者在配错主密钥时会静默掩盖问题。
// 未配置时 Keys 为 nil 且 WriteVersion 为 0，服务正常启动（存量部署零感知）；
// 真正的硬失败点在「第一次创建商户 / 轮换 / EPay 下单」时由用例层拒绝。
type MasterKeyConfig struct {
	Keys         map[int][]byte
	WriteVersion int
}

// Enabled 表示主密钥是否已配置；未配置时所有加解密调用都必须拒绝，不许退化为明文。
func (c MasterKeyConfig) Enabled() bool {
	return len(c.Keys) > 0
}

type OutboundConfig struct {
	AllowedCIDRs []*net.IPNet
	AllowedIPs   []net.IP
	// AllowInsecureHTTP 为 false 时，出站商户通知只允许 https。
	// 仅在确有未升级 HTTPS 的存量商户时通过 VMQ_NOTIFY_ALLOW_HTTP=true 显式放开，
	// 且该状态应视为尚未关闭的安全门槛。
	AllowInsecureHTTP bool
}

type RateLimitRule struct {
	Limit  int
	Window time.Duration
}

type RateLimitConfig struct {
	Login        RateLimitRule
	Create       RateLimitRule
	PublicRead   RateLimitRule
	PublicToken  RateLimitRule
	QRCode       RateLimitRule
	MonitorHeart RateLimitRule
	MonitorPush  RateLimitRule
	TrustedCIDRs []*net.IPNet
	TrustedIPs   []net.IP
}

type ServerConfig struct {
	Host              string
	Port              int
	Mode              string
	FrontendURL       string
	AllowedOrigin     string
	ReadHeaderTimeout time.Duration
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ShutdownTimeout   time.Duration
}

func (c ServerConfig) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}

type DatabaseConfig struct {
	Host            string
	Port            int
	Name            string
	User            string
	Password        string
	Charset         string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
}

type TokenConfig struct {
	Secret string
	Issuer string
	TTL    time.Duration
}

type RuntimeConfig struct {
	Mode RuntimeMode
	// AutoMigrate 控制启动时是否自动应用待执行的数据库迁移。
	// 默认开启；只读 shadow 实例即使开启也不会写库（由启动流程拒绝）。
	AutoMigrate bool
}

type JobConfig struct {
	NotificationPollInterval   time.Duration
	NotificationAttemptTimeout time.Duration
	NotificationLeaseDuration  time.Duration
	NotificationBatchSize      int
	NotificationConcurrency    int
	NotificationMaxAttempts    int
	LifecyclePollInterval      time.Duration
	LifecycleAttemptTimeout    time.Duration
	LifecycleBatchSize         int
	MonitorHeartbeatTimeout    time.Duration
	MonitorSignTTL             time.Duration
	// MonitorMatchSkew 是到账推送匹配订单时容忍的设备时钟偏差。
	MonitorMatchSkew time.Duration
	// HistoryRetention 是到账事件与已完结通知消息的保留时长，0 表示不清理。
	HistoryRetention time.Duration
}

func (c RuntimeConfig) CanWrite() bool {
	return c.Mode == RuntimeWriter
}

func LoadDatabase() (DatabaseConfig, error) {
	loadDotEnv()

	databasePort, err := integerAny([]string{"VMQ_DB_PORT", "DB_HOSTPORT"}, 3306)
	if err != nil || databasePort < 1 || databasePort > 65535 {
		return DatabaseConfig{}, fmt.Errorf("数据库端口配置无效")
	}
	maxOpen, err := integer("VMQ_DB_MAX_OPEN_CONNS", 50)
	if err != nil || maxOpen < 1 {
		return DatabaseConfig{}, fmt.Errorf("VMQ_DB_MAX_OPEN_CONNS 配置无效")
	}
	maxIdle, err := integer("VMQ_DB_MAX_IDLE_CONNS", 10)
	if err != nil || maxIdle < 0 || maxIdle > maxOpen {
		return DatabaseConfig{}, fmt.Errorf("VMQ_DB_MAX_IDLE_CONNS 配置无效")
	}
	connectionLifetime, err := duration("VMQ_DB_CONN_MAX_LIFETIME", time.Hour)
	if err != nil {
		return DatabaseConfig{}, err
	}
	return DatabaseConfig{
		Host:            first([]string{"VMQ_DB_HOST", "DB_HOSTNAME"}, "127.0.0.1"),
		Port:            databasePort,
		Name:            first([]string{"VMQ_DB_NAME", "DB_DATABASE"}, "vmq"),
		User:            first([]string{"VMQ_DB_USER", "DB_USERNAME"}, "root"),
		Password:        first([]string{"VMQ_DB_PASSWORD", "DB_PASSWORD"}, ""),
		Charset:         first([]string{"VMQ_DB_CHARSET", "DB_CHARSET"}, "utf8mb4"),
		MaxOpenConns:    maxOpen,
		MaxIdleConns:    maxIdle,
		ConnMaxLifetime: connectionLifetime,
	}, nil
}

func Load() (Config, error) {
	loadDotEnv()

	serverPort, err := integer("VMQ_SERVER_PORT", 8080)
	if err != nil || serverPort < 1 || serverPort > 65535 {
		return Config{}, fmt.Errorf("VMQ_SERVER_PORT 配置无效")
	}

	databasePort, err := integerAny([]string{"VMQ_DB_PORT", "DB_HOSTPORT"}, 3306)
	if err != nil || databasePort < 1 || databasePort > 65535 {
		return Config{}, fmt.Errorf("数据库端口配置无效")
	}

	maxOpen, err := integer("VMQ_DB_MAX_OPEN_CONNS", 50)
	if err != nil || maxOpen < 1 {
		return Config{}, fmt.Errorf("VMQ_DB_MAX_OPEN_CONNS 配置无效")
	}
	maxIdle, err := integer("VMQ_DB_MAX_IDLE_CONNS", 10)
	if err != nil || maxIdle < 0 || maxIdle > maxOpen {
		return Config{}, fmt.Errorf("VMQ_DB_MAX_IDLE_CONNS 配置无效")
	}

	frontendURL, err := validateFrontendURL(first([]string{"VMQ_FRONTEND_URL", "APP_FRONTEND_URL"}, ""))
	if err != nil {
		return Config{}, err
	}
	// 未配置允许的跨域来源时保持为空，由 CORS 中间件默认拒绝跨域；
	// 单服务同源部署本身不需要 CORS，因此不再回退为通配符 "*"。
	allowedOrigin := first([]string{"VMQ_ALLOWED_ORIGIN"}, frontendURL)

	mode := RuntimeMode(strings.ToLower(first([]string{"VMQ_RUNTIME_MODE", "VMQ_WRITE_MODE", "WRITE_MODE"}, string(RuntimeWriter))))
	if mode != RuntimeShadow && mode != RuntimeWriter {
		return Config{}, fmt.Errorf("VMQ_RUNTIME_MODE 只允许 %q 或 %q", RuntimeShadow, RuntimeWriter)
	}
	autoMigrate, err := boolean("VMQ_AUTO_MIGRATE", true)
	if err != nil {
		return Config{}, errors.New("VMQ_AUTO_MIGRATE 只接受 true/false")
	}

	tokenSecret, ok := lookup("VMQ_TOKEN_SECRET", "TOKEN_SECRET")
	if !ok || len(strings.TrimSpace(tokenSecret)) < 32 {
		return Config{}, errors.New("VMQ_TOKEN_SECRET 必须显式配置且不少于 32 个字符")
	}
	tokenIssuer, ok := lookup("VMQ_TOKEN_ISSUER", "TOKEN_ISSUER")
	if !ok || strings.TrimSpace(tokenIssuer) == "" {
		return Config{}, errors.New("VMQ_TOKEN_ISSUER 必须显式配置")
	}
	tokenTTL, err := requiredDuration([]string{"VMQ_TOKEN_TTL", "TOKEN_TTL"})
	if err != nil || tokenTTL <= 0 {
		return Config{}, errors.New("VMQ_TOKEN_TTL 必须显式配置为正时长")
	}

	readHeaderTimeout, err := duration("VMQ_SERVER_READ_HEADER_TIMEOUT", 5*time.Second)
	if err != nil {
		return Config{}, err
	}
	readTimeout, err := duration("VMQ_SERVER_READ_TIMEOUT", 30*time.Second)
	if err != nil {
		return Config{}, err
	}
	writeTimeout, err := duration("VMQ_SERVER_WRITE_TIMEOUT", 30*time.Second)
	if err != nil {
		return Config{}, err
	}
	idleTimeout, err := duration("VMQ_SERVER_IDLE_TIMEOUT", 60*time.Second)
	if err != nil {
		return Config{}, err
	}
	shutdownTimeout, err := duration("VMQ_SERVER_SHUTDOWN_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	connectionLifetime, err := duration("VMQ_DB_CONN_MAX_LIFETIME", time.Hour)
	if err != nil {
		return Config{}, err
	}
	notificationPollInterval, err := duration("VMQ_NOTIFICATION_POLL_INTERVAL", 2*time.Second)
	if err != nil {
		return Config{}, err
	}
	notificationAttemptTimeout, err := duration("VMQ_NOTIFICATION_ATTEMPT_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	notificationLeaseDuration, err := duration("VMQ_NOTIFICATION_LEASE_DURATION", 45*time.Second)
	if err != nil {
		return Config{}, err
	}
	if notificationLeaseDuration <= notificationAttemptTimeout {
		return Config{}, errors.New("VMQ_NOTIFICATION_LEASE_DURATION 必须大于单次通知超时")
	}
	notificationBatchSize, err := integer("VMQ_NOTIFICATION_BATCH_SIZE", 20)
	if err != nil || notificationBatchSize < 1 || notificationBatchSize > 100 {
		return Config{}, errors.New("VMQ_NOTIFICATION_BATCH_SIZE 必须在 1 到 100 之间")
	}
	notificationConcurrency, err := integer("VMQ_NOTIFICATION_CONCURRENCY", 4)
	if err != nil || notificationConcurrency < 1 || notificationConcurrency > 100 {
		return Config{}, errors.New("VMQ_NOTIFICATION_CONCURRENCY 必须在 1 到 100 之间")
	}
	notificationMaxAttempts, err := integer("VMQ_NOTIFICATION_MAX_ATTEMPTS", 20)
	if err != nil || notificationMaxAttempts < 1 || notificationMaxAttempts > 1000 {
		return Config{}, errors.New("VMQ_NOTIFICATION_MAX_ATTEMPTS 必须在 1 到 1000 之间")
	}
	historyRetention, err := optionalDuration("VMQ_HISTORY_RETENTION", 30*24*time.Hour)
	if err != nil {
		return Config{}, err
	}
	lifecyclePollInterval, err := duration("VMQ_LIFECYCLE_POLL_INTERVAL", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	lifecycleAttemptTimeout, err := duration("VMQ_LIFECYCLE_ATTEMPT_TIMEOUT", 10*time.Second)
	if err != nil {
		return Config{}, err
	}
	lifecycleBatchSize, err := integer("VMQ_LIFECYCLE_BATCH_SIZE", 100)
	if err != nil || lifecycleBatchSize < 1 || lifecycleBatchSize > 500 {
		return Config{}, errors.New("VMQ_LIFECYCLE_BATCH_SIZE 必须在 1 到 500 之间")
	}
	monitorHeartbeatTimeout, err := duration("VMQ_MONITOR_HEARTBEAT_TIMEOUT", 3*time.Minute)
	if err != nil {
		return Config{}, err
	}
	monitorSignTTL, err := duration("VMQ_MONITOR_SIGN_TTL", 5*time.Minute)
	if err != nil {
		return Config{}, err
	}
	monitorMatchSkew, err := duration("VMQ_MONITOR_MATCH_SKEW", time.Minute)
	if err != nil {
		return Config{}, err
	}
	if monitorMatchSkew > monitorSignTTL {
		return Config{}, errors.New("VMQ_MONITOR_MATCH_SKEW 不能大于 VMQ_MONITOR_SIGN_TTL")
	}

	loginRate, err := rateLimitRule("VMQ_RATE_LOGIN_LIMIT", "VMQ_RATE_LOGIN_WINDOW", 10, time.Minute)
	if err != nil {
		return Config{}, err
	}
	createRate, err := rateLimitRule("VMQ_RATE_CREATE_LIMIT", "VMQ_RATE_CREATE_WINDOW", 30, time.Minute)
	if err != nil {
		return Config{}, err
	}
	publicReadRate, err := rateLimitRule("VMQ_RATE_PUBLIC_READ_LIMIT", "VMQ_RATE_PUBLIC_READ_WINDOW", 60, time.Minute)
	if err != nil {
		return Config{}, err
	}
	publicTokenRate, err := rateLimitRule("VMQ_RATE_PUBLIC_TOKEN_LIMIT", "VMQ_RATE_PUBLIC_TOKEN_WINDOW", 60, time.Minute)
	if err != nil {
		return Config{}, err
	}
	qrcodeRate, err := rateLimitRule("VMQ_RATE_QRCODE_LIMIT", "VMQ_RATE_QRCODE_WINDOW", 30, time.Minute)
	if err != nil {
		return Config{}, err
	}
	monitorHeartRate, err := rateLimitRule("VMQ_RATE_MONITOR_HEART_LIMIT", "VMQ_RATE_MONITOR_HEART_WINDOW", 120, time.Minute)
	if err != nil {
		return Config{}, err
	}
	monitorPushRate, err := rateLimitRule("VMQ_RATE_MONITOR_PUSH_LIMIT", "VMQ_RATE_MONITOR_PUSH_WINDOW", 60, time.Minute)
	if err != nil {
		return Config{}, err
	}
	trustedProxyCIDRs, trustedProxyIPs, err := parseTrustedProxies(first([]string{"VMQ_TRUSTED_PROXY_CIDR", "VMQ_TRUSTED_PROXY_CIDRS"}, ""))
	if err != nil {
		return Config{}, err
	}

	outboundAllowedCIDRs, outboundAllowedIPs := parseAllowCIDR(first([]string{"VMQ_NOTIFY_ALLOW_CIDR", "NOTIFY_ALLOW_CIDR"}, ""))
	outboundAllowHTTP, err := boolean("VMQ_NOTIFY_ALLOW_HTTP", false)
	if err != nil {
		return Config{}, err
	}

	masterKey, err := loadMasterKey()
	if err != nil {
		return Config{}, err
	}

	return Config{
		Server: ServerConfig{
			Host:              first([]string{"VMQ_SERVER_HOST"}, "0.0.0.0"),
			Port:              serverPort,
			Mode:              first([]string{"VMQ_SERVER_MODE"}, "release"),
			FrontendURL:       frontendURL,
			AllowedOrigin:     allowedOrigin,
			ReadHeaderTimeout: readHeaderTimeout,
			ReadTimeout:       readTimeout,
			WriteTimeout:      writeTimeout,
			IdleTimeout:       idleTimeout,
			ShutdownTimeout:   shutdownTimeout,
		},
		Database: DatabaseConfig{
			Host:            first([]string{"VMQ_DB_HOST", "DB_HOSTNAME"}, "127.0.0.1"),
			Port:            databasePort,
			Name:            first([]string{"VMQ_DB_NAME", "DB_DATABASE"}, "vmq"),
			User:            first([]string{"VMQ_DB_USER", "DB_USERNAME"}, "root"),
			Password:        first([]string{"VMQ_DB_PASSWORD", "DB_PASSWORD"}, ""),
			Charset:         first([]string{"VMQ_DB_CHARSET", "DB_CHARSET"}, "utf8mb4"),
			MaxOpenConns:    maxOpen,
			MaxIdleConns:    maxIdle,
			ConnMaxLifetime: connectionLifetime,
		},
		Token: TokenConfig{
			Secret: strings.TrimSpace(tokenSecret),
			Issuer: strings.TrimSpace(tokenIssuer),
			TTL:    tokenTTL,
		},
		Runtime: RuntimeConfig{Mode: mode, AutoMigrate: autoMigrate},
		Jobs: JobConfig{
			NotificationPollInterval:   notificationPollInterval,
			NotificationAttemptTimeout: notificationAttemptTimeout,
			NotificationLeaseDuration:  notificationLeaseDuration,
			NotificationBatchSize:      notificationBatchSize,
			NotificationConcurrency:    notificationConcurrency,
			NotificationMaxAttempts:    notificationMaxAttempts,
			LifecyclePollInterval:      lifecyclePollInterval,
			LifecycleAttemptTimeout:    lifecycleAttemptTimeout,
			LifecycleBatchSize:         lifecycleBatchSize,
			MonitorHeartbeatTimeout:    monitorHeartbeatTimeout,
			MonitorSignTTL:             monitorSignTTL,
			MonitorMatchSkew:           monitorMatchSkew,
			HistoryRetention:           historyRetention,
		},
		Outbound: OutboundConfig{
			AllowedCIDRs:      outboundAllowedCIDRs,
			AllowedIPs:        outboundAllowedIPs,
			AllowInsecureHTTP: outboundAllowHTTP,
		},
		RateLimit: RateLimitConfig{
			Login:        loginRate,
			Create:       createRate,
			PublicRead:   publicReadRate,
			PublicToken:  publicTokenRate,
			QRCode:       qrcodeRate,
			MonitorHeart: monitorHeartRate,
			MonitorPush:  monitorPushRate,
			TrustedCIDRs: trustedProxyCIDRs,
			TrustedIPs:   trustedProxyIPs,
		},
		MasterKey: masterKey,
	}, nil
}

// masterKeyBytes 是 AES-256 的固定密钥长度；短于此长度的密钥不允许进入生产。
const masterKeyBytes = 32

// loadMasterKey 解析主密钥配置。
//
// 宽松策略（设计文档 §4.1）：四个变量都为空时不报错，存量部署升级零感知；
// 但只要填了 VMQ_MASTER_KEY，就必须完全合法——配错的主密钥比缺失更危险，
// 因为它照样能启动，之后所有解密失败而 hint 字段看起来一切正常。
func loadMasterKey() (MasterKeyConfig, error) {
	raw, configured := lookup("VMQ_MASTER_KEY")
	if !configured || strings.TrimSpace(raw) == "" {
		return MasterKeyConfig{}, nil
	}

	current, err := decodeMasterKey("VMQ_MASTER_KEY", raw)
	if err != nil {
		return MasterKeyConfig{}, err
	}

	writeVersion, err := integer("VMQ_MASTER_KEY_VERSION", 1)
	if err != nil || writeVersion <= 0 {
		return MasterKeyConfig{}, errors.New("VMQ_MASTER_KEY_VERSION 必须是大于 0 的整数")
	}

	keys := map[int][]byte{writeVersion: current}

	oldRaw, oldConfigured := lookup("VMQ_MASTER_KEY_OLD")
	if oldConfigured && strings.TrimSpace(oldRaw) != "" {
		old, err := decodeMasterKey("VMQ_MASTER_KEY_OLD", oldRaw)
		if err != nil {
			return MasterKeyConfig{}, err
		}
		// 默认旧键版本为「当前版本 - 1」，符合一次只轮换一档的运维习惯。
		oldVersion, err := integer("VMQ_MASTER_KEY_OLD_VERSION", writeVersion-1)
		if err != nil || oldVersion <= 0 {
			// 当前版本为 1 时不存在「上一版」，此时只填 VMQ_MASTER_KEY_OLD 是配置矛盾，
			// 报错必须点明成因与出路，否则运维只会看到「版本号必须是正整数」而无从下手。
			return MasterKeyConfig{}, fmt.Errorf(
				"VMQ_MASTER_KEY_OLD_VERSION 必须是大于 0 的整数（未显式配置时默认取当前版本-1=%d；"+
					"当前版本为 1 表示尚未轮换过，请勿配置 VMQ_MASTER_KEY_OLD，或显式指定旧键的版本号）",
				writeVersion-1)
		}
		if oldVersion == writeVersion {
			// 新旧版本相同会让密文的 key_version 失去区分能力，重加密任务将无法收敛。
			return MasterKeyConfig{}, errors.New("VMQ_MASTER_KEY_OLD_VERSION 不能与 VMQ_MASTER_KEY_VERSION 相同")
		}
		keys[oldVersion] = old
	}

	return MasterKeyConfig{Keys: keys, WriteVersion: writeVersion}, nil
}

// decodeMasterKey 只接受标准 base64 且解码后必须正好 32 字节。
func decodeMasterKey(name, raw string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("%s 必须是合法的 base64（可用 `openssl rand -base64 32` 生成）", name)
	}
	if len(decoded) != masterKeyBytes {
		return nil, fmt.Errorf("%s 解码后必须正好 %d 字节，实际 %d 字节", name, masterKeyBytes, len(decoded))
	}
	return decoded, nil
}

func lookup(names ...string) (string, bool) {
	for _, name := range names {
		if value, ok := os.LookupEnv(name); ok {
			return value, true
		}
	}
	return "", false
}

func first(names []string, fallback string) string {
	if value, ok := lookup(names...); ok {
		return value
	}
	return fallback
}

func integer(name string, fallback int) (int, error) {
	return integerAny([]string{name}, fallback)
}

// boolean 解析布尔型开关，只接受明确的真假字面量，避免拼写错误被静默当作 true。
func boolean(name string, fallback bool) (bool, error) {
	value, ok := lookup(name)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true, nil
	case "0", "false", "no", "off":
		return false, nil
	default:
		return false, fmt.Errorf("%s 只允许 true/false", name)
	}
}

func integerAny(names []string, fallback int) (int, error) {
	value, ok := lookup(names...)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	return strconv.Atoi(value)
}

func duration(name string, fallback time.Duration) (time.Duration, error) {
	value, ok := lookup(name)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s 配置无效", name)
	}
	return parsed, nil
}

// validateFrontendURL 要求显式配置买家可访问的公网地址。
// 收银台链接由该地址拼接，缺失时下单响应只能返回空 redirectUrl，
// 等于把配置错误推迟到商户侧暴露，因此必须在启动期拦下。
func validateFrontendURL(raw string) (string, error) {
	trimmed := strings.TrimRight(strings.TrimSpace(raw), "/")
	if trimmed == "" {
		return "", errors.New("VMQ_FRONTEND_URL 必须显式配置为买家可访问的公网地址")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errors.New("VMQ_FRONTEND_URL 必须是 http(s) 绝对地址")
	}
	return trimmed, nil
}

// optionalDuration 允许显式配置 0 来关闭对应能力（例如关闭历史清理）。
func optionalDuration(name string, fallback time.Duration) (time.Duration, error) {
	value, ok := lookup(name)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed < 0 {
		return 0, fmt.Errorf("%s 配置无效", name)
	}
	return parsed, nil
}

func requiredDuration(names []string) (time.Duration, error) {
	value, ok := lookup(names...)
	if !ok || strings.TrimSpace(value) == "" {
		return 0, errors.New("缺少时长配置")
	}
	if parsed, err := time.ParseDuration(value); err == nil {
		return parsed, nil
	}
	seconds, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, err
	}
	return time.Duration(seconds) * time.Second, nil
}

func DefaultRateLimitConfig() RateLimitConfig {
	return RateLimitConfig{
		Login:        RateLimitRule{Limit: 10, Window: time.Minute},
		Create:       RateLimitRule{Limit: 30, Window: time.Minute},
		PublicRead:   RateLimitRule{Limit: 60, Window: time.Minute},
		PublicToken:  RateLimitRule{Limit: 60, Window: time.Minute},
		QRCode:       RateLimitRule{Limit: 30, Window: time.Minute},
		MonitorHeart: RateLimitRule{Limit: 120, Window: time.Minute},
		MonitorPush:  RateLimitRule{Limit: 60, Window: time.Minute},
	}
}

func rateLimitRule(limitName, windowName string, defaultLimit int, defaultWindow time.Duration) (RateLimitRule, error) {
	limit, err := integer(limitName, defaultLimit)
	if err != nil || limit < 1 {
		return RateLimitRule{}, fmt.Errorf("%s 配置无效", limitName)
	}
	window, err := duration(windowName, defaultWindow)
	if err != nil {
		return RateLimitRule{}, err
	}
	return RateLimitRule{Limit: limit, Window: window}, nil
}

func parseTrustedProxies(raw string) ([]*net.IPNet, []net.IP, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil, nil
	}
	var cidrs []*net.IPNet
	var ips []net.IP
	for _, item := range strings.Split(raw, ",") {
		token := strings.TrimSpace(item)
		if token == "" {
			continue
		}
		if strings.Contains(token, "/") {
			_, ipNet, err := net.ParseCIDR(token)
			if err != nil || ipNet == nil {
				return nil, nil, fmt.Errorf("VMQ_TRUSTED_PROXY_CIDR 包含无效网段: %s", token)
			}
			cidrs = append(cidrs, ipNet)
			continue
		}
		ip := net.ParseIP(token)
		if ip == nil {
			return nil, nil, fmt.Errorf("VMQ_TRUSTED_PROXY_CIDR 包含无效地址: %s", token)
		}
		ips = append(ips, ip)
	}
	return cidrs, ips, nil
}

func parseAllowCIDR(raw string) ([]*net.IPNet, []net.IP) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var cidrs []*net.IPNet
	var ips []net.IP
	for _, item := range strings.Split(raw, ",") {
		token := strings.TrimSpace(item)
		if token == "" {
			continue
		}
		if strings.Contains(token, "/") {
			_, ipNet, err := net.ParseCIDR(token)
			if err == nil && ipNet != nil {
				cidrs = append(cidrs, ipNet)
			}
		} else {
			ip := net.ParseIP(token)
			if ip != nil {
				ips = append(ips, ip)
			}
		}
	}
	return cidrs, ips
}

func loadDotEnv() {
	candidates := []string{".env", "../.env"}
	for _, path := range candidates {
		data, err := os.ReadFile(path) // #nosec G304 -- 候选路径固定为 .env / ../.env，不接受用户输入
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			if strings.HasPrefix(line, "export ") {
				line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
			}
			parts := strings.SplitN(line, "=", 2)
			if len(parts) != 2 {
				continue
			}
			key := strings.TrimSpace(parts[0])
			val := strings.TrimSpace(parts[1])
			if (strings.HasPrefix(val, "\"") && strings.HasSuffix(val, "\"")) ||
				(strings.HasPrefix(val, "'") && strings.HasSuffix(val, "'")) {
				if len(val) >= 2 {
					val = val[1 : len(val)-1]
				}
			}
			if _, exists := os.LookupEnv(key); !exists {
				_ = os.Setenv(key, val)
			}
		}
		break
	}
}
