// Package tracing 提供分布式链路追踪功能
package tracing

import (
	"context"
	cryptorand "crypto/rand"
	"crypto/sha256"
	"fmt"
	"strings"
	"time"

	commonlogs "github.com/Martindeeepdark/go-common/logs"
	commontrace "github.com/Martindeeepdark/go-common/trace/otel"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	// HeaderTraceID 自定义追踪 ID 头
	HeaderTraceID = "X-Trace-Id"
	// HeaderRequestID 请求 ID 头
	HeaderRequestID = "X-Request-Id"
	// HeaderTraceParent W3C traceparent 头
	HeaderTraceParent = "traceparent"
	// HeaderB3TraceID B3 追踪 ID 头
	HeaderB3TraceID = "X-B3-TraceId"
	// MetadataTraceID gRPC 元数据追踪 ID 键
	MetadataTraceID = "x-trace-id"
	// MetadataRequestID gRPC 元数据请求 ID 键
	MetadataRequestID = "x-request-id"
	// TraceIDKey 上下文中追踪 ID 的键
	TraceIDKey = "traceId"
)

type traceIDKey struct{}

// NewTraceID 生成新的追踪 ID
// 使用加密随机数生成 W3C 标准的 16 字节追踪 ID
func NewTraceID() string {
	var b [16]byte
	if _, err := cryptorand.Read(b[:]); err != nil {
		// 随机数生成失败时，使用时间戳回退方案
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d", time.Now().UnixNano())))
		copy(b[:], sum[:16])
	}
	traceID := trace.TraceID(b)
	if !traceID.IsValid() {
		return NewTraceID()
	}
	return traceID.String()
}

// NormalizeTraceID 规范化追踪 ID
// 转换为小写并验证格式
func NormalizeTraceID(traceID string) string {
	traceID = strings.ToLower(strings.TrimSpace(traceID))
	if traceID == "" {
		return ""
	}
	value, err := trace.TraceIDFromHex(traceID)
	if err != nil || !value.IsValid() {
		return ""
	}
	return value.String()
}

// TraceIDFromCarrier 从载体（如 HTTP 头）中提取追踪 ID
// 支持多种追踪头格式：自定义、W3C traceparent、B3
func TraceIDFromCarrier(get func(string) string) string {
	if get == nil {
		return ""
	}
	// 优先检查自定义头
	for _, key := range []string{
		HeaderTraceID,
		MetadataTraceID,
		TraceIDKey,
		HeaderRequestID,
		MetadataRequestID,
	} {
		if traceID := NormalizeTraceID(get(key)); traceID != "" {
			return traceID
		}
	}
	// 其次检查 W3C traceparent
	if traceID := traceIDFromTraceParent(get(HeaderTraceParent)); traceID != "" {
		return traceID
	}
	// 最后检查 B3
	if traceID := NormalizeTraceID(get(HeaderB3TraceID)); traceID != "" {
		return traceID
	}
	return ""
}

// ContextFromCarrier 从 HTTP header、gRPC metadata 或 MQ header 中恢复 trace 上下文。
// 同一条链路优先继承完整的 W3C 父节点。冲突时保留既有自定义 ID 的优先级。
func ContextFromCarrier(ctx context.Context, get func(string) string, fallbackTraceID string) (context.Context, string) {
	if get == nil {
		return EnsureTraceID(ctx, fallbackTraceID)
	}
	id := customTraceIDFromCarrier(get)
	if id == "" {
		if b3 := NormalizeTraceID(get(HeaderB3TraceID)); b3 != "" {
			fallbackTraceID = b3
		}
	}
	return ContextFromParent(ctx, get(HeaderTraceParent), id, fallbackTraceID)
}

// ContextFromParent 仅跨异步边界传递追踪信息，工作协程仍受自身生命周期控制。
func ContextFromParent(ctx context.Context, parent, customID, fallback string) (context.Context, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	customID = NormalizeTraceID(customID)
	if sc := spanContextFromTraceParent(parent); sc.IsValid() && (customID == "" || sc.TraceID().String() == customID) {
		ctx = trace.ContextWithRemoteSpanContext(ctx, sc)
		return WithTraceID(ctx, sc.TraceID().String()), sc.TraceID().String()
	}
	if customID != "" {
		return WithTraceID(ctx, customID), customID
	}
	return EnsureTraceID(ctx, fallback)
}

