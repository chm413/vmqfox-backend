package usecase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/domain/merchant"
	"github.com/hulisang/vmqfox-backend/internal/domain/order"
	"github.com/hulisang/vmqfox-backend/internal/domain/payment"
	"github.com/hulisang/vmqfox-backend/internal/domain/secret"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// defaultMonitorSignTTL 是挂机端签名时间戳的默认允许偏移窗口。
const defaultMonitorSignTTL = 5 * time.Minute

const (
	// defaultMonitorMatchSkew 是匹配订单时允许的挂机端时钟偏差：
	// 用「到账时间 + 偏差」作为订单创建时间上界，使「付款之后才创建的订单」不可能被这笔付款结算。
	defaultMonitorMatchSkew = time.Minute
	// closedReopenWindow 是订单被超时关闭后，仍允许由真实到账回补的时间窗口。
	// 覆盖「关闭事务先提交、到账推送随后取得行锁」的竞态，避免用户的付款被记成无订单转账。
	closedReopenWindow = 10 * time.Minute
)

type HeartbeatInput struct {
	Timestamp string
	Sign      string
}

type PaymentPushInput struct {
	Timestamp string
	Type      string
	Price     string
	Sign      string
}

type PaymentPushResult struct {
	Matched   bool
	Duplicate bool
	Order     order.Order
}

type MonitorServiceDeps struct {
	Transactions port.TransactionManager
	Orders       port.OrderRepository
	PriceLocks   port.PriceLockRepository
	Settings     port.SettingRepository
	Events       port.PaymentEventRepository
	Outbox       port.OutboxRepository
	Clock        port.Clock
	PublicTokens port.PublicTokenGenerator
	// Merchants / MerchantKeys / MasterKeys 只在 EPay 订单上使用（取 pid、解密 V1/V2 密钥）。
	// 原生订单不碰它们，因此缺失不会影响原生链路；EPay 订单会在载荷生成阶段
	// 明确报「依赖未装配」，并按 §6.6 落通知失败而不是回滚支付。
	Merchants    port.MerchantRepository
	MerchantKeys port.MerchantKeyRepository
	MasterKeys   *secret.Box
	SignTTL      time.Duration
	// MatchSkew 是匹配订单时容忍的挂机端时钟偏差；必须不小于设备的实际时钟误差。
	MatchSkew time.Duration
	// Tunables 提供后台可热更新的签名窗口与匹配偏差；为 nil 时使用上面的静态值。
	Tunables func() config.Tunables
}

type MonitorService struct {
	transactions port.TransactionManager
	orders       port.OrderRepository
	priceLocks   port.PriceLockRepository
	settings     port.SettingRepository
	events       port.PaymentEventRepository
	outbox       port.OutboxRepository
	clock        port.Clock
	publicTokens port.PublicTokenGenerator
	merchants    port.MerchantRepository
	merchantKeys port.MerchantKeyRepository
	masterKeys   *secret.Box
	signTTL      time.Duration
	matchSkew    time.Duration
	tunables     func() config.Tunables
}

func NewMonitorService(deps MonitorServiceDeps) (*MonitorService, error) {
	if deps.Transactions == nil || deps.Orders == nil || deps.PriceLocks == nil || deps.Settings == nil ||
		deps.Events == nil || deps.Outbox == nil || deps.Clock == nil || deps.PublicTokens == nil {
		return nil, errors.New("监控用例依赖不完整")
	}
	signTTL := deps.SignTTL
	if signTTL <= 0 {
		// 配置缺失时回退到默认窗口，避免误配置把重放保护整体关掉。
		signTTL = defaultMonitorSignTTL
	}
	matchSkew := deps.MatchSkew
	if matchSkew <= 0 {
		matchSkew = defaultMonitorMatchSkew
	}
	if matchSkew > signTTL {
		// 匹配窗口大于签名容忍窗口没有意义，且会放大错配风险。
		matchSkew = signTTL
	}
	return &MonitorService{
		transactions: deps.Transactions,
		orders:       deps.Orders,
		priceLocks:   deps.PriceLocks,
		settings:     deps.Settings,
		events:       deps.Events,
		outbox:       deps.Outbox,
		clock:        deps.Clock,
		publicTokens: deps.PublicTokens,
		merchants:    deps.Merchants,
		merchantKeys: deps.MerchantKeys,
		masterKeys:   deps.MasterKeys,
		signTTL:      signTTL,
		matchSkew:    matchSkew,
		tunables:     deps.Tunables,
	}, nil
}

