package checkout

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/smartwalle/alipay/v3"
	"seckill-support-service/internal/domain"
)

type sandbox struct {
	client              *alipay.Client
	app, seller, origin string
}

func newSandbox() (*sandbox, error) {
	a := &sandbox{app: os.Getenv("ALIPAY_APP_ID"), seller: os.Getenv("ALIPAY_SELLER_ID"), origin: os.Getenv("STORE_ORIGIN")}
	u, err := url.Parse(a.origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || a.origin != "https://"+u.Host || a.app == "" || a.seller == "" {
		return nil, errors.New("sandbox requires HTTPS STORE_ORIGIN, ALIPAY_APP_ID and ALIPAY_SELLER_ID")
	}
	priv, err := os.ReadFile(os.Getenv("ALIPAY_PRIVATE_KEY_FILE"))
	if err != nil {
		return nil, err
	}
	pub, err := os.ReadFile(os.Getenv("ALIPAY_PUBLIC_KEY_FILE"))
	if err != nil {
		return nil, err
	}
	// The SDK production flag is deliberately fixed to false.
	a.client, err = alipay.New(a.app, strings.TrimSpace(string(priv)), false, alipay.WithHTTPClient(&http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}))
	if err != nil {
		return nil, errors.New("invalid sandbox application private key")
	}
	if err = a.client.LoadAliPayPublicKey(strings.TrimSpace(string(pub))); err != nil {
		return nil, errors.New("invalid sandbox Alipay public key")
	}
	return a, nil
}
func (a *sandbox) url(p payment) (string, error) {
	u, err := a.client.TradeWapPay(alipay.TradeWapPay{Trade: alipay.Trade{
		Subject: "限时购 " + p.order, OutTradeNo: p.order, ProductCode: "QUICK_WAP_WAY",
		SellerId: a.seller, TotalAmount: fmt.Sprintf("%d.%02d", p.amount/100, p.amount%100),
		NotifyURL: a.origin + "/api/pay/notify/alipay_sandbox", ReturnURL: a.origin + "/?orders=1"},
		TimeExpire: p.expires.In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")})
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
func fen(s string) (int64, error) {
	whole, part, _ := strings.Cut(s, ".")
	if whole == "" || len(whole) > 14 || len(part) > 2 || strings.HasSuffix(s, ".") {
		return 0, domain.ErrForbidden
	}
	digits := whole + part + strings.Repeat("0", 2-len(part))
	for _, r := range digits {
		if r < '0' || r > '9' {
			return 0, domain.ErrForbidden
		}
	}
	return strconv.ParseInt(digits, 10, 64)
}

type event struct {
	no, txn string
	fen     int64
}

func paid(status alipay.TradeStatus) bool {
	return status == alipay.TradeStatusSuccess || status == alipay.TradeStatusFinished
}
func (a *sandbox) decode(ctx context.Context, params map[string]string) (event, error) {
	vals := url.Values{}
	for k, v := range params {
		vals.Set(k, v)
	}
	n, err := a.client.DecodeNotification(ctx, vals)
	if err != nil || n == nil || params["sign_type"] != "RSA2" || n.AppId != a.app || n.SellerId != a.seller || !paid(n.TradeStatus) || n.TradeNo == "" || n.OutTradeNo == "" || n.RefundAmount != "" {
		return event{}, domain.ErrForbidden
	}
	amount, err := fen(n.TotalAmount)
	return event{n.OutTradeNo, n.TradeNo, amount}, err
}
func (a *sandbox) query(ctx context.Context, p payment) (string, error) {
	r, err := a.client.TradeQuery(ctx, alipay.TradeQuery{OutTradeNo: p.order})
	if err != nil {
		return "", err
	}
	if r == nil {
		return "", errors.New("empty payment response")
	}
	if !r.IsSuccess() {
		if r.SubCode == "ACQ.TRADE_NOT_EXIST" {
			return "", nil
		}
		return "", errors.New("sandbox query failed")
	}
	amount, err := fen(r.TotalAmount)
	if err != nil || r.OutTradeNo != p.order || amount != p.amount {
		return "", domain.ErrForbidden
	}
	if paid(r.TradeStatus) && r.TradeNo != "" {
		return r.TradeNo, nil
	}
	if r.TradeStatus == alipay.TradeStatusWaitBuyerPay || r.TradeStatus == alipay.TradeStatusClosed {
		return "", nil
	}
	return "", errors.New("unknown payment state")
}
func (a *sandbox) close(ctx context.Context, no string) error {
	r, err := a.client.TradeClose(ctx, alipay.TradeClose{OutTradeNo: no})
	if err != nil {
		return err
	}
	if r == nil || (!r.IsSuccess() && r.SubCode != "ACQ.TRADE_NOT_EXIST" && r.SubCode != "ACQ.TRADE_HAS_CLOSE") {
		return errors.New("sandbox close unconfirmed")
	}
	return nil
}
