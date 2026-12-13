package application

import (
	"context"
	"time"

	"github.com/Martindeeepdark/go-common/job"

	"seckill-common/tracing"
	"seckill-processor-service/internal/domain/model"
)

// PaymentTimeoutJob 只包含业务事实。队列、延迟和链路元数据由基础设施提供。
type PaymentTimeoutJob struct {
	OrderNo   string
	CreatedAt time.Time
}

type paymentTimeoutDispatcher = job.Dispatcher[PaymentTimeoutJob]

// WithPaymentJob binds the wire adapter once at startup.
func WithPaymentJob(pub PaymentTimeoutPublisher, policy job.Policy) SeckillAppOption {
	return func(app *SeckillApp) {
		if pub == nil {
			return
		}
		app.jobs = &paymentTimeoutDispatcher{Policy: policy, CreatedAt: func(j PaymentTimeoutJob) time.Time { return j.CreatedAt },
			Publish: func(ctx context.Context, d job.Delivery[PaymentTimeoutJob]) error {
				return pub.PublishPaymentTimeout(ctx, model.PaymentTimeoutTask{
					OrderNo: d.Body.OrderNo, RequestTraceID: tracing.TraceID(ctx), DueAt: d.DueAt,
				})
			}}
	}
}
