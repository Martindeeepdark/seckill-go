package application

import (
	"context"
	"testing"
	"time"

	"seckill-processor-service/internal/domain/event"
)

func TestDispatchDeadlineBasedOnOrderCreation(t *testing.T) {
	base := time.Unix(1700000000, 0)

	pub := &fakePaymentTimeouts{}
	app := NewSeckillApp(nil, nil, nil, nil, WithPaymentTimeouts(pub, 17*time.Minute))
	for range 2 {
		app.onOrderCreated(context.Background(), event.OrderCreated{OrderNo: "O17", CreatedAt: base})
		if pub.published.OrderNo != "O17" || !pub.published.DueAt.Equal(base.Add(17*time.Minute)) {
			t.Fatalf("unexpected task: %+v", pub.published)
		}
	}
}
