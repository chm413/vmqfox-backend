package http

import (
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hulisang/vmqfox-backend/internal/compat/php"
	"github.com/hulisang/vmqfox-backend/internal/config"
	"github.com/hulisang/vmqfox-backend/internal/http/handler"
	"github.com/hulisang/vmqfox-backend/internal/http/middleware"
	"github.com/hulisang/vmqfox-backend/internal/http/static"
)

type RouterDeps struct {
	Router      *gin.Engine
	Handlers    handler.Handlers
	TokenParser middleware.TokenParser
	Origin      string
	RuntimeMode middleware.RuntimeMode
	RateLimit   config.RateLimitConfig
	// RateRules 提供后台可热更新的限流额度；为 nil 时回落到 RateLimit 里的静态值。
	RateRules func() config.RateLimitRules
	Logger    *log.Logger
}

// NewRouter 只登记已确认的路径；未实现业务路径返回明确协议错误，不伪造成功。
func NewRouter(deps RouterDeps) *gin.Engine {
	r := deps.Router
	if r == nil {
		r = gin.New()
	}
	if deps.Logger == nil {
		deps.Logger = log.Default()
	}
	if deps.RateLimit.Login.Limit < 1 {
		defaults := config.DefaultRateLimitConfig()
		defaults.TrustedCIDRs = deps.RateLimit.TrustedCIDRs
		defaults.TrustedIPs = deps.RateLimit.TrustedIPs
		deps.RateLimit = defaults
	}

	// Gin 默认信任所有代理；这里显式收敛为同一份白名单，避免未来使用 c.ClientIP 时信任伪造转发头。
	trustedProxies := make([]string, 0, len(deps.RateLimit.TrustedCIDRs)+len(deps.RateLimit.TrustedIPs))
	for _, trustedIP := range deps.RateLimit.TrustedIPs {
		if trustedIP != nil {
			trustedProxies = append(trustedProxies, trustedIP.String())
		}
	}
	for _, trustedCIDR := range deps.RateLimit.TrustedCIDRs {
		if trustedCIDR != nil {
			trustedProxies = append(trustedProxies, trustedCIDR.String())
		}
	}
	if err := r.SetTrustedProxies(trustedProxies); err != nil {
		deps.Logger.Printf("可信代理配置无效，已禁用转发头解析: %v", err)
		_ = r.SetTrustedProxies(nil)
	}
	clientIPResolver := middleware.NewClientIPResolver(deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs)

	r.Use(
		middleware.RequestMetadata(),
		middleware.SecurityHeaders(clientIPResolver),
		middleware.Recovery(deps.Logger),
		middleware.AccessLog(deps.Logger, clientIPResolver),
		middleware.CORS(deps.Origin),
	)

	h := deps.Handlers
	if h.Health == nil {
		h.Health = handler.New(handler.Dependencies{TokenParser: deps.TokenParser}).Health
	}
	if h.Ready == nil {
		h.Ready = handler.New(handler.Dependencies{TokenParser: deps.TokenParser}).Ready
	}
	if h.Root == nil {
		h.Root = handler.New(handler.Dependencies{TokenParser: deps.TokenParser}).Root
	}
	if h.APIError == nil {
		h.APIError = handler.Unimplemented()
	}
	if h.Login == nil {
		h.Login = h.APIError
	}
	if h.Logout == nil {
		h.Logout = h.APIError
	}
	if h.GetSettings == nil {
		h.GetSettings = h.APIError
	}
	if h.GetMonitor == nil {
		h.GetMonitor = h.APIError
	}
	if h.UpdateSettings == nil {
		h.UpdateSettings = h.APIError
	}
	if h.SystemConfig == nil {
		h.SystemConfig = h.APIError
	}
	if h.Orders.GetAPI == nil {
		h.Orders.GetAPI = h.APIError
	}
	if h.Orders.ListAPI == nil {
		h.Orders.ListAPI = h.APIError
	}
	if h.Orders.StatisticsAPI == nil {
		h.Orders.StatisticsAPI = h.APIError
	}
	if h.Orders.DetailAPI == nil {
		h.Orders.DetailAPI = h.APIError
	}
	if h.Orders.CheckAPI == nil {
		h.Orders.CheckAPI = h.APIError
	}
	if h.Orders.ReturnURLAPI == nil {
		h.Orders.ReturnURLAPI = h.APIError
	}
	if h.Orders.CloseAPI == nil {
		h.Orders.CloseAPI = h.APIError
	}
	if h.Monitor.HeartbeatAPI == nil {
		h.Monitor.HeartbeatAPI = h.APIError
	}
	if h.Monitor.PushAPI == nil {
		h.Monitor.PushAPI = h.APIError
	}
	if h.QRCodes.GenerateAPI == nil {
		h.QRCodes.GenerateAPI = h.APIError
	}
	if h.QRCodes.ParseAPI == nil {
		h.QRCodes.ParseAPI = h.APIError
	}
	if h.QRCodes.ListAPI == nil {
		h.QRCodes.ListAPI = h.APIError
	}
	if h.QRCodes.ListWechatAPI == nil {
		h.QRCodes.ListWechatAPI = h.APIError
	}
	if h.QRCodes.ListAlipayAPI == nil {
		h.QRCodes.ListAlipayAPI = h.APIError
	}
	if h.QRCodes.CreateAPI == nil {
		h.QRCodes.CreateAPI = h.APIError
	}
	if h.QRCodes.CreateWechatAPI == nil {
		h.QRCodes.CreateWechatAPI = h.APIError
	}
	if h.QRCodes.CreateAlipayAPI == nil {
		h.QRCodes.CreateAlipayAPI = h.APIError
	}
	if h.QRCodes.SetStateAPI == nil {
		h.QRCodes.SetStateAPI = h.APIError
	}
	if h.QRCodes.DeleteAPI == nil {
		h.QRCodes.DeleteAPI = h.APIError
	}
	if h.QRCodes.DeleteWechatAPI == nil {
		h.QRCodes.DeleteWechatAPI = h.APIError
	}
	if h.QRCodes.DeleteAlipayAPI == nil {
		h.QRCodes.DeleteAlipayAPI = h.APIError
	}
	if h.Merchant.ListAPI == nil {
		h.Merchant.ListAPI = h.APIError
	}
	if h.Merchant.CreateAPI == nil {
		h.Merchant.CreateAPI = h.APIError
	}
	if h.Merchant.UpdateAPI == nil {
		h.Merchant.UpdateAPI = h.APIError
	}
	if h.Merchant.RotateKeyAPI == nil {
		h.Merchant.RotateKeyAPI = h.APIError
	}
	if h.Merchant.PublicKeyAPI == nil {
		h.Merchant.PublicKeyAPI = h.APIError
	}
	if h.Merchant.EnableProtocolAPI == nil {
		h.Merchant.EnableProtocolAPI = h.APIError
	}

	r.GET("/health", h.Health)
	r.GET("/ready", h.Ready)
	registerStatic(r, h, deps)

	registerAPI(r, h, deps)
	registerMonitor(r, h, deps)
	return r
}

