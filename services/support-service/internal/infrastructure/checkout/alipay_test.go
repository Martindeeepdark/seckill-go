package checkout

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFen(t *testing.T) {
	for raw, want := range map[string]int64{"1": 100, "0.9": 90, "99.01": 9901} {
		if got, err := fen(raw); err != nil || got != want {
			t.Fatalf("%s: %d %v", raw, got, err)
		}
	}
	for _, raw := range []string{"-1", "+2", "0.001", "1.", "1e2", "1.0.0", ""} {
		if _, err := fen(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}
func TestSandboxSignature(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	priv, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	pub, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"ALIPAY_PRIVATE_KEY_FILE": priv, "ALIPAY_PUBLIC_KEY_FILE": pub} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, []byte(base64.StdEncoding.EncodeToString(data)), 0600); err != nil {
			t.Fatal(err)
		}
		t.Setenv(name, path)
	}
	t.Setenv("STORE_ORIGIN", "https://store.example")
	t.Setenv("ALIPAY_APP_ID", "123")
	t.Setenv("ALIPAY_SELLER_ID", "456")
	a, err := newSandbox()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := a.url(payment{order: "O1", amount: 99, expires: time.Now().Add(time.Minute)})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil || !strings.Contains(u.Hostname(), "sandbox") || u.Query().Get("sign") == "" {
		t.Fatalf("unexpected checkout URL %v", u.Host)
	}
	v := url.Values{"app_id": {"123"}, "seller_id": {"456"}, "trade_status": {"TRADE_SUCCESS"}, "trade_no": {"T1"}, "out_trade_no": {"O1"}, "total_amount": {"0.99"}}
	hash := sha256.Sum256([]byte(v.Encode()))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hash[:])
	if err != nil {
		t.Fatal(err)
	}
	params := map[string]string{"sign_type": "RSA2", "sign": base64.StdEncoding.EncodeToString(sig)}
	for k := range v {
		params[k] = v.Get(k)
	}
	e, err := a.decode(t.Context(), params)
	if err != nil || e.fen != 99 || e.no != "O1" {
		t.Fatalf("%+v %v", e, err)
	}
	params["total_amount"] = "1.99"
	if _, err := a.decode(t.Context(), params); err == nil {
		t.Fatal("accepted modified receipt")
	}
}
