package application

import (
	"context"
	"testing"

	"google.golang.org/grpc/codes"
	grpcstatus "google.golang.org/grpc/status"
	commonerrors "seckill-common/errors"
	"seckill-processor-service/internal/domain/model"
	"seckill-processor-service/internal/domain/service"
	"seckill-processor-service/internal/domain/status"
)

func TestTimeoutResumesClosedOrder(t *testing.T) {
	for _, stage := range []string{"release", "close_payment"} {
		t.Run(stage, func(t *testing.T) {
			order := model.OrderInfo{OrderNo: "O1", Status: status.OrderPending, UserID: 7, ActivityNo: "A1", SKUNo: "S1", Quantity: 1}
			closed := order
			closed.Status = status.OrderClosed
			orders := &timeoutFakeOrders{order: order, closedOrder: closed}
			stock := &timeoutFakeStock{}
			payments := &timeoutFakePayments{queryErr: service.ErrNotFound}
			failure := grpcstatus.Error(codes.Unavailable, "temporary")
			if stage == "release" {
				stock.releaseErr = failure
			} else {
				payments.closePaymentErr = failure
			}
			p := newTestPaymentTimeoutProcessor(orders, stock, payments)
			task := model.PaymentTimeoutTask{OrderNo: "O1"}
			if err := p.Handle(context.Background(), task); err == nil || !orders.closed {
				t.Fatalf("first delivery: closed=%v err=%v", orders.closed, err)
			}
			stock.releaseErr = nil
			payments.closePaymentErr = nil
			payments.paymentClosed = false
			if err := p.Handle(context.Background(), task); err != nil {
				t.Fatal(err)
			}
			if !stock.released || !payments.paymentClosed {
				t.Fatalf("second delivery skipped work: released=%v paymentClosed=%v", stock.released, payments.paymentClosed)
			}
		})
	}
}

func TestTimeoutClosedButPaid(t *testing.T) {
	orders := &timeoutFakeOrders{order: model.OrderInfo{OrderNo: "O1", Status: status.OrderClosed, UserID: 7, ActivityNo: "A1", SKUNo: "S1", Quantity: 1}}
	stock := &timeoutFakeStock{}
	payments := &timeoutFakePayments{queryResult: model.PayQueryResult{PayStatus: status.PayStatusPaid}}
	p := newTestPaymentTimeoutProcessor(orders, stock, payments)
	err := p.Handle(context.Background(), model.PaymentTimeoutTask{OrderNo: "O1"})
	if !commonerrors.IsTerminal(err) || stock.released || payments.paymentClosed || orders.markedPaid {
		t.Fatalf("unexpected compensation for late payment: %v", err)
	}
}