// signTTLValue / matchSkewValue 每次取当前生效值，后台调整后无需重启。
func (s *MonitorService) signTTLValue() time.Duration {
	if s.tunables != nil {
		if value := s.tunables().MonitorSignTTL; value > 0 {
			return value
		}
	}
	return s.signTTL
}

func (s *MonitorService) matchSkewValue() time.Duration {
	if s.tunables != nil {
		ttl := s.signTTLValue()
		value := s.tunables().MonitorMatchSkew
		if value < 0 {
			return 0
		}
		if value > ttl {
			return ttl
		}
		return value
	}
	return s.matchSkew
}

func (s *MonitorService) Heartbeat(ctx context.Context, input HeartbeatInput) error {
	if input.Timestamp == "" || input.Sign == "" {
		return fail(CodeInvalidArgument, "缺少必要参数")
	}
	key, err := s.settings.Get(ctx, setting.MerchantKey)
	if errors.Is(err, port.ErrNotFound) || key == "" {
		return fail(CodeConfiguration, "系统密钥未设置")
	}
	if err != nil {
		return wrap(CodeDependency, "读取系统密钥失败", err)
	}
	if !validHeartbeatSign(input, key) {
		if usesLegacyHeartbeatSign(input, key) {
			return fail(CodeDeprecatedSignAlgo, "检测到已废弃的 v1 签名，请升级挂机端 App 至 v2（HMAC-SHA-256）")
		}
		return fail(CodeInvalidSignature, "密钥错误---请检查配置数据！")
	}

	now := s.clock.Now()
	if err := s.checkTimestampFreshness(input.Timestamp, now); err != nil {
		return err
	}
	return s.transactions.WithinTransaction(ctx, func(txCtx context.Context) error {
		if err := s.settings.SetMany(txCtx, map[string]string{
			setting.LastHeartKey:    strconv.FormatInt(now.Unix(), 10),
			setting.MonitorStateKey: "1",
		}); err != nil {
			return wrap(CodeDependency, "更新监控心跳失败", err)
		}
		return nil
	})
}

