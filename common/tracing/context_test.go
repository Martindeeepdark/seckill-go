package tracing

import (
	"context"
	"testing"

	commonlogs "github.com/Martindeeepdark/go-common/logs"
	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
)

func TestContextFromCarrierRestoresTraceParentSpanContext(t *testing.T) {
	traceID := "11111111111111111111111111111111"
	spanID := "2222222222222222"
	ctx, got := ContextFromCarrier(context.Background(), func(key string) string {
		if key == HeaderTraceParent {
			return "00-" + traceID + "-" + spanID + "-01"
		}
		return ""
	}, "")

	if got != traceID {
		t.Fatalf("traceID = %q, want %q", got, traceID)
	}
	spanContext := trace.SpanContextFromContext(ctx)
	if !spanContext.IsRemote() {
		t.Fatal("span context should be remote")
	}
	if spanContext.TraceID().String() != traceID {
		t.Fatalf("span traceID = %q, want %q", spanContext.TraceID().String(), traceID)
	}
	if spanContext.SpanID().String() != spanID {
		t.Fatalf("parent spanID = %q, want %q", spanContext.SpanID().String(), spanID)
	}
	if spanContext.TraceFlags()&trace.FlagsSampled != trace.FlagsSampled {
		t.Fatalf("trace flags = %v, want sampled", spanContext.TraceFlags())
	}
}

func TestContextFromCarrierPrefersCustomTraceIDWhenTraceParentConflicts(t *testing.T) {
	customTraceID := "33333333333333333333333333333333"
	parentTraceID := "11111111111111111111111111111111"
	ctx, got := ContextFromCarrier(context.Background(), func(key string) string {
		switch key {
		case HeaderTraceID:
			return customTraceID
		case HeaderTraceParent:
			return "00-" + parentTraceID + "-2222222222222222-01"
		default:
			return ""
		}
	}, "")

	if got != customTraceID {
		t.Fatalf("traceID = %q, want custom trace %q", got, customTraceID)
	}
	if ctxTraceID := TraceID(ctx); ctxTraceID != customTraceID {
		t.Fatalf("context traceID = %q, want %q", ctxTraceID, customTraceID)
	}
}

func TestEnsureTraceIDPreservesRemoteParentSpanContext(t *testing.T) {
	traceID := "11111111111111111111111111111111"
	spanID := "2222222222222222"
	ctx, _ := ContextFromCarrier(context.Background(), func(key string) string {
		if key == HeaderTraceParent {
			return "00-" + traceID + "-" + spanID + "-01"
		}
		return ""
	}, "")

	ctx, got := EnsureTraceID(ctx, "")
	if got != traceID {
		t.Fatalf("traceID = %q, want %q", got, traceID)
	}
	spanContext := trace.SpanContextFromContext(ctx)
	if spanContext.SpanID().String() != spanID {
		t.Fatalf("parent spanID = %q, want preserved %q", spanContext.SpanID().String(), spanID)
	}
}

func TestRootAndCarrierContinuity(t *testing.T) {
	old := otel.GetTracerProvider()
	recorder := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.AlwaysSample())), sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(tp)
	defer func() { otel.SetTracerProvider(old); _ = tp.Shutdown(context.Background()) }()
	for _, id := range []string{"", NewTraceID()} {
		bg := context.Background()
		ctx, root, tid := StartSpan(bg, "root", id)
		if id != "" && tid != id {
			t.Fatal("legacy ID lost")
		}
		parent := TraceParent(ctx)
		incoming, _ := ContextFromCarrier(bg, func(k string) string {
			switch k {
			case HeaderTraceID:
				return tid
			case HeaderTraceParent:
				return parent
			}
			return ""
		}, "")
		if commonlogs.TraceID(incoming) != tid {
			t.Fatal("log ID mismatch")
		}
		_, child, _ := StartSpan(incoming, "consumer", tid)
		EndSpan(child, nil)
		EndSpan(root, nil)
		spans := recorder.Ended()
		last := spans[len(spans)-1]
		prev := spans[len(spans)-2]
		if last.Parent().IsValid() || last.SpanContext().TraceID().String() != tid {
			t.Fatal("invalid root")
		}
		if !prev.Parent().IsRemote() || prev.Parent().SpanID() != last.SpanContext().SpanID() {
			t.Fatal("parent missing")
		}
		off, _ := ContextFromParent(bg, parent[:len(parent)-2]+"00", tid, "")
		_, drop, _ := StartSpan(off, "not sampled", tid)
		if drop.IsRecording() {
			t.Fatal("upstream sampling flag ignored")
		}
		drop.End()
	}
}
