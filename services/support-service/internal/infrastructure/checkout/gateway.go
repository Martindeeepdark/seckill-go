// Package checkout implements two explicitly non-production payment drivers.
// Payment state, transaction identity and wallet debits live in PostgreSQL.
package checkout

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"seckill-support-service/internal/domain"
	"seckill-support-service/internal/domain/entity"
	"seckill-support-service/internal/domain/service"
	"seckill-support-service/internal/domain/status"
	"seckill-support-service/internal/infrastructure/store"
)

type Gateway struct {
	db     *sql.DB
	orders service.OrderGateway
	driver string
	ali    *sandbox
	window time.Duration
}

func New(db *sql.DB, orders service.OrderGateway, driver string, window time.Duration) (*Gateway, error) {
	g := &Gateway{db: db, orders: orders, driver: driver, window: window}
	switch driver {
	case "wallet":
	case "alipay_sandbox":
		a, err := newSandbox()
		if err != nil {
			return nil, err
		}
		g.ali = a
	default:
		return nil, errors.New("unsupported STORE_DRIVER")
	}
	return g, nil
}

type payment struct {
	number, order, channel, txn string
	uid, amount, state          int64
	paid                        *time.Time
	expires                     time.Time
}

func id() string {
	var buf [16]byte
	rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}
func (g *Gateway) read(ctx context.Context, tx *sql.Tx, no string) (payment, error) {
	var p payment
	err := tx.QueryRowContext(ctx, `SELECT payment_no,order_no,user_id,pay_amount,pay_channel,pay_status,COALESCE(transaction_no,''),paid_at,expire_at
 FROM t_payment WHERE order_no=$1 FOR UPDATE`, no).Scan(&p.number, &p.order, &p.uid, &p.amount, &p.channel, &p.state, &p.txn, &p.paid, &p.expires)
	if errors.Is(err, sql.ErrNoRows) {
		return p, store.ErrNotFound
	}
	if err == nil && p.channel != g.driver {
		return p, store.ErrInvalidState
	}
	return p, err
}

func (g *Gateway) CreatePayment(ctx context.Context, req entity.CreatePayRequest) (entity.PayResult, error) {
	var r entity.PayResult
	o, err := g.orders.GetOrder(ctx, req.OrderNo)
	if err != nil {
		return r, err
	}
	expiry := o.CreatedAt.Add(g.window)
	if req.PayChannel != g.driver || o.Status != status.OrderPending || o.UserID != req.UserID || o.PayAmount < 1 || o.PayAmount != req.PayAmount || !expiry.After(time.Now()) {
		return r, domain.ErrOrderNotPayable
	}
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	_, err = tx.ExecContext(ctx, `INSERT INTO t_payment (payment_no,order_no,user_id,pay_amount,pay_channel,expire_at)
 VALUES ($1,$2,$3,$4,$5,$6) ON CONFLICT(order_no) DO NOTHING`, id(), o.OrderNo, o.UserID, o.PayAmount, g.driver, expiry)
	if err != nil {
		return r, err
	}
	p, err := g.read(ctx, tx, o.OrderNo)
	if err != nil {
		return r, err
	}
	if p.uid != o.UserID || p.amount != o.PayAmount || p.state != status.PayStatusPending || !p.expires.After(time.Now()) {
		return r, domain.ErrOrderNotPayable
	}
	r = entity.PayResult{OrderNo: o.OrderNo, PayChannel: g.driver, PrepayID: p.number, ExpiresAtUnix: p.expires.Unix()}
	if g.ali == nil {
		_, err = tx.ExecContext(ctx, "INSERT INTO test_wallet(user_id) VALUES ($1) ON CONFLICT DO NOTHING", p.uid)
		if err == nil {
			err = tx.QueryRowContext(ctx, "SELECT balance_fen FROM test_wallet WHERE user_id=$1", p.uid).Scan(&r.BalanceFen)
		}
	} else {
		r.CheckoutURL, err = g.ali.url(p)
	}
	if err != nil {
		return r, err
	}
	return r, tx.Commit()
}

func (p payment) result() entity.PayQueryResult {
	return entity.PayQueryResult{OrderNo: p.order, PayStatus: p.state, TransactionNo: p.txn, PaidAt: p.paid}
}

