// Package storefront serves a same-origin shop. The legacy trusted-header routes
// and the browser-facing identity boundary must never run together.
package storefront

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
)

const sessionCookie = "sk_session"
const ttl = 12 * time.Hour

type sender interface {
	Send(context.Context, string, string) error
}
type Store struct {
	db                  *redis.Client
	key                 []byte
	origin, admin, mode string
	mail                sender
	secure              bool
}

func New(db *redis.Client, mode string) (*Store, error) {
	raw := os.Getenv("STORE_ORIGIN")
	u, e := url.Parse(raw)
	if e != nil || u.Hostname() == "" || u.User != nil || u.Scheme+"://"+u.Host != raw || (u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost"))) {
		return nil, errors.New("STORE_ORIGIN requires an HTTPS origin or local loopback URL")
	}
	if db == nil || (mode != "wallet" && mode != "alipay_sandbox") {
		return nil, errors.New("invalid store driver or missing Redis")
	}
	key := os.Getenv("STORE_IDENTITY_SECRET")
	if len(key) < 32 {
		return nil, errors.New("STORE_IDENTITY_SECRET requires at least 32 bytes")
	}
	admin := os.Getenv("STORE_ADMIN_TOKEN")
	if admin != "" && len(admin) < 24 {
		return nil, errors.New("invalid STORE_ADMIN_TOKEN")
	}
	m, err := newMailer()
	if err != nil {
		return nil, err
	}
	return &Store{db: db, mode: mode, key: []byte(key), origin: raw, admin: admin, secure: u.Scheme == "https", mail: m}, nil
}

func (s *Store) mac(purpose, v string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(purpose + "\x00" + v))
	return hex.EncodeToString(m.Sum(nil))
}
func (s *Store) subject(email string) string {
	// Stable pseudonymous test identities in a separate, JS-safe integer range.
	h, _ := hex.DecodeString(s.mac("identity", email))
	return strconv.FormatUint(binary.BigEndian.Uint64(h[:8])&((1<<52)-1)|(1<<52), 10)
}

func bad(c *gin.Context, code int, message string) {
	c.AbortWithStatusJSON(code, gin.H{"message": message, "code": "store_error"})
}
func input(c *gin.Context, dst any) bool {
	if c.ContentType() != "application/json" || c.ShouldBindJSON(dst) != nil {
		bad(c, 400, "请检查输入内容")
		return false
	}
	return true
}
func emailAddress(raw string) string {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, e := mail.ParseAddress(email)
	if e != nil || addr.Address != email || len(email) > 254 || strings.ContainsAny(email, "\r\n\t <>\"") {
		return ""
	}
	return email
}

var reserve = redis.NewScript(`
for i,key in ipairs(KEYS) do
 if tonumber(redis.call('GET',key) or '0')>=tonumber(ARGV[2*i-1]) then return 0 end
end
for i,key in ipairs(KEYS) do
 if redis.call('INCR',key)==1 then redis.call('EXPIRE',key,ARGV[2*i]) end
end
return 1`)
var take = redis.NewScript(`
local value=redis.call("GET",KEYS[1])
if not value then return 0 end
if value~=ARGV[1] then
 local n=redis.call("INCR",KEYS[2])
 if n==1 then redis.call("EXPIRE",KEYS[2],300) end
 if n>=5 then redis.call("DEL",KEYS[1]) end
 return 0
end
redis.call("DEL",KEYS[1],KEYS[2])
redis.call("SET",KEYS[3],ARGV[2],"EX",ARGV[3])
return 1`)
var remove = redis.NewScript(`if redis.call('GET',KEYS[1])==ARGV[1] then return redis.call('DEL',KEYS[1]) end return 0`)