// registerStatic 托管嵌入的前端资源。
// 未执行前端构建时不伪造页面：根路径退回到 API 状态响应，由部署检查发现资源缺失。
func registerStatic(r *gin.Engine, h handler.Handlers, deps RouterDeps) {
	assetsFS, err := static.AssetsFileSystem()
	if err != nil {
		if deps.Logger != nil {
			deps.Logger.Printf("静态前端资源未嵌入，根路径仅返回 API 状态: %v", err)
		}
		r.GET("/", h.Root)
		return
	}

	// 资源文件名带内容哈希，可长期缓存；HTML 必须每次回源校验，避免旧页面壳加载新资源。
	fileServer := http.StripPrefix("/assets", http.FileServer(assetsFS))
	serveAsset := func(c *gin.Context) {
		// 拒绝目录列举，只允许具体文件
		if strings.HasSuffix(c.Request.URL.Path, "/") {
			c.Status(http.StatusNotFound)
			return
		}
		c.Header("Cache-Control", "public, max-age=31536000, immutable")
		fileServer.ServeHTTP(c.Writer, c.Request)
	}
	r.GET("/assets/*filepath", serveAsset)
	r.HEAD("/assets/*filepath", serveAsset)

	serveIndex := func(c *gin.Context) {
		indexHTML, err := static.ReadIndexHTML()
		if err != nil {
			if deps.Logger != nil {
				deps.Logger.Printf("读取嵌入的 index.html 失败: %v", err)
			}
			c.JSON(http.StatusServiceUnavailable, php.NewEnvelope(503, "前端资源不可用", nil))
			return
		}
		c.Header("Cache-Control", "no-cache")
		c.Data(http.StatusOK, "text/html; charset=utf-8", indexHTML)
	}

	// 前端使用 hash 路由，所有页面共用同一份 index.html。
	r.GET("/", serveIndex)
	r.GET("/index.html", serveIndex)
}

// resolveRateRules 返回限流额度提供器：后台可热更新时用动态快照，否则回落到静态配置。
func resolveRateRules(deps RouterDeps) func() config.RateLimitRules {
	if deps.RateRules != nil {
		return deps.RateRules
	}
	staticRules := deps.RateLimit.Rules()
	return func() config.RateLimitRules { return staticRules }
}

