package usecase

import (
	"context"
	"testing"
	"time"

	"github.com/hulisang/vmqfox-backend/internal/domain/merchant"
	"github.com/hulisang/vmqfox-backend/internal/domain/order"
	"github.com/hulisang/vmqfox-backend/internal/domain/payment"
)

// TestReissueRejectsLegacyNativeOrders 锁定原生协议下线后的补单边界：
// 历史原生单没有可用的回调签名器，补单必须以业务错误拒绝，
// 且不得发生状态转换、不得写 outbox（不能把「已通知」变成空头承诺）。
func TestReissueRejectsLegacyNativeOrders(t *testing.T) {
	orders := &reissueOrders{value: reissueTestOrder(merchant.ProtocolNative)}
	outbox := &recordingOutbox{}
	service := newReissueService(t, orders,
		newMapSettings(nil), newEPayMerchants(testMerchantID), epayMerchantKeys{},
		newTestSecretBox(t), outbox, &passthroughTransactions{})

	err := service.ReissueByID(context.Background(), 11)
	if err == nil {
		t.Fatal("历史原生订单补单必须被拒绝")
	}
	if code, _ := ErrorCodeOf(err); code != CodeInvalidState {
		t.Fatalf("应为 CodeInvalidState，实际 code=%v err=%v", code, err)
	}
	if len(orders.transitions) != 0 {
		t.Fatalf("拒绝时不得发生状态转换，实际 %+v", orders.transitions)
	}
	if len(outbox.messages) != 0 {
		t.Fatalf("拒绝时不得写通知消息，实际 %d 条", len(outbox.messages))
	}
}

// TestPushNativeOrderMarksPaidWithoutCallback 锁定「历史原生单仍可被到账核销，但没有回调」：
// 支付事实必须落定（钱到了不能记成无订单转账），同时不能复活已删除的原生 HMAC 回调。
func TestPushNativeOrderMarksPaidWithoutCallback(t *testing.T) {
	now := reissueTestNow
	pending := order.Order{
		ID: 9, OrderID: "20261130000009", PayID: "M20261130000009",
		Type: payment.Alipay, EpayType: "alipay",
		PriceCents: 1000, ReallyPriceCents: 321, PriceText: "10.00", ReallyPriceText: "3.21",
		State: order.StatusPending, NotifyURL: "https://merchant.test/notify",
		CreatedAt: now.Add(-time.Minute),
	}
	orders := &matchOrders{pending: &pending}
	service, outbox := newMatchService(t, orders, newEventsRepository{}, now,
		&scriptedTokens{tokens: []string{testToken(21)}})

	result, err := service.Push(context.Background(), pushInput(now, testMerchantKey))
	if err != nil {
		t.Fatalf("推送应成功，实际 err=%v", err)
	}
	if !result.Matched {
		t.Fatal("历史原生待支付订单仍应被到账匹配")
	}
	if len(orders.transitions) != 1 || orders.transitions[0].to != order.StatusPaid {
		t.Fatalf("应执行 Pending→Paid，实际 %+v", orders.transitions)
	}
	if len(outbox.messages) != 0 {
		t.Fatalf("原生协议已下线，不得再生成回调消息，实际 %d 条", len(outbox.messages))
	}
}
