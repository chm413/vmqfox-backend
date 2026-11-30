package payment

import (
	"crypto/md5" // #nosec G501 -- 仅用于识别旧版 MD5 签名，不参与任何放行判断
	"encoding/hex"
)

// 本文件保留已废弃的 v1 算法（MD5 且把密钥拼入明文）。它只用于识别尚未升级的旧挂机端，
// 以便返回可操作的升级提示；任何校验路径都不得凭 v1 结果放行请求。

func LegacyHeartbeatSign(timestamp, key string) string {
	return md5Hex(timestamp + key)
}

func LegacyPushSign(paymentType, price, timestamp, key string) string {
	return md5Hex(paymentType + price + timestamp + key)
}

func md5Hex(value string) string {
	sum := md5.Sum([]byte(value)) // #nosec G401 -- 同上，仅用于识别旧版签名
	return hex.EncodeToString(sum[:])
}
