package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/usecase"
)

type settingsHandlerTestService struct {
	view    usecase.SettingsView
	updated usecase.UpdateSettingsInput
}

func (s *settingsHandlerTestService) Get(context.Context) (usecase.SettingsView, error) {
	return s.view, nil
}

func (s *settingsHandlerTestService) Update(_ context.Context, input usecase.UpdateSettingsInput) error {
	s.updated = input
	return nil
}

func (s *settingsHandlerTestService) UpdateMonitorState(context.Context, string) error { return nil }

func newSettingsTestEngine(service SettingsManager) *gin.Engine {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	engine.GET("/api/config/settings", getSettingsHandler(service))
	engine.POST("/api/config/settings", updateSettingsHandler(service))
	return engine
}

// TestSettingsResponseDropsLegacyNativeFields 锁定 V3.8 的设置契约：
// 原生协议下线后，notifyUrl / returnUrl / payQf 不再出现在 GET 响应里，
// 即使数据库里仍残留这些行（Values 里有值）也不能回显。
func TestSettingsResponseDropsLegacyNativeFields(t *testing.T) {
	service := &settingsHandlerTestService{
		view: usecase.SettingsView{
			Username: "admin",
			Values: map[string]string{
				setting.MerchantKey:      "comm-key",
				setting.CloseMinutesKey:  "5",
				setting.WechatPayURLKey:  "wxp://pay",
				setting.AlipayPayURLKey:  "https://qr.alipay.com/pay",
				setting.AlipayAccountKey: "pay@example.com",
				// 运行参数：平铺回显。
				setting.RateLoginLimitKey:     "5",
				setting.RateLoginWindowKey:    "30s",
				setting.NotifyPollIntervalKey: "3s",
				setting.HistoryRetentionKey:   "0s",
				// 历史残留键：不得回显。
				"notifyUrl": "https://legacy.example/notify",
				"returnUrl": "https://legacy.example/return",
				"payQf":     "2",
			},
		},
	}
	engine := newSettingsTestEngine(service)

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/api/config/settings", nil)
	engine.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("GET settings 应返回 200，实际 %d", recorder.Code)
	}

	var envelope struct {
		Code int            `json:"code"`
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &envelope); err != nil {
		t.Fatalf("解析设置响应失败: %v", err)
	}
	for _, removed := range []string{"notifyUrl", "returnUrl", "payQf", "pay_qf"} {
		if _, exists := envelope.Data[removed]; exists {
			t.Errorf("设置响应不应再返回 %q，实际 %v", removed, envelope.Data)
		}
	}
	for _, required := range []string{"user", "key", "close", "wxpay", "zfbpay", "alipayAccount", "jkstate",
		setting.RateLoginLimitKey, setting.RateLoginWindowKey, setting.NotifyPollIntervalKey, setting.HistoryRetentionKey} {
		if _, exists := envelope.Data[required]; !exists {
			t.Errorf("设置响应缺少 %q，实际 %v", required, envelope.Data)
		}
	}
}

// TestUpdateSettingsIgnoresLegacyNativeFields 锁定 POST 兼容性：
// 旧配置页/脚本仍带 notifyUrl、returnUrl、payQf 时不能报 400，
// 但新字段必须正常入库。
func TestUpdateSettingsIgnoresLegacyNativeFields(t *testing.T) {
	service := &settingsHandlerTestService{}
	engine := newSettingsTestEngine(service)

	body := `{"user":"admin","pass":"","key":"new-key","close":"5",` +
		`"wxpay":"wxp://new","zfbpay":"https://qr.alipay.com/new","alipayAccount":"pay@example.com",` +
		`"rateLoginLimit":"5","rateLoginWindow":"30s","notifyPollInterval":"3s",` +
		`"notifyUrl":"https://legacy.example/notify","returnUrl":"https://legacy.example/return","payQf":"1"}`
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/config/settings", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	engine.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("POST settings 应返回 200，实际 %d（%s）", recorder.Code, recorder.Body.String())
	}
	if service.updated.MerchantKey != "new-key" || service.updated.WechatPayURL != "wxp://new" ||
		service.updated.AlipayPayURL != "https://qr.alipay.com/new" ||
		service.updated.AlipayAccount != "pay@example.com" {
		t.Fatalf("新字段未正确透传: %+v", service.updated)
	}
	if service.updated.Tunables[setting.RateLoginLimitKey] != "5" ||
		service.updated.Tunables[setting.RateLoginWindowKey] != "30s" ||
		service.updated.Tunables[setting.NotifyPollIntervalKey] != "3s" {
		t.Fatalf("运行参数未正确透传: %+v", service.updated.Tunables)
	}
}