func (s *Store) send(c *gin.Context) {
	var req struct{ Email string }
	if !input(c, &req) {
		return
	}
	addr := emailAddress(req.Email)
	if addr == "" {
		bad(c, 400, "请输入有效邮箱")
		return
	}
	ctx := c.Request.Context()
	id := s.mac("mail", addr)
	ok, err := reserve.Run(ctx, s.db, []string{"shop:cool:" + id, "shop:hour:" + id, "shop:ip:" + s.mac("ip", c.RemoteIP()), "shop:global"}, 1, 60, 5, 3600, 20, 3600, 100, 60).Int()
	if err != nil {
		bad(c, 503, "验证服务暂不可用")
		return
	}
	if ok != 1 {
		bad(c, 429, "发送过于频繁，请稍后再试")
		return
	}
	v, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		bad(c, 503, "无法生成验证码")
		return
	}
	code := fmt.Sprintf("%06d", v)
	key := "shop:code:" + id
	digest := s.mac("otp", id+code)
	if err = s.db.Set(ctx, key, digest, 5*time.Minute).Err(); err != nil {
		bad(c, 503, "验证服务暂不可用")
		return
	}
	if err = s.mail.Send(ctx, addr, code); err != nil {
		clean, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
		defer cancel()
		_ = remove.Run(clean, s.db, []string{key}, digest).Err()
		bad(c, 503, "邮件暂时无法送达，请稍后重试")
		return
	}
	c.JSON(200, gin.H{"sent": true, "cooldown": 60})
}

func (s *Store) verify(c *gin.Context) {
	var req struct{ Email, Code string }
	if !input(c, &req) {
		return
	}
	addr := emailAddress(req.Email)
	if addr == "" || len(req.Code) != 6 {
		bad(c, 400, "请输入邮箱和六位验证码")
		return
	}
	id := s.mac("mail", addr)
	token := make([]byte, 32)
	rand.Read(token)
	raw := hex.EncodeToString(token)
	uid := s.subject(addr)
	ok, err := take.Run(c.Request.Context(), s.db, []string{"shop:code:" + id, "shop:attempts:" + id, "shop:session:" + s.mac("session", raw)}, s.mac("otp", id+req.Code), uid, int(ttl.Seconds())).Int()
	if err != nil {
		bad(c, 503, "验证服务暂不可用")
		return
	}
	if ok != 1 {
		bad(c, 401, "验证码不正确或已过期")
		return
	}
	s.cookie(c, raw, int(ttl.Seconds()))
	c.JSON(200, gin.H{"loggedIn": true})
}
func (s *Store) cookie(c *gin.Context, token string, age int) {
	http.SetCookie(c.Writer, &http.Cookie{Name: sessionCookie, Path: "/", Value: token, HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode, MaxAge: age})
}
func (s *Store) logout(c *gin.Context) {
	if v, e := c.Cookie(sessionCookie); e == nil {
		if err := s.db.Del(c.Request.Context(), "shop:session:"+s.mac("session", v)).Err(); err != nil {
			bad(c, 503, "退出失败，请重试")
			return
		}
	}
	s.cookie(c, "", -1)
	c.Status(204)
}

// Boundary executes before tracing, rate limiting and the internal role checks.
func (s *Store) Boundary() gin.HandlerFunc {
	return func(c *gin.Context) {
		r := c.Request
		for _, k := range []string{"X-User-Id", "X-User-Role", "X-Smoke-Run-Id", "X-B3-TraceId", "Traceparent", "Tracestate", "X-Trace-Id", "X-Request-Id", "TraceId", "RequestId"} {
			r.Header.Del(k)
		}
		r.Body = http.MaxBytesReader(c.Writer, r.Body, 64<<10)
		c.Header("Cache-Control", "no-store")
		c.Header("Referrer-Policy", "no-referrer")
		c.Header("X-Content-Type-Options", "nosniff")
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' https:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'; object-src 'none'")
		path := c.FullPath()
		if strings.HasPrefix(path, "/api/admin") {
			if s.admin == "" || subtle.ConstantTimeCompare([]byte(c.GetHeader("Authorization")), []byte("Bearer "+s.admin)) != 1 {
				bad(c, 403, "无管理权限")
				return
			}
			r.Header.Set("X-User-Role", "admin")
			c.Next()
			return
		}
		if path == "/api/pay/notify/:channel" {
			c.Next()
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if c.GetHeader("Origin") != s.origin || c.GetHeader("X-Store-Action") != "1" {
				bad(c, 403, "请从商城页面操作")
				return
			}
		}
		if v, e := c.Cookie(sessionCookie); e == nil && len(v) == 64 && strings.HasPrefix(path, "/api/") {
			uid, err := s.db.Get(r.Context(), "shop:session:"+s.mac("session", v)).Result()
			if err != nil && !errors.Is(err, redis.Nil) {
				bad(c, 503, "登录服务暂不可用")
				return
			}
			if uid != "" {
				r.Header.Set("X-User-Id", uid)
			}
		}
		c.Next()
	}
}
