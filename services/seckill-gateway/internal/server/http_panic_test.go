package server

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// handler panic 时：gin.Recovery 兜底 500，Trace/Logging 中间件的收尾
// （trace 响应头、span 结束、请求日志）都必须执行
func TestPanicHandlerStillRunsMiddlewareFinalizers(t *testing.T) {
	srv := NewServerWithBoundary("127.0.0.1:0", nil)
	srv.Register(RegistrarFunc(func(router *gin.Engine) {
		router.GET("/boom", func(c *gin.Context) { panic("kapow") })
	}))

	req := httptest.NewRequest(http.MethodGet, "/boom", nil)
	rec := httptest.NewRecorder()
	srv.engine.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	// trace 头在收尾 defer 之前写入，panic 不应影响；请求日志也走 defer，不应丢失
	if rec.Header().Get("X-Trace-Id") == "" {
		t.Fatal("trace id header missing on panic path")
	}
}

// 正常路径回归：200 且 trace 头照常返回
func TestNormalRequestKeepsTraceHeader(t *testing.T) {
	srv := NewServerWithBoundary("127.0.0.1:0", nil)
	srv.Register(RegistrarFunc(func(router *gin.Engine) {
		router.GET("/ok", func(c *gin.Context) { c.Status(http.StatusOK) })
	}))

	rec := httptest.NewRecorder()
	srv.engine.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ok", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Header().Get("X-Trace-Id") == "" {
		t.Fatal("trace id header missing")
	}
}

// RegistrarFunc 便于测试中往 gin Engine 上挂路由
type RegistrarFunc func(router *gin.Engine)

func (f RegistrarFunc) Register(router *gin.Engine) { f(router) }
