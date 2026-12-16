package tracing

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Inject writes wire metadata at the transport boundary, independently of payload IDs.
func Inject(ctx context.Context, fallback string, set func(string, string)) {
	id := TraceID(ctx)
	if id == "" {
		id = fallback
	}
	if id != "" {
		set(HeaderTraceID, id)
		set(HeaderRequestID, id)
	}
	if parent := TraceParent(ctx); parent != "" {
		set(HeaderTraceParent, parent)
	}
}

// PrepareWorker keeps only correlation metadata, never the HTTP request or its deadline.
func PrepareWorker(ctx context.Context) func(context.Context, func(context.Context) error) error {
	parent, id := TraceParent(ctx), TraceID(ctx)
	return func(worker context.Context, next func(context.Context) error) (err error) {
		worker, _ = ContextFromParent(worker, parent, "", id)
		worker, span, _ := StartSpan(worker, "seckill.gateway.worker", "", Internal)
		defer func() {
			// panic 也要让 span 记到失败；随后原样上抛，不改变外层恢复逻辑
			if r := recover(); r != nil {
				err = fmt.Errorf("worker panic: %v", r)
				EndSpan(span, err)
				panic(r)
			}
			EndSpan(span, err)
		}()
		return next(worker)
	}
}

func Consume[T any](ctx context.Context, name string, due time.Time, body T, next func(context.Context, T) error) (err error) {
	ctx, span, _ := StartSpan(ctx, name, "", Consumer)
	if span == nil {
		return next(ctx, body)
	}
	if !due.IsZero() {
		span.Int("job.lateness_ms", max(0, time.Since(due).Milliseconds()))
	}
	defer func() {
		// handler panic 时 named return err 还是 nil，必须 recover 才能让 span 记到失败；
		// 记完后原样上抛，外层的 Recovery / Job 状态机行为不变
		r := recover()
		if r != nil {
			err = fmt.Errorf("consume panic: %v", r)
		}
		// handler 返回 nil 但执行上下文已被超时打断（go-common queue 的 timeout 语义）：
		// Job 记失败而 span 不能报成功
		if err == nil && r == nil {
			if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
				err = cause
			}
		}
		outcome := "succeeded"
		if err != nil {
			outcome = "failed"
		}
		span.String("job.outcome", outcome)
		EndSpan(span, err)
		if r != nil {
			panic(r)
		}
	}()
	return next(ctx, body)
}
