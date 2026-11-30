package usecase

import (
	"context"
	"testing"

	"github.com/hulisang/vmqfox-backend/internal/domain/payment"
	"github.com/hulisang/vmqfox-backend/internal/domain/qrcode"
	"github.com/hulisang/vmqfox-backend/internal/port"
)

// genericQRCodeStore 记录落库值，用于断言「取消一码一金额」后写入的 price_cent。
type genericQRCodeStore struct {
	items  []qrcode.QRCode
	nextID int64
}

func (s *genericQRCodeStore) FindEnabledByAmount(context.Context, payment.Type, int64) (qrcode.QRCode, error) {
	return qrcode.QRCode{}, port.ErrNotFound
}

func (s *genericQRCodeStore) FindByID(context.Context, int64) (qrcode.QRCode, error) {
	return qrcode.QRCode{}, port.ErrNotFound
}

func (s *genericQRCodeStore) List(context.Context, port.QRCodeFilter) (port.QRCodePage, error) {
	return port.QRCodePage{Items: s.items, Total: int64(len(s.items))}, nil
}

func (s *genericQRCodeStore) Create(_ context.Context, value qrcode.QRCode) (qrcode.QRCode, error) {
	s.nextID++
	value.ID = s.nextID
	s.items = append(s.items, value)
	return value, nil
}

func (s *genericQRCodeStore) SetState(context.Context, int64, qrcode.State, qrcode.State) (bool, error) {
	return false, nil
}

func (s *genericQRCodeStore) Delete(context.Context, int64) (bool, error) { return false, nil }

var _ port.QRCodeRepository = (*genericQRCodeStore)(nil)

// TestQRCodeServiceCreateAlwaysStoresGenericAmount 锁定「同一渠道一张通用码」的落库口径：
// 创建接口不再接收金额，新建记录必须固定 price_cent=AnyAmountCents（0）。
// 若这里退化为按金额建码，选码只会找通用码，新建的码会静默失效。
func TestQRCodeServiceCreateAlwaysStoresGenericAmount(t *testing.T) {
	store := &genericQRCodeStore{}
	service, err := NewQRCodeService(QRCodeServiceDeps{QRCodes: store})
	if err != nil {
		t.Fatalf("构造二维码用例失败: %v", err)
	}

	created, err := service.Create(context.Background(), CreateQRCodeInput{
		Type:   payment.Alipay,
		PayURL: "https://qr.alipay.com/generic",
	})
	if err != nil {
		t.Fatalf("创建通用码应成功，实际 err=%v", err)
	}
	if created.PriceCents != qrcode.AnyAmountCents {
		t.Fatalf("新建收款码必须为通用码（0 分），实际 %d", created.PriceCents)
	}
	if len(store.items) != 1 || store.items[0].PriceCents != qrcode.AnyAmountCents {
		t.Fatalf("落库记录必须为通用码，实际 %+v", store.items)
	}

	if _, err := service.Create(context.Background(), CreateQRCodeInput{Type: payment.Alipay, PayURL: "  "}); err == nil {
		t.Fatal("空收款码必须拒绝")
	} else if code, _ := ErrorCodeOf(err); code != CodeInvalidArgument {
		t.Fatalf("空收款码应为 CodeInvalidArgument，实际 code=%v", code)
	}
}