// settle is always called with the payment row locked. Wallet balance and receipt
// change atomically. Callback retries may confirm the same transaction only.
func (p *payment) settle(ctx context.Context, tx *sql.Tx, txn string) error {
	if txn == "" {
		return store.ErrInvalidState
	}
	if p.state == status.PayStatusPaid && p.txn == txn {
		return nil
	}
	if p.state != status.PayStatusPending {
		return store.ErrInvalidState
	}
	if p.channel == "wallet" {
		if !p.expires.After(time.Now()) {
			return domain.ErrOrderNotPayable
		}
		res, err := tx.ExecContext(ctx, "UPDATE test_wallet SET balance_fen=balance_fen-$2 WHERE user_id=$1 AND balance_fen>=$2", p.uid, p.amount)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			return domain.ErrOrderNotPayable
		}
	}
	now := time.Now()
	_, err := tx.ExecContext(ctx, "UPDATE t_payment SET pay_status=1, transaction_no=$2,paid_at=$3,updated_at=NOW() WHERE order_no=$1", p.order, txn, now)
	if err != nil {
		return err
	}
	p.txn, p.paid, p.state = txn, &now, status.PayStatusPaid
	return nil
}

func (g *Gateway) Confirm(ctx context.Context, channel string, v map[string]string) (entity.PayQueryResult, error) {
	var empty entity.PayQueryResult
	if channel != g.driver {
		return empty, domain.ErrForbidden
	}
	no, txn := v["orderNo"], ""
	var amount int64
	if g.ali != nil {
		event, err := g.ali.decode(ctx, v)
		if err != nil {
			return empty, err
		}
		no, txn, amount = event.no, event.txn, event.fen
	}
	if no == "" {
		return empty, domain.ErrForbidden
	}
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	p, err := g.read(ctx, tx, no)
	if err != nil {
		return empty, err
	}
	if g.ali == nil {
		if v["user"] != strconv.FormatInt(p.uid, 10) || subtle.ConstantTimeCompare([]byte(v["ticket"]), []byte(p.number)) != 1 {
			return empty, domain.ErrForbidden
		}
		txn = "test_" + p.number
	} else if p.amount != amount {
		return empty, domain.ErrForbidden
	}
	o, err := g.orders.GetOrder(ctx, no)
	if err != nil {
		return empty, err
	}
	if o.UserID != p.uid || o.PayAmount != p.amount || o.OrderNo != no || !(o.Status == status.OrderPending || o.Status == status.OrderPaid && o.TransactionNo == txn) {
		return empty, store.ErrInvalidState
	}
	if err = p.settle(ctx, tx, txn); err != nil {
		return empty, err
	}
	return p.result(), tx.Commit()
}

func (g *Gateway) QueryPayment(ctx context.Context, no string) (entity.PayQueryResult, error) {
	var empty entity.PayQueryResult
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return empty, err
	}
	defer tx.Rollback()
	p, err := g.read(ctx, tx, no)
	if err != nil {
		return empty, err
	}
	if g.ali != nil && p.state == status.PayStatusPending {
		txn, err := g.ali.query(ctx, p)
		if err != nil {
			return empty, err
		}
		if txn != "" {
			if err = p.settle(ctx, tx, txn); err != nil {
				return empty, err
			}
		}
	}
	// Serialize expiry with wallet debit and close the provider before releasing inventory.
	if p.state == status.PayStatusPending && !p.expires.After(time.Now()) {
		if err = g.closeLocked(ctx, tx, p); err != nil {
			return empty, err
		}
		p.state = status.PayStatusClosed
	}
	return p.result(), tx.Commit()
}

func (g *Gateway) QueryPayments(ctx context.Context, nos []string) (map[string]entity.PayQueryResult, error) {
	out := make(map[string]entity.PayQueryResult, len(nos))
	for _, no := range nos {
		p, err := g.QueryPayment(ctx, no)
		if errors.Is(err, store.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out[no] = p
	}
	return out, nil
}

func (g *Gateway) ClosePayment(ctx context.Context, no string) error {
	tx, err := g.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := g.read(ctx, tx, no)
	if err != nil {
		return err
	}
	if err = g.closeLocked(ctx, tx, p); err != nil {
		return err
	}
	return tx.Commit()
}

func (g *Gateway) closeLocked(ctx context.Context, tx *sql.Tx, p payment) error {
	no := p.order
	var err error
	if p.state == status.PayStatusClosed {
		return nil
	}
	if p.state != status.PayStatusPending {
		return fmt.Errorf("payment already settled: %w", store.ErrInvalidState)
	}
	if g.ali != nil {
		if err = g.ali.close(ctx, no); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE t_payment SET pay_status=2,updated_at=NOW() WHERE order_no=$1", no); err != nil {
		return err
	}
	return nil
}
