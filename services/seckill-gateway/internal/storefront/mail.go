package storefront

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"os"
	"time"
)

type mailer struct {
	host, addr, user, password, from string
	local                            bool
}

func newMailer() (*mailer, error) {
	m := &mailer{addr: os.Getenv("STORE_SMTP_ADDR"), user: os.Getenv("STORE_SMTP_USER"), password: os.Getenv("STORE_SMTP_PASSWORD"), from: emailAddress(os.Getenv("STORE_SMTP_FROM"))}
	host, port, err := net.SplitHostPort(m.addr)
	if err != nil || m.from == "" {
		return nil, errors.New("invalid STORE_SMTP_ADDR or STORE_SMTP_FROM")
	}
	m.host = host
	m.local = port == "1025" && (host == "mailpit" || host == "127.0.0.1" || host == "localhost")
	if m.local && (m.user != "" || m.password != "") {
		return nil, errors.New("Mailpit must not receive SMTP credentials")
	}
	if !m.local && (m.user == "" || m.password == "") {
		return nil, errors.New("SMTP over TLS requires credentials")
	}
	return m, nil
}

func (m *mailer) Send(ctx context.Context, to, code string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var conn net.Conn
	var err error
	if m.local {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", m.addr)
	} else {
		d := tls.Dialer{Config: &tls.Config{ServerName: m.host, MinVersion: tls.VersionTLS12}}
		conn, err = d.DialContext(ctx, "tcp", m.addr)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, m.host)
	if err != nil {
		return err
	}
	defer c.Close()
	if !m.local {
		if err = c.Auth(smtp.PlainAuth("", m.user, m.password, m.host)); err != nil {
			return err
		}
	}
	if err = c.Mail(m.from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: Flash Store login code\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: 8bit\r\n\r\n登录验证码 %s\r\n5 分钟内有效，仅用于登录秒杀商城。请勿转发。如非本人操作请忽略。\r\n", m.from, to, code)
	if err != nil {
		return err
	}
	return w.Close()
}
