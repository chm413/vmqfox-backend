package payment

import (
	"net/url"
	"strings"
	"testing"
)

// TestAlipayTransferSchemeBuildsDeepLink 锁定转账场景的必需参数：
// appId=09999988、actionType=toAccount、goBack=NO、userId/amount/memo 均预填。
func TestAlipayTransferSchemeBuildsDeepLink(t *testing.T) {
	got := AlipayTransferScheme("2088123456789012", "12.34", "订单A001")
	if got == "" {
		t.Fatal("配置齐全时应生成链接")
	}
	if !strings.HasPrefix(got, "alipays://platformapi/startapp?") {
		t.Fatalf("scheme 前缀不符: %q", got)
	}
	query, err := url.Parse(got)
	if err != nil {
		t.Fatalf("链接无法解析: %v", err)
	}
	values := query.Query()
	want := map[string]string{
		"appId":      "09999988",
		"actionType": "toAccount",
		"goBack":     "NO",
		"userId":     "2088123456789012",
		"amount":     "12.34",
		"memo":       "订单A001",
	}
	for key, expected := range want {
		if actual := values.Get(key); actual != expected {
			t.Fatalf("参数 %s 期望 %q，实际 %q", key, expected, actual)
		}
	}
	if values.Has("account") {
		t.Fatalf("新协议不得再携带 account 参数: %q", got)
	}
}

// TestAlipayTransferSchemeTrimsInput 锁定首尾空格被清除，避免生成带空白的 UID/备注。
func TestAlipayTransferSchemeTrimsInput(t *testing.T) {
	got := AlipayTransferScheme("  2088123456789012  ", " 0.01 ", "  O-1  ")
	query, err := url.Parse(got)
	if err != nil {
		t.Fatalf("链接无法解析: %v", err)
	}
	values := query.Query()
	if values.Get("userId") != "2088123456789012" || values.Get("amount") != "0.01" || values.Get("memo") != "O-1" {
		t.Fatalf("空格未清除: userId=%q amount=%q memo=%q", values.Get("userId"), values.Get("amount"), values.Get("memo"))
	}
}

// TestAlipayTransferSchemeEncodesMemo 锁定中文/特殊字符备注会被 URL 编码。
func TestAlipayTransferSchemeEncodesMemo(t *testing.T) {
	got := AlipayTransferScheme("2088123456789012", "1.00", "订单 A&1")
	if strings.Contains(got, "订单 A&1") {
		t.Fatalf("memo 应被百分号编码，实际 %q", got)
	}
	query, err := url.Parse(got)
	if err != nil {
		t.Fatalf("链接无法解析: %v", err)
	}
	if memo := query.Query().Get("memo"); memo != "订单 A&1" {
		t.Fatalf("解析后备注应为原文，实际 %q", memo)
	}
}

// TestAlipayTransferSchemeRejectsNonUserID 锁定手机号/邮箱不能当 userId：
// 旧版 account 协议已废弃，传入非 2088 值必须回空串让收银台退回扫码。
func TestAlipayTransferSchemeRejectsNonUserID(t *testing.T) {
	for _, value := range []string{"13800138000", "pay@example.com", "2088abc", "2087", ""} {
		if got := AlipayTransferScheme(value, "1.00", "memo"); got != "" {
			t.Fatalf("非 UID 输入 %q 不应生成链接，实际 %q", value, got)
		}
	}
}

// TestAlipayTransferSchemeEmptyMemo 锁定备注为空时不输出空 memo 参数。
func TestAlipayTransferSchemeEmptyMemo(t *testing.T) {
	got := AlipayTransferScheme("2088123456789012", "1.00", "   ")
	query, err := url.Parse(got)
	if err != nil {
		t.Fatalf("链接无法解析: %v", err)
	}
	if query.Query().Has("memo") {
		t.Fatalf("空备注不应写入 memo 参数: %q", got)
	}
}

// TestAlipayTransferSchemeEmptyInputs 锁定缺配置时返回空串，调用方据此退回扫码。
func TestAlipayTransferSchemeEmptyInputs(t *testing.T) {
	for _, tc := range []struct{ name, userID, amount string }{
		{"UID 为空", "", "12.34"},
		{"金额为空", "2088123456789012", ""},
		{"UID 为空白", "   ", "12.34"},
		{"两者皆空", "", ""},
	} {
		if got := AlipayTransferScheme(tc.userID, tc.amount, "memo"); got != "" {
			t.Fatalf("%s：应为空串，实际 %q", tc.name, got)
		}
	}
}
