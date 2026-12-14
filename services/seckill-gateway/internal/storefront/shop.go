package storefront

import (
	"embed"

	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"seckill-gateway-service/internal/application"
)

//go:embed ui/*
var files embed.FS

type Routes struct {
	*Store
	Payments application.PaymentGateway
}

func (s Routes) Register(r *gin.Engine) {
	for path, name := range map[string]string{"/": "index.html", "/store.js": "store.js", "/store.css": "store.css"} {
		data, err := files.ReadFile("ui/" + name)
		if err != nil {
			panic(err)
		}
		mimeType := "text/html; charset=utf-8"
		if name == "store.js" {
			mimeType = "text/javascript; charset=utf-8"
		}
		if name == "store.css" {
			mimeType = "text/css; charset=utf-8"
		}

		r.GET(path, func(c *gin.Context) { c.Data(200, mimeType, data) })
	}
	r.GET("/api/session", func(c *gin.Context) {
		c.JSON(200, gin.H{"loggedIn": c.GetHeader("X-User-Id") != "", "driver": s.mode, "serverTime": time.Now().UnixMilli()})
	})
	r.POST("/api/session/send", s.send)
	r.POST("/api/session/verify", s.verify)
	r.POST("/api/session/logout", s.logout)
	r.POST("/api/pay/prepay", s.prepay)
	r.POST("/api/pay/confirm", s.confirm)
	r.POST("/api/pay/notify/:channel", s.notify)
}

type purchase struct{ OrderNo, PrepayID string }

func getOrder(c *gin.Context) (purchase, int64, bool) {
	var req purchase
	uid, err := strconv.ParseInt(c.GetHeader("X-User-Id"), 10, 64)
	if err != nil || uid <= 0 {
		bad(c, 401, "请先登录")
		return req, 0, false
	}
	if !input(c, &req) {
		return req, 0, false
	}
	if strings.TrimSpace(req.OrderNo) == "" || len(req.OrderNo) > 32 {
		bad(c, 400, "订单号无效")
		return req, 0, false
	}
	return req, uid, true
}

func (s Routes) prepay(c *gin.Context) {
	req, uid, ok := getOrder(c)
	if !ok {
		return
	}
	p, err := s.Payments.Prepay(c.Request.Context(), application.PrepayPaymentRequest{OrderNo: req.OrderNo, UserID: uid, PayChannel: s.mode})
	if err != nil || p == nil || p.PayChannel != s.mode {
		bad(c, 409, "无法发起支付，请刷新订单状态")
		return
	}
	c.JSON(200, gin.H{"data": p})
}
func (s Routes) confirm(c *gin.Context) {
	if s.mode != "wallet" {
		bad(c, 404, "该支付方式未启用")
		return
	}
	req, uid, ok := getOrder(c)
	if !ok {
		return
	}
	if len(req.PrepayID) != 32 {
		bad(c, 400, "支付凭据无效")
		return
	}
	err := s.Payments.Notify(c.Request.Context(), application.PaymentNotifyRequest{Channel: s.mode, OrderNo: req.OrderNo, Params: map[string]string{"user": strconv.FormatInt(uid, 10), "ticket": req.PrepayID}})
	if err != nil {
		bad(c, 409, "支付未确认，请重新查询订单")
		return
	}
	c.JSON(200, gin.H{"accepted": true})
}
func (s Routes) notify(c *gin.Context) {
	if s.mode != "alipay_sandbox" || c.Param("channel") != "alipay_sandbox" {
		c.Status(404)
		return
	}
	if c.ContentType() != "application/x-www-form-urlencoded" || c.Request.ParseForm() != nil {
		c.String(400, "failure")
		return
	}
	form := map[string]string{}
	for key, values := range c.Request.PostForm {
		if len(values) != 1 {
			c.String(400, "failure")
			return
		}
		form[key] = values[0]
	}
	if form["sign"] == "" || form["sign_type"] != "RSA2" || form["out_trade_no"] == "" {
		c.String(400, "failure")
		return
	}
	if err := s.Payments.Notify(c.Request.Context(), application.PaymentNotifyRequest{Channel: s.mode, Params: form}); err != nil {
		c.String(400, "failure")
		return
	}
	c.String(200, "success")
}