func (s *MonitorService) Push(ctx context.Context, input PaymentPushInput) (PaymentPushResult, error) {
	if input.Timestamp == "" || input.Type == "" || input.Price == "" || input.Sign == "" {
		return PaymentPushResult{}, fail(CodeInvalidArgument, "缺少必要参数")
	}
	typeNumber, err := strconv.Atoi(input.Type)
	if err != nil || typeNumber < 1 || typeNumber > 2 {
		return PaymentPushResult{}, fail(CodeInvalidArgument, "支付类型错误")
	}
	// 已完成 1..2 范围校验。
	paymentType := payment.Type(typeNumber) // #nosec G115
	if !paymentType.Valid() {
		return PaymentPushResult{}, fail(CodeInvalidArgument, "支付类型错误")
	}
	priceCents, err := order.ParseAmountCents(input.Price)
	if err != nil || priceCents <= 0 {
		return PaymentPushResult{}, fail(CodeInvalidArgument, "价格错误")
	}

	key, err := s.settings.Get(ctx, setting.MerchantKey)
	if errors.Is(err, port.ErrNotFound) || key == "" {
		return PaymentPushResult{}, fail(CodeConfiguration, "系统密钥未设置")
	}
	if err != nil {
		return PaymentPushResult{}, wrap(CodeDependency, "读取系统密钥失败", err)
	}
	if !validPushSign(input, key) {
		if usesLegacyPushSign(input, key) {
			return PaymentPushResult{}, fail(CodeDeprecatedSignAlgo, "检测到已废弃的 v1 签名，请升级挂机端 App 至 v2（HMAC-SHA-256）")
		}
		return PaymentPushResult{}, fail(CodeInvalidSignature, "签名校验不通过")
	}

	now := s.clock.Now()
	if err := s.checkTimestampFreshness(input.Timestamp, now); err != nil {
		return PaymentPushResult{}, err
	}
	// 到账时间以挂机端上报的付款时刻为准，匹配订单时用它的上界约束订单创建时间。
	eventTime, ok := parseMonitorTimestamp(input.Timestamp)
	if !ok {
		return PaymentPushResult{}, fail(CodeInvalidArgument, "时间戳格式错误")
	}
	createdBefore := eventTime.Add(s.matchSkewValue())
	eventKey := paymentEventKey(input.Type, input.Price, input.Timestamp)
	result := PaymentPushResult{}
	// paid / notify 跨出事务闭包：支付事实提交后，仍要按 markPaid 的结论决定是否降级通知状态。
	var (
		paid   order.Order
		notify markPaidResult
	)
	err = s.transactions.WithinTransaction(ctx, func(txCtx context.Context) error {
		isNew, recordErr := s.events.RecordIfNew(txCtx, port.PaymentEvent{
			EventKey:    eventKey,
			PaymentType: paymentType,
			PriceCents:  priceCents,
			EventTime:   input.Timestamp,
			CreatedAt:   now,
		})
		if recordErr != nil {
			return wrap(CodeDependency, "记录到账事件失败", recordErr)
		}
		if err := s.settings.Set(txCtx, setting.LastPayKey, strconv.FormatInt(now.Unix(), 10)); err != nil {
			return wrap(CodeDependency, "更新最后到账时间失败", err)
		}
		if !isNew {
			result.Duplicate = true
			return nil
		}

		matched, findErr := s.orders.FindPendingForUpdate(txCtx, paymentType, priceCents, createdBefore)
		if findErr == nil {
			outcome, markErr := s.markPaid(txCtx, matched, order.StatusPending, eventKey, now)
			if markErr != nil {
				return markErr
			}
			matched.State = order.StatusPaid
			matched.PaidAt = now
			paid, notify = matched, outcome
			result.Matched = true
			result.Order = matched
			return nil
		}
		if !errors.Is(findErr, port.ErrNotFound) {
			return wrap(CodeDependency, "查询待支付订单失败", findErr)
		}

		// 订单可能刚好在同一瞬间被生命周期任务关闭：只要付款时间落在关闭窗口内，就把订单回补为已支付。
		reopenable, reopenErr := s.orders.FindReopenableForUpdate(
			txCtx, paymentType, priceCents, createdBefore, eventTime.Add(-closedReopenWindow),
		)
		if reopenErr == nil {
			outcome, markErr := s.markPaid(txCtx, reopenable, order.StatusClosed, eventKey, now)
			if markErr != nil {
				return markErr
			}
			reopenable.State = order.StatusPaid
			reopenable.PaidAt = now
			paid, notify = reopenable, outcome
			result.Matched = true
			result.Order = reopenable
			return nil
		}
		if !errors.Is(reopenErr, port.ErrNotFound) {
			return wrap(CodeDependency, "查询可回补订单失败", reopenErr)
		}

		created, createErr := s.createUnmatchedTransfer(txCtx, eventKey, paymentType, priceCents, now.Unix())
		if createErr != nil {
			return createErr
		}
		result.Order = created
		return nil
	})
	if err != nil {
		return PaymentPushResult{}, err
	}
	// 支付事实已提交：载荷生成失败只能降级为「通知失败」，绝不允许回滚订单状态、
	// 金额锁与到账事件（设计 §6.6）。降级本身失败必须如实上抛，不允许静默掩盖。
	if notify.failure != nil {
		recorder := notifyFailureRecorder{transactions: s.transactions, orders: s.orders, outbox: s.outbox}
		if degradeErr := recorder.record(ctx, paid, eventKey, notify.failure, now); degradeErr != nil {
			return PaymentPushResult{}, degradeErr
		}
		result.Order.State = order.StatusNotifyFailed
	}
	return result, nil
}

