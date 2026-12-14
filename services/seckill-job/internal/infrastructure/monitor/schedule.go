package monitor

import (
	"context"
	"github.com/Martindeeepdark/go-common/job"
	"seckill-common/tracing"
)

func Schedule(ctx context.Context, row *job.Record) (context.Context, func(error)) {
	ctx, span, id := tracing.StartSpan(ctx, "job."+row.Name, "", tracing.Internal)
	row.TraceID = id
	return ctx, func(err error) {
		if span == nil {
			return
		}
		span.String("job.outcome", row.State)
		if row.State == "skipped" {
			span.String("job.skip_reason", row.Error)
		}
		span.Int("job.processed", int64(row.Processed))
		tracing.EndSpan(span, err)
	}
}
