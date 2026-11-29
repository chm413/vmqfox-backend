package payment

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
)

// SignVersion2 是挂机端与网关之间唯一被接受的签名版本：
// HMAC-SHA-256，密钥作为 HMAC 密钥而不拼入明文。
//
// VMQ 原生下单协议已下线，本包只保留挂机端心跳/到账推送的签名原语。
const SignVersion2 = "2"

type Type int8

const (
	Wechat Type = 1
	Alipay Type = 2
)

func (t Type) Valid() bool {
	return t == Wechat || t == Alipay
}

func HeartbeatSignV2(timestamp, key string) string {
	return hmacHex(key, "t="+timestamp)
}

func PushSignV2(paymentType, price, timestamp, key string) string {
	return hmacHex(key,
		"type="+paymentType+
			"&price="+price+
			"&t="+timestamp)
}

// SignEqual 以常量时间比较签名，避免比较耗时泄露正确前缀。
func SignEqual(actual, expected string) bool {
	return len(actual) == len(expected) &&
		subtle.ConstantTimeCompare([]byte(actual), []byte(expected)) == 1
}

func hmacHex(key, canonical string) string {
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write([]byte(canonical))
	return hex.EncodeToString(mac.Sum(nil))
}
