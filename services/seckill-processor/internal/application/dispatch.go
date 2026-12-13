package application

import (
	"context"
	"time"

	"seckill-common/tracing"
	"seckill-processor-service/internal/domain/model"
)

// PaymentTimeoutJob 只包含业务事实。队列、延迟和链路元数据由基础设施提供。
type PaymentTimeoutJob struct {
	OrderNo   string
	CreatedAt time.Time
}

type paymentTimeoutDispatcher struct {
	publisher PaymentTimeoutPublisher
	delay     time.Duration
}

// Dispatch 将到期时间固化在消息里，后续投递、重试均沿用同一个 DueAt。
func (d *paymentTimeoutDispatcher) Dispatch(ctx context.Context, job PaymentTimeoutJob) error {
	start := job.CreatedAt
	// 兼容不带创建时间的旧事件。
	if start.IsZero() {
		start = time.Now()
	}
	return d.publisher.PublishPaymentTimeout(ctx, model.PaymentTimeoutTask{
		OrderNo:        job.OrderNo,
		RequestTraceID: tracing.TraceID(ctx),
		DueAt:          start.Add(d.delay),
	})
}
