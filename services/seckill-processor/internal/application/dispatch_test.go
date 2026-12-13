package application

import (
	"testing"
	"time"

	"seckill-common/tracing"
	"seckill-processor-service/internal/domain/event"
)

func TestDispatchDeadlineBasedOnOrderCreation(t *testing.T) {
	base := time.Unix(1700000000, 0)
	id := tracing.NewTraceID()
	pub := &fakePaymentTimeouts{}
	app := NewSeckillApp(nil, nil, nil, nil, WithPaymentTimeouts(pub, 17*time.Minute))
	for range 2 {
		app.onOrderCreated(event.OrderCreated{OrderNo: "O17", CreatedAt: base, RequestTraceID: id})
		if pub.published.OrderNo != "O17" || pub.published.RequestTraceID != id || !pub.published.DueAt.Equal(base.Add(17*time.Minute)) {
			t.Fatalf("unexpected task: %+v", pub.published)
		}
	}
}
