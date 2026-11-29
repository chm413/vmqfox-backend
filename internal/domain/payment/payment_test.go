package payment

import "testing"

// 黄金向量由 OpenSSL 独立计算，安卓挂机端必须复现同一组结果，
// 任何一端改动导致向量不一致即为协议破坏。
//
// VMQ 原生下单/回调已下线，这里只保留挂机端心跳与到账推送的向量。
const (
	vectorKey       = "testkey123456"
	vectorType      = "1"
	vectorPrice     = "1.00"
	vectorTimestamp = "1773500000000"
)

func TestSignV2GoldenVectors(t *testing.T) {
	cases := []struct {
		name   string
		actual string
		want   string
	}{
		{
			name:   "heartbeat",
			actual: HeartbeatSignV2(vectorTimestamp, vectorKey),
			want:   "71ec70d2383ec10bdb2fe39f42f60721a1808fa31884deebc9b8c88b5b527bbe",
		},
		{
			name:   "push",
			actual: PushSignV2(vectorType, vectorPrice, vectorTimestamp, vectorKey),
			want:   "61174e2503aec9c2ffe8430ba322d03b8e3c5f46c3d08f29e69ee35d0b34a51e",
		},
	}

	for _, item := range cases {
		if item.actual != item.want {
			t.Errorf("%s 签名向量不一致\n实际: %s\n期望: %s", item.name, item.actual, item.want)
		}
	}
}

func TestSignEqual(t *testing.T) {
	sign := HeartbeatSignV2(vectorTimestamp, vectorKey)
	if !SignEqual(sign, sign) {
		t.Fatal("相同签名应判定相等")
	}
	if SignEqual(sign, sign[:len(sign)-1]) {
		t.Fatal("长度不同的签名不应判定相等")
	}
	if SignEqual(sign, "") {
		t.Fatal("空签名不应判定相等")
	}
}