// WithTraceID 将追踪 ID 添加到上下文中
// 同时设置 OpenTelemetry 的 SpanContext 和标准 logs key
func WithTraceID(ctx context.Context, traceID string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	traceID = NormalizeTraceID(traceID)
	if traceID == "" {
		return ctx
	}

	// 1. 设置私有 key（用于当前包的 TraceID() 函数）
	ctx = context.WithValue(ctx, traceIDKey{}, traceID)

	// 2. 设置标准 logs key（供 commonlogs 使用）
	ctx = commonlogs.WithTraceID(ctx, traceID)

	// 只有 Trace ID 时由 SDK 创建根 span。伪造远端父节点会导致 Jaeger 报缺失父节点。
	// 已经恢复完整上下文时保留原有 span ID 和采样决定。
	if sc := trace.SpanContextFromContext(ctx); sc.HasTraceID() && sc.TraceID().String() == traceID {
		return ctx
	}
	tid, _ := trace.TraceIDFromHex(traceID)
	return trace.ContextWithSpanContext(ctx, trace.NewSpanContext(trace.SpanContextConfig{TraceID: tid}))
}

// TraceID 从上下文中获取追踪 ID
// 优先从自定义键获取，其次从 OpenTelemetry 获取
func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if traceID, ok := ctx.Value(traceIDKey{}).(string); ok {
		if traceID = NormalizeTraceID(traceID); traceID != "" {
			return traceID
		}
	}
	if traceID := NormalizeTraceID(commontrace.TraceID(ctx)); traceID != "" {
		return traceID
	}
	span := trace.SpanFromContext(ctx)
	if span.SpanContext().HasTraceID() {
		return span.SpanContext().TraceID().String()
	}
	return ""
}

// TraceParent 生成 W3C traceparent 头值
// 格式：00-{traceID}-{spanID}-{flags}
func TraceParent(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	spanContext := trace.SpanFromContext(ctx).SpanContext()
	if !spanContext.HasTraceID() || !spanContext.HasSpanID() {
		return ""
	}
	flags := "00"
	if spanContext.TraceFlags()&trace.FlagsSampled == trace.FlagsSampled {
		flags = "01"
	}
	return fmt.Sprintf("00-%s-%s-%s", spanContext.TraceID().String(), spanContext.SpanID().String(), flags)
}

// EnsureTraceID 确保上下文中存在追踪 ID
// 如果不存在则生成新的
func EnsureTraceID(ctx context.Context, traceID string) (context.Context, string) {
	if ctx == nil {
		ctx = context.Background()
	}
	traceID = NormalizeTraceID(traceID)
	if traceID == "" {
		if existing := TraceID(ctx); existing != "" {
			if stored, ok := ctx.Value(traceIDKey{}).(string); !ok || NormalizeTraceID(stored) != existing {
				ctx = context.WithValue(ctx, traceIDKey{}, existing)
			}
			return ctx, existing
		}
		traceID = NewTraceID()
	}
	if existing := TraceID(ctx); existing == traceID {
		if stored, ok := ctx.Value(traceIDKey{}).(string); !ok || NormalizeTraceID(stored) != traceID {
			ctx = context.WithValue(ctx, traceIDKey{}, traceID)
		}
		return ctx, traceID
	}
	return WithTraceID(ctx, traceID), traceID
}

// StartSpan 创建新的追踪 span
// 返回带有 span 的上下文、span 实例和追踪 ID
func StartSpan(ctx context.Context, name string, incomingTraceID string, opts ...trace.SpanStartOption) (context.Context, trace.Span, string) {
	ctx, traceID := EnsureTraceID(ctx, incomingTraceID)
	ctx, span := otel.Tracer("seckill").Start(ctx, name, opts...)
	if spanTraceID := TraceID(ctx); spanTraceID != "" {
		traceID = spanTraceID
		ctx = context.WithValue(ctx, traceIDKey{}, traceID)
	}
	return ctx, span, traceID
}

// traceIDFromTraceParent 从 W3C traceparent 头中提取追踪 ID
func traceIDFromTraceParent(header string) string {
	spanContext := spanContextFromTraceParent(header)
	if !spanContext.IsValid() {
		return ""
	}
	return spanContext.TraceID().String()
}

func customTraceIDFromCarrier(get func(string) string) string {
	for _, key := range []string{
		HeaderTraceID,
		MetadataTraceID,
		TraceIDKey,
		HeaderRequestID,
		MetadataRequestID,
	} {
		if traceID := NormalizeTraceID(get(key)); traceID != "" {
			return traceID
		}
	}
	return ""
}

func spanContextFromTraceParent(header string) trace.SpanContext {
	if header == "" {
		return trace.SpanContext{}
	}
	ctx := propagation.TraceContext{}.Extract(context.Background(), propagation.MapCarrier{HeaderTraceParent: strings.TrimSpace(header)})
	return trace.SpanContextFromContext(ctx)
}

// EndSpan 结束 span
// 如果有错误，记录错误并设置状态
func EndSpan(span trace.Span, err error) {
	if span == nil {
		return
	}
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
	}
	span.End()
}
