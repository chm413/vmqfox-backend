package usecase

import (
	"context"
	"testing"

	"github.com/hulisang/vmqfox-backend/internal/domain/payment"
	"github.com/hulisang/vmqfox-backend/internal/domain/qrcode"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
)

// TestResolvePayURLPriority 锁定选码顺序：通用码 → 系统设置兜底码 → 报错。
//
// 已取消「一码一金额」：即使码库里存在精确金额码，也只认通用码（price_cent=0），
// 否则同渠道不同订单会扫到不同码，与「全部走同一二维码」的产品口径冲突。
func TestResolvePayURLPriority(t *testing.T) {
	const amount int64 = 1001
	fixedAlipay := qrcode.QRCode{PayURL: "https://qr.alipay.com/fixed", PriceCents: amount, Type: payment.Alipay}
	genericAlipay := qrcode.QRCode{PayURL: "https://qr.alipay.com/generic", PriceCents: qrcode.AnyAmountCents, Type: payment.Alipay}

	cases := []struct {
		name        string
		codes       map[payment.Type]map[int64]qrcode.QRCode
		settings    map[string]string
		typ         payment.Type
		wantURL     string
		wantAuto    bool
		wantCode    ErrorCode
	}{
		{
			name:    "只有精确金额码时不再使用",
			codes:   map[payment.Type]map[int64]qrcode.QRCode{payment.Alipay: {amount: fixedAlipay}},
			typ:     payment.Alipay,
			wantCode: CodeConfiguration,
		},
		{
			name: "精确码与通用码并存时使用通用码",
			codes: map[payment.Type]map[int64]qrcode.QRCode{payment.Alipay: {
				amount:                fixedAlipay,
				qrcode.AnyAmountCents: genericAlipay,
			}},
			settings: map[string]string{setting.AlipayPayURLKey: "https://pay.test/alipay"},
			typ:      payment.Alipay,
			wantURL:  genericAlipay.PayURL,
			wantAuto: true,
		},
		{
			name:     "仅有通用码时命中通用码",
			codes:    map[payment.Type]map[int64]qrcode.QRCode{payment.Alipay: {qrcode.AnyAmountCents: genericAlipay}},
			settings: map[string]string{setting.AlipayPayURLKey: "https://pay.test/alipay"},
			typ:      payment.Alipay,
			wantURL:  genericAlipay.PayURL,
			wantAuto: true,
		},
		{
			name:     "通用码不跨支付类型",
			codes:    map[payment.Type]map[int64]qrcode.QRCode{payment.Alipay: {qrcode.AnyAmountCents: genericAlipay}},
			settings: map[string]string{setting.WechatPayURLKey: "wxp://fallback"},
			typ:      payment.Wechat,
			wantURL:  "wxp://fallback",
			wantAuto: true,
		},
		{
			name:     "码库为空时回退系统设置",
			settings: map[string]string{setting.AlipayPayURLKey: "https://pay.test/alipay"},
			typ:      payment.Alipay,
			wantURL:  "https://pay.test/alipay",
			wantAuto: true,
		},
		{
			name:     "全部缺失时返回配置错误",
			typ:      payment.Alipay,
			wantCode: CodeConfiguration,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			service := &OrderService{qrcodes: amountQRCodes{codes: tc.codes}}
			settings := tc.settings
			if settings == nil {
				settings = map[string]string{}
			}

			payURL, isAuto, err := service.resolvePayURL(context.Background(), tc.typ, settings)
			if tc.wantCode != "" {
				code, ok := ErrorCodeOf(err)
				if !ok || code != tc.wantCode {
					t.Fatalf("期望错误码 %v，实际 err=%v", tc.wantCode, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("选码应成功，实际 err=%v", err)
			}
			if payURL != tc.wantURL || isAuto != tc.wantAuto {
				t.Fatalf("期望 (%q, isAuto=%v)，实际 (%q, isAuto=%v)", tc.wantURL, tc.wantAuto, payURL, isAuto)
			}
		})
	}
}