func registerAPI(r *gin.Engine, h handler.Handlers, deps RouterDeps) {
	rateRules := resolveRateRules(deps)
	api := r.Group("/api")

	api.POST("/auth/login", middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().Login }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs), h.Login)
	api.POST("/auth/logout", middleware.TokenAuth(deps.TokenParser), h.Logout)

	// 管理读写接口统一使用新 Token；只读模式只允许其中的读请求。
	management := api.Group("", middleware.TokenAuth(deps.TokenParser), middleware.WriteGuard(deps.RuntimeMode))
	management.GET("/config/settings", h.GetSettings)
	management.POST("/config/settings", h.UpdateSettings)
	management.GET("/config/monitor", h.GetMonitor)
	management.GET("/config/get", h.SystemConfig)
	management.GET("/config/status", h.Orders.StatisticsAPI)
	management.GET("/order/list", h.Orders.ListAPI)
	management.GET("/order/detail/:id", h.Orders.DetailAPI)
	management.POST("/qrcode/parse", h.QRCodes.ParseAPI)
	management.GET("/qrcode/list", h.QRCodes.ListAPI)
	management.GET("/qrcode/wechat", h.QRCodes.ListWechatAPI)
	management.GET("/qrcode/alipay", h.QRCodes.ListAlipayAPI)
	management.POST("/qrcode/add", h.QRCodes.CreateAPI)
	management.POST("/qrcode/wechat", h.QRCodes.CreateWechatAPI)
	management.POST("/qrcode/alipay", h.QRCodes.CreateAlipayAPI)
	management.POST("/qrcode/bind/:id", h.QRCodes.SetStateAPI)
	management.DELETE("/qrcode/wechat/:id", h.QRCodes.DeleteWechatAPI)
	management.DELETE("/qrcode/alipay/:id", h.QRCodes.DeleteAlipayAPI)
	management.DELETE("/qrcode/:id", h.QRCodes.DeleteAPI)
	management.GET("/user/info", h.UserInfo)
	management.GET("/user/list", h.UserList)
	management.GET("/menu", h.Menu)
	management.DELETE("/order/:id", h.Orders.DeleteAPI)
	management.DELETE("/order/last", h.Orders.DeleteLastAPI)
	management.POST("/order/expired", h.Orders.ExpiredAPI)
	management.DELETE("/order/expired", h.Orders.DeleteExpiredAPI)
	management.POST("/order/reissue/:id", h.Orders.ReissueAPI)
	management.POST("/config/save", h.UpdateSettings)
	management.POST("/config/monitor", h.UpdateMonitor)

	// EPay 多商户：商户由运营者在管理端手工创建，不开放自助注册。
	// 密钥明文只在创建/轮换的响应里出现一次，列表与更新接口一律不返回。
	management.GET("/merchant/list", h.Merchant.ListAPI)
	management.POST("/merchant/create", h.Merchant.CreateAPI)
	management.POST("/merchant/update/:id", h.Merchant.UpdateAPI)
	management.POST("/merchant/key/rotate/:id", h.Merchant.RotateKeyAPI)
	management.GET("/merchant/key/public/:id", h.Merchant.PublicKeyAPI)
	// 追加开通另一个协议：不换 pid，避免接入方对账主键改变。
	management.POST("/merchant/protocol/:id", h.Merchant.EnableProtocolAPI)

	// 公开支付端点只接受高熵 token；内部 order_id 仅保留在已鉴权管理端路由中。
	// VMQ 原生建单（/order/create）已下线：下单只走 EPay 三入口，收银台仅提供查询。
	public := api.Group("")
	public.GET("/order/get/:id",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicRead }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		middleware.NewTokenRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicToken }),
		h.Orders.GetAPI,
	)
	public.GET("/order/check/:id",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicRead }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		middleware.NewTokenRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicToken }),
		h.Orders.CheckAPI,
	)
	public.GET("/order/return-url/:id",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicRead }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		middleware.NewTokenRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicToken }),
		h.Orders.ReturnURLAPI,
	)
	public.GET("/qrcode/generate",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().QRCode }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		h.QRCodes.GenerateAPI,
	)
	management.POST("/order/close/:id", h.Orders.CloseAPI)

	// EPay V1 兼容入口：站点上只填网关地址 + pid + key 即可接入，
	// 因此路径必须是根级的 submit.php / mapi.php / api.php，不能挂在 /api 下。
	// 未装配 EPay 用例时（例如只跑原生渠道的部署）不注册，避免出现空指针入口。
	if h.EPayV1 != nil {
		epayCreateLimit := middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().Create }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs)
		writeGuard := middleware.WriteGuardAlways(deps.RuntimeMode)
		r.Any("/submit.php", epayCreateLimit, writeGuard, h.EPayV1.Submit)
		r.POST("/mapi.php", epayCreateLimit, writeGuard, h.EPayV1.MAPI)
		r.Any("/api.php",
			middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().PublicRead }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
			h.EPayV1.API,
		)
	}

}

func registerMonitor(r *gin.Engine, h handler.Handlers, deps RouterDeps) {
	rateRules := resolveRateRules(deps)
	group := r.Group("/api/monitor", middleware.WriteGuardAlways(deps.RuntimeMode))
	group.Any("/heart",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().MonitorHeart }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		h.Monitor.HeartbeatAPI,
	)
	group.Any("/push",
		middleware.NewIPRateLimitProvider(func() config.RateLimitRule { return rateRules().MonitorPush }, deps.RateLimit.TrustedCIDRs, deps.RateLimit.TrustedIPs),
		h.Monitor.PushAPI,
	)
}
