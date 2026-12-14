//go:build !nootel

package tracing

import (
	"context"

	commontrace "github.com/Martindeeepdark/go-common/trace/otel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"

	"seckill-common/config"
)

type otelDriver struct{ tracer trace.Tracer }

func init() {
	install = func(cfg config.Config) (backend, func(context.Context) error, error) {
		// Keep W3C propagation and span IDs without an exporter or batch worker.
		if !cfg.TraceEnabled {
			provider := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.NeverSample())))
			return otelDriver{provider.Tracer("seckill")}, provider.Shutdown, nil
		}
		opts := []commontrace.Option{commontrace.WithServiceName(cfg.ServiceName)}
		if cfg.TraceEndpoint != "" {
			opts = append(opts, commontrace.WithEndpoint(cfg.TraceEndpoint))
		}
		if cfg.TraceInsecure {
			opts = append(opts, commontrace.WithInsecure())
		}
		stop, err := commontrace.Init(opts...)
		return otelDriver{otel.Tracer("seckill")}, stop, err
	}
}

func (otelDriver) bind(ctx context.Context, id string) context.Context {
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() && sc.TraceID().String() == id {
		return ctx
	}
	tid, _ := trace.TraceIDFromHex(id)
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid}))
}
func (otelDriver) extract(ctx context.Context, h string) context.Context {
	return propagation.TraceContext{}.Extract(ctx, propagation.MapCarrier{HeaderTraceParent: h})
}
func (otelDriver) id(ctx context.Context) string { return commontrace.TraceID(ctx) }
func (otelDriver) parent(ctx context.Context) string {
	h := propagation.MapCarrier{}
	propagation.TraceContext{}.Inject(ctx, h)
	return h.Get(HeaderTraceParent)
}
func (d otelDriver) start(ctx context.Context, name string, k Kind) (context.Context, Span) {
	kind := [...]trace.SpanKind{trace.SpanKindInternal, trace.SpanKindServer, trace.SpanKindClient, trace.SpanKindProducer, trace.SpanKindConsumer}[k]
	ctx, s := d.tracer.Start(ctx, name, trace.WithSpanKind(kind))
	return ctx, otelSpan{s}
}

type otelSpan struct{ trace.Span }

func (s otelSpan) Finish(err error) {
	if err != nil {
		s.RecordError(err)
		s.SetStatus(codes.Error, err.Error())
	}
	s.End()
}
func (s otelSpan) String(key, v string)    { s.SetAttributes(attribute.String(key, v)) }
func (s otelSpan) Int(key string, v int64) { s.SetAttributes(attribute.Int64(key, v)) }