// markPaidResult 把「支付事实」与「通知载荷是否就绪」分开返回。
//
// failure 非空表示订单已被确认为已支付，但回调载荷生成失败（密钥缺失、AES 解密失败、
// V1 MD5 / V2 RSA 签名失败）。这类失败不能作为 error 返回：error 会回滚整个到账事务，
// 把「钱已到账」变成「系统里没有这笔支付」，还会连带释放掉的金额锁与到账事件去重。
type markPaidResult struct {
	topic   string
	payload []byte
	failure error
}

// markPaid 把订单从待支付/已关闭推进到已支付，释放价格锁并按需入队商户通知。
// 两条匹配路径（正常待支付、关闭后回补）共用同一套状态转换与通知逻辑，避免规则分叉。
//
// 返回的 error 只表示「支付事实未能落定」（状态冲突、释放金额锁失败、入队写库失败），
// 这类失败回滚是正确行为；而载荷生成失败走 markPaidResult.failure，由调用方在事务提交后降级。
func (s *MonitorService) markPaid(ctx context.Context, value order.Order, from order.Status, eventKey string, now time.Time) (markPaidResult, error) {
	changed, transitionErr := s.orders.Transition(ctx, value.ID, from, order.StatusPaid, now)
	if transitionErr != nil {
		return markPaidResult{}, wrap(CodeDependency, "更新订单支付状态失败", transitionErr)
	}
	if !changed {
		return markPaidResult{}, fail(CodeConflict, "订单状态已变化，请重试")
	}
	if err := s.priceLocks.ReleaseByOrderID(ctx, value.OrderID); err != nil {
		return markPaidResult{}, wrap(CodeDependency, "释放订单金额失败", err)
	}
	if value.NotifyURL == "" {
		return markPaidResult{}, nil
	}

	// 历史原生订单没有可生成的回调（协议已下线），但仍要把支付事实落定；
	// 通知载荷生成失败按 §6.6 降级为通知失败，不回滚支付。
	if value.Protocol == merchant.ProtocolNative {
		return markPaidResult{}, nil
	}
	topic, payload, buildErr := buildNotificationFor(ctx, value, s.merchants, s.merchantKeys, s.masterKeys, now)
	if buildErr != nil {
		return markPaidResult{failure: buildErr}, nil
	}
	if enqueueErr := s.outbox.Enqueue(ctx, port.OutboxMessage{
		ID:            digest("notify", eventKey, value.OrderID),
		Topic:         topic,
		AggregateID:   value.OrderID,
		Payload:       payload,
		EventKey:      eventKey,
		CreatedAt:     now,
		NextAttemptAt: now,
	}); enqueueErr != nil && !errors.Is(enqueueErr, port.ErrAlreadyProcessed) {
		return markPaidResult{}, wrap(CodeDependency, "写入通知事件失败", enqueueErr)
	}
	return markPaidResult{topic: topic, payload: payload}, nil
}

