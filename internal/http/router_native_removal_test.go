package http

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/hulisang/vmqfox-backend/internal/auth"
	"github.com/hulisang/vmqfox-backend/internal/http/handler"
	"github.com/hulisang/vmqfox-backend/internal/http/middleware"
)

type nativeRemovalParser struct{}

func (nativeRemovalParser) ParseAuthorization(string) (auth.Identity, error) {
	return auth.Identity{Subject: "admin"}, nil
}

// TestNativeOrderCreateRouteRemoved 锁定 VMQ 原生建单入口已下线：
// 任何方法访问 /api/order/create 都必须是 404，而不是落到某个仍存在的处理器。
func TestNativeOrderCreateRouteRemoved(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := NewRouter(RouterDeps{
		Handlers:    handler.New(handler.Dependencies{}),
		TokenParser: nativeRemovalParser{},
		RuntimeMode: middleware.RuntimeWriter,
	})

	for _, method := range []string{http.MethodPost, http.MethodGet, http.MethodPut} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/api/order/create", nil)
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusNotFound {
			t.Errorf("%s /api/order/create 应返回 404，实际 %d（%s）",
				method, recorder.Code, recorder.Body.String())
		}
	}
}

// TestCashierReadRoutesStillRegistered 反证「删建单」没有误删收银台查询：
// EPay 的 payurl 仍依赖这三条公开令牌路由，未装配处理器时应是 501 而不是 404。
func TestCashierReadRoutesStillRegistered(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := NewRouter(RouterDeps{
		Handlers:    handler.New(handler.Dependencies{}),
		TokenParser: nativeRemovalParser{},
		RuntimeMode: middleware.RuntimeWriter,
	})

	token := "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	for _, path := range []string{
		"/api/order/get/" + token,
		"/api/order/check/" + token,
		"/api/order/return-url/" + token,
	} {
		recorder := httptest.NewRecorder()
		request := httptest.NewRequest(http.MethodGet, path, nil)
		engine.ServeHTTP(recorder, request)
		if recorder.Code == http.StatusNotFound {
			t.Errorf("收银台路由 %s 不应被删除", path)
		}
		// 未装配订单用例时处理器返回 503（服务不可用），与「路由不存在」的 404 可区分。
		if recorder.Code != http.StatusServiceUnavailable {
			t.Errorf("%s 未装配订单用例时应返回 503，实际 %d", path, recorder.Code)
		}
	}
}
