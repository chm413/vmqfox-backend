package handler

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/hulisang/vmqfox-backend/internal/compat/php"
	"github.com/hulisang/vmqfox-backend/internal/domain/setting"
	"github.com/hulisang/vmqfox-backend/internal/usecase"
)

type SettingsManager interface {
	Get(ctx context.Context) (usecase.SettingsView, error)
	Update(ctx context.Context, input usecase.UpdateSettingsInput) error
	UpdateMonitorState(ctx context.Context, state string) error
}

type updateSettingsRequest struct {
	User   string `json:"user" form:"user"`
	Pass   string `json:"pass" form:"pass"`
	Key    string `json:"key" form:"key"`
	Close  string `json:"close" form:"close"`
	Wxpay  string `json:"wxpay" form:"wxpay"`
	Zfbpay string `json:"zfbpay" form:"zfbpay"`
	// AlipayUserID 是收款人支付宝 UID（2088 开头），用于生成转账深度链接。
	AlipayUserID string `json:"alipayUserId" form:"alipayUserId"`
	// AlipayAccount 是旧版字段别名，仅用于兼容尚未升级的前端；服务端会按 UID 校验。
	AlipayAccount string `json:"alipayAccount" form:"alipayAccount"`
}

func getSettingsHandler(service SettingsManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service == nil {
			c.JSON(http.StatusServiceUnavailable, php.NewEnvelope(503, "设置服务不可用", nil))
			return
		}
		result, err := service.Get(c.Request.Context())
		if err != nil {
			writeSettingsError(c, err)
			return
		}

		values := result.Values
		data := gin.H{
			"user":         result.Username,
			"pass":         "",
			"key":          values[setting.MerchantKey],
			"lastheart":    values[setting.LastHeartKey],
			"lastpay":      values[setting.LastPayKey],
			"jkstate":      values[setting.MonitorStateKey],
			"close":        values[setting.CloseMinutesKey],
			"wxpay":        values[setting.WechatPayURLKey],
			"zfbpay":       values[setting.AlipayPayURLKey],
			"alipayUserId": values[setting.AlipayUserIDKey],
			// 旧前端兼容：字段名保留，值现在是 2088 UID（旧手机号/邮箱配置不会返回）。
			"alipayAccount": values[setting.AlipayUserIDKey],
		}
		// 运行参数平铺返回，前端按同一份 key 渲染「运行参数」表单。
		for _, key := range setting.TunableKeys() {
			data[key] = values[key]
		}
		c.JSON(http.StatusOK, php.NewEnvelope(200, "成功", data))
	}
}

func getMonitorSettingsHandler(service SettingsManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service == nil {
			c.JSON(http.StatusServiceUnavailable, php.NewEnvelope(503, "设置服务不可用", nil))
			return
		}
		result, err := service.Get(c.Request.Context())
		if err != nil {
			writeSettingsError(c, err)
			return
		}
		c.JSON(http.StatusOK, php.NewEnvelope(200, "成功", gin.H{
			"jkstate":   result.Values[setting.MonitorStateKey],
			"lastheart": result.Values[setting.LastHeartKey],
			"lastpay":   result.Values[setting.LastPayKey],
		}))
	}
}

func updateSettingsHandler(service SettingsManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service == nil {
			c.JSON(http.StatusServiceUnavailable, php.NewEnvelope(503, "设置服务不可用", nil))
			return
		}
		params, err := scalarRequestParams(c)
		if err != nil {
			c.JSON(http.StatusOK, php.NewEnvelope(400, "设置参数无效", nil))
			return
		}
		tunables := make(map[string]string, len(setting.TunableKeys()))
		for _, key := range setting.TunableKeys() {
			if value, exists := params[key]; exists {
				tunables[key] = value
			}
		}
		alipayUserID := params["alipayUserId"]
		if strings.TrimSpace(alipayUserID) == "" {
			// 兼容旧前端：老字段名 alipayAccount，但语义已要求 2088 UID。
			alipayUserID = params["alipayAccount"]
		}
		if err := service.Update(c.Request.Context(), usecase.UpdateSettingsInput{
			Username:     params["user"],
			Password:     params["pass"],
			MerchantKey:  params["key"],
			CloseMinutes: params["close"],
			WechatPayURL: params["wxpay"],
			AlipayPayURL: params["zfbpay"],
			AlipayUserID: alipayUserID,
			Tunables:     tunables,
		}); err != nil {
			writeSettingsError(c, err)
			return
		}
		c.JSON(http.StatusOK, php.NewEnvelope(200, "保存成功", nil))
	}
}

func writeSettingsError(c *gin.Context, err error) {
	var appError *usecase.Error
	if !errors.As(err, &appError) {
		c.JSON(http.StatusOK, php.NewEnvelope(500, "设置服务异常", nil))
		return
	}
	switch appError.Code {
	case usecase.CodeInvalidArgument:
		c.JSON(http.StatusOK, php.NewEnvelope(400, appError.Message, nil))
	case usecase.CodeConfiguration:
		c.JSON(http.StatusOK, php.NewEnvelope(503, appError.Message, nil))
	default:
		c.JSON(http.StatusOK, php.NewEnvelope(500, "设置服务异常", nil))
	}
}

func updateMonitorSettingsHandler(service SettingsManager) gin.HandlerFunc {
	return func(c *gin.Context) {
		if service == nil {
			c.JSON(http.StatusServiceUnavailable, php.NewEnvelope(503, "设置服务不可用", nil))
			return
		}
		params, err := scalarRequestParams(c)
		if err != nil {
			c.JSON(http.StatusOK, php.NewEnvelope(400, "参数格式错误", nil))
			return
		}
		// 监控状态统一使用 jkstate，与 GET /config/monitor 响应同名；jk 仅为旧客户端兼容别名。
		state, exists := params["jkstate"]
		if !exists {
			state, exists = params["jk"]
		}
		if !exists {
			c.JSON(http.StatusOK, php.NewEnvelope(400, "监控状态参数不能为空", nil))
			return
		}
		if err := service.UpdateMonitorState(c.Request.Context(), state); err != nil {
			writeSettingsError(c, err)
			return
		}
		c.JSON(http.StatusOK, php.NewEnvelope(200, "设置成功", nil))
	}
}