// createUnmatchedTransfer 让无订单转账也遵循公开令牌唯一性约束，并在极低概率冲突时重试。
func (s *MonitorService) createUnmatchedTransfer(ctx context.Context, eventKey string, paymentType payment.Type, priceCents, unixSecond int64) (order.Order, error) {
	for attempt := 0; attempt < publicTokenCreateRetryMax; attempt++ {
		publicToken, tokenErr := newPublicToken(s.publicTokens)
		if tokenErr != nil {
			return order.Order{}, wrap(CodeDependency, "生成无订单转账公开令牌失败", tokenErr)
		}
		created, createErr := s.orders.Create(ctx, unmatchedTransfer(eventKey, publicToken, paymentType, priceCents, unixSecond))
		if errors.Is(createErr, port.ErrPublicTokenConflict) {
			continue
		}
		if createErr != nil {
			return order.Order{}, wrap(CodeDependency, "记录无订单转账失败", createErr)
		}
		return created, nil
	}
	return order.Order{}, fail(CodeDependency, "生成唯一无订单转账公开令牌失败")
}

func validHeartbeatSign(input HeartbeatInput, key string) bool {
	return payment.SignEqual(input.Sign, payment.HeartbeatSignV2(input.Timestamp, key))
}

func validPushSign(input PaymentPushInput, key string) bool {
	return payment.SignEqual(input.Sign, payment.PushSignV2(input.Type, input.Price, input.Timestamp, key))
}

// 下面两个 legacy 判定只用于区分「挂机端未升级」与「密钥配错」，不构成任何放行路径。
func usesLegacyHeartbeatSign(input HeartbeatInput, key string) bool {
	return payment.SignEqual(input.Sign, payment.LegacyHeartbeatSign(input.Timestamp, key))
}

func usesLegacyPushSign(input PaymentPushInput, key string) bool {
	return payment.SignEqual(input.Sign, payment.LegacyPushSign(input.Type, input.Price, input.Timestamp, key))
}

// parseMonitorTimestamp 解析挂机端时间戳；挂机端发送的是毫秒（Java new Date().getTime()）。
func parseMonitorTimestamp(raw string) (time.Time, bool) {
	millis, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || millis <= 0 {
		return time.Time{}, false
	}
	return time.UnixMilli(millis), true
}

// checkTimestampFreshness 双向限制时钟偏移，使被截获的心跳或推送无法在窗口外重放。
func (s *MonitorService) checkTimestampFreshness(raw string, now time.Time) error {
	moment, ok := parseMonitorTimestamp(raw)
	if !ok {
		return fail(CodeInvalidArgument, "时间戳格式错误")
	}
	skew := now.Sub(moment)
	if skew < 0 {
		skew = -skew
	}
	if skew > s.signTTLValue() {
		return fail(CodeStaleTimestamp, "请求时间戳超出允许窗口，请校准挂机端设备时间")
	}
	return nil
}

func paymentEventKey(paymentType, price, timestamp string) string {
	return digest("monitor-push", paymentType, price, timestamp)
}

func digest(parts ...string) string {
	hash := sha256.New()
	for _, part := range parts {
		_, _ = hash.Write([]byte(part))
		_, _ = hash.Write([]byte{0})
	}
	return hex.EncodeToString(hash.Sum(nil))
}

func unmatchedTransfer(eventKey, publicToken string, paymentType payment.Type, priceCents, unixSecond int64) order.Order {
	identifier := "无订单转账-" + strconv.FormatInt(unixSecond, 10) + "-" + eventKey[:8]
	price := order.FormatCents(priceCents)
	return order.Order{
		OrderID:          identifier,
		PublicToken:      publicToken,
		PayID:            identifier,
		Type:             paymentType,
		PriceCents:       priceCents,
		ReallyPriceCents: priceCents,
		PriceText:        price,
		ReallyPriceText:  price,
		State:            order.StatusPaid,
		Param:            "无订单转账",
		CreatedAt:        unixTimeValue(unixSecond),
		PaidAt:           unixTimeValue(unixSecond),
	}
}

func amountText(value string, cents int64) string {
	if value != "" {
		return value
	}
	return order.FormatCents(cents)
}

func unixTimeValue(value int64) time.Time {
	return time.Unix(value, 0)
}
