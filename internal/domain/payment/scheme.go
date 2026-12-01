package payment

import (
	"net/url"
	"regexp"
	"strings"
)

// alipayTransferAppID 是支付宝「转账」应用在 scheme 中的 appId。
// 打开后进入转账确认单界面，收款人（userId）、金额与备注均已预填，用户只需确认。
//
// 注意：这不是支付宝开放平台的标准支付 API，而是客户端内部页面的调用方式；
// 参数集合可能随支付宝版本变化。所有参数都来自后台配置或本系统订单号，
// 不拼接用户可控文本，避免把 scheme 当作开放重定向/注入入口。
const alipayTransferAppID = "09999988"

// alipayUserIDPattern 约束支付宝 UID：2088 开头 + 至少一位数字。
// 手机号/邮箱不是 userId，不能用于该 scheme；后台保存时也会做同样校验。
var alipayUserIDPattern = regexp.MustCompile(`^2088\d+$`)

// IsValidAlipayUserID 判断字符串是否为可用的支付宝 UID。
func IsValidAlipayUserID(value string) bool {
	return alipayUserIDPattern.MatchString(strings.TrimSpace(value))
}

// AlipayTransferScheme 生成支付宝「转账到账户」的深度链接。
//
// userID 为收款人支付宝 UID（2088 开头），amount 为两位小数元金额，
// memo 为转账备注（通常传本系统交易号，便于对账）。userID 或金额为空、
// userID 不是 2088 格式时返回空串，调用方应退回二维码扫码，不能生成半成品链接。
//
// 参数顺序与支付宝客户端示例一致：appId/actionType/goBack/amount/userId/memo；
// url.Values 会按字母序编码，服务端解析不受顺序影响。
func AlipayTransferScheme(userID, amount, memo string) string {
	userID = strings.TrimSpace(userID)
	amount = strings.TrimSpace(amount)
	memo = strings.TrimSpace(memo)
	if !IsValidAlipayUserID(userID) || amount == "" {
		return ""
	}
	query := url.Values{}
	query.Set("appId", alipayTransferAppID)
	query.Set("actionType", "toAccount")
	query.Set("goBack", "NO")
	query.Set("amount", amount)
	query.Set("userId", userID)
	if memo != "" {
		query.Set("memo", memo)
	}
	return "alipays://platformapi/startapp?" + query.Encode()
}
