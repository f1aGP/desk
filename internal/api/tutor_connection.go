package api

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"desk/internal/agent"
)

func testModelConnection(tutor *agent.Tutor) gin.HandlerFunc {
	return func(c *gin.Context) {
		if tutor == nil {
			fail(c, http.StatusServiceUnavailable, "模型未配置")
			return
		}
		// Only test the server's configuration. Do not accept keys or custom URLs.
		if c.Request.ContentLength != 0 && !readLearningJSON(c, &struct{}{}) {
			return
		}
		ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
		defer cancel()
		start := time.Now()
		if err := tutor.CheckConnection(ctx); err != nil {
			var status agent.ProviderStatusError
			errors.As(err, &status)
			if errors.Is(err, context.DeadlineExceeded) {
				status = http.StatusGatewayTimeout
			}
			modelStatusError(c, status, "请检查模型名称和 API 地址")
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "duration_ms": time.Since(start).Milliseconds()})
	}
}

// Never expose upstream response bodies, credentials or submitted evidence.
func modelStatusError(c *gin.Context, status agent.ProviderStatusError, badRequest string) {
	code, detail := modelFailure(status, badRequest)
	fail(c, code, detail)
}

func modelFailure(status agent.ProviderStatusError, badRequest string) (int, string) {
	detail := "模型调用失败"
	switch status {
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return http.StatusGatewayTimeout, "模型连接超时"
	case http.StatusUnauthorized, http.StatusForbidden:
		detail = "模型认证失败，请检查 API Key 和权限"
	case http.StatusPaymentRequired:
		detail = "模型账户余额不足"
	case http.StatusTooManyRequests:
		detail = "模型请求过于频繁，请稍后重试"
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		detail = badRequest
	}
	if status != 0 {
		detail += "（模型接口 " + strconv.Itoa(int(status)) + "）"
	}
	return http.StatusBadGateway, detail
}
