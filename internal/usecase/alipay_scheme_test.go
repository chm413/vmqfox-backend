package usecase

// 支付宝转账深度链接（alipays:// 转账到账户）的用例层契约。
//
// 这里钉住的不是「字符串怎么拼」（那是 domain 的事），而是**取数口径**：
// 金额必须取实收金额（really_price），收款人必须是后台配置的 2088 UID，
// memo 必须带本系统交易号；非支付宝订单/未配置/非法 UID 时回空串让收银台退回扫码。

import (
	"context"
	"net/url"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/domain/order"
	"github.com/hulisang/vmqfox-backend/internal/domain/payment"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// alipayUserIDSettings 只对指定键返回配置值，其余键沿用默认。
type alipayUserIDSettings struct {
	values map[string]string
}

func (s alipayUserIDSettings) Get(_ context.Context, key string) (string, error) {
	if value, ok := s.values[key]; ok {
		return value, nil
	}
	return "5", nil
}

func (alipayUserIDSettings) GetMany(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (alipayUserIDSettings) GetManyForUpdate(context.Context, []string) (map[string]string, error) {
	return map[string]string{}, nil
}

func (alipayUserIDSettings) Set(context.Context, string, string) error { return nil }

func (alipayUserIDSettings) SetMany(context.Context, map[string]string) error { return nil }

var _ port.SettingRepository = alipayUserIDSettings{}

// TestAlipayTransferSchemeUsesReallyPriceAndMemo 锁定金额与备注口径：
// 金额必须取实收金额，memo 必须是本系统交易号。
func TestAlipayTransferSchemeUsesReallyPriceAndMemo(t *testing.T) {
	service := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.AlipayUserIDKey: "2088123456789012",
	}}}

	scheme := service.alipayTransferScheme(context.Background(), order.Order{
		Type:             payment.Alipay,
		PayID:            "202612010001",
		PriceCents:       100, // 下单金额 1.00
		ReallyPriceCents: 101, // 实收（微调后）1.01
		CreatedAt:        time.Unix(1_700_000_000, 0),
	})
	if scheme == "" {
		t.Fatal("配置齐全时应生成转账链接")
	}

	parsed, err := url.Parse(scheme)
	if err != nil {
		t.Fatalf("转账链接无法解析: %v", err)
	}
	values := parsed.Query()
	if got := values.Get("amount"); got != "1.01" {
		t.Fatalf("金额必须取实收金额 1.01，实际 %q（若为 1.00 说明用了下单金额，核销会失败）", got)
	}
	if got := values.Get("userId"); got != "2088123456789012" {
		t.Fatalf("收款人必须是后台配置的 UID，实际 %q", got)
	}
	if got := values.Get("memo"); got != "202612010001" {
		t.Fatalf("memo 必须是交易号，实际 %q", got)
	}
	if got := values.Get("appId"); got != "09999988" {
		t.Fatalf("appId 必须是 09999988，实际 %q", got)
	}
	if got := values.Get("actionType"); got != "toAccount" {
		t.Fatalf("actionType 必须是 toAccount，实际 %q", got)
	}
	if got := values.Get("goBack"); got != "NO" {
		t.Fatalf("goBack 必须是 NO，实际 %q", got)
	}
}

// TestAlipayUserIDView 锁定收款人 UID 口径：仅支付宝订单且配置合法 UID 时返回，其余为空。
func TestAlipayUserIDView(t *testing.T) {
	service := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.AlipayUserIDKey: "2088123456789012",
	}}}
	if got := service.alipayUserID(context.Background(), order.Order{Type: payment.Alipay}); got != "2088123456789012" {
		t.Fatalf("支付宝订单应返回 UID，实际 %q", got)
	}
	if got := service.alipayUserID(context.Background(), order.Order{Type: payment.Wechat}); got != "" {
		t.Fatalf("非支付宝订单不得返回 UID，实际 %q", got)
	}

	noUserID := &OrderService{settings: alipayUserIDSettings{values: map[string]string{}}}
	if got := noUserID.alipayUserID(context.Background(), order.Order{Type: payment.Alipay}); got != "" {
		t.Fatalf("未配置 UID 时必须回空串，实际 %q", got)
	}
}

// TestAlipayUserIDViewFallsBackToLegacyUID 锁定旧库兼容：旧键里已经是合法 2088 UID 时仍可用；
// 手机号/邮箱不是 UID，不得生成转账链接。
func TestAlipayUserIDViewFallsBackToLegacyUID(t *testing.T) {
	legacy := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.LegacyAlipayAccountKey: "2088999999999999",
	}}}
	if got := legacy.alipayUserID(context.Background(), order.Order{Type: payment.Alipay}); got != "2088999999999999" {
		t.Fatalf("旧键中的合法 UID 应兼容读取，实际 %q", got)
	}

	notUID := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.LegacyAlipayAccountKey: "pay@example.com",
	}}}
	if got := notUID.alipayUserID(context.Background(), order.Order{Type: payment.Alipay}); got != "" {
		t.Fatalf("旧键中的邮箱不是 UID，必须回空串，实际 %q", got)
	}
}

// TestAlipayTransferSchemeFallsBackToQR 锁定两个兜底：非支付宝订单、未配置/非法 UID。
// 这些情况必须回空串——返回半成品链接会让收银台跳到一个空白页。
func TestAlipayTransferSchemeFallsBackToQR(t *testing.T) {
	service := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.AlipayUserIDKey: "2088123456789012",
	}}}
	if got := service.alipayTransferScheme(context.Background(), order.Order{
		Type:             payment.Wechat,
		ReallyPriceCents: 101,
	}); got != "" {
		t.Fatalf("非支付宝订单不得生成转账链接，实际 %q", got)
	}

	noUserID := &OrderService{settings: alipayUserIDSettings{values: map[string]string{}}}
	if got := noUserID.alipayTransferScheme(context.Background(), order.Order{
		Type:             payment.Alipay,
		ReallyPriceCents: 101,
	}); got != "" {
		t.Fatalf("未配置 UID 时必须回空串（收银台退回扫码），实际 %q", got)
	}

	invalid := &OrderService{settings: alipayUserIDSettings{values: map[string]string{
		setting.AlipayUserIDKey: "pay@example.com",
	}}}
	if got := invalid.alipayTransferScheme(context.Background(), order.Order{
		Type:             payment.Alipay,
		ReallyPriceCents: 101,
	}); got != "" {
		t.Fatalf("非法 UID 必须回空串，实际 %q", got)
	}
}
