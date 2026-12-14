// Package tracing transports correlation headers. Recording is optional.
package tracing

import (
	"context"
	"encoding/hex"
	"strings"

	commonlogs "github.com/Martindeeepdark/go-common/logs"
	"seckill-common/requestid"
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

type parentKey struct{}

func NewTraceID() string { return requestid.New() }

func NormalizeTraceID(id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if len(id) != 32 || id == "00000000000000000000000000000000" {
		return ""
	}
	if _, err := hex.DecodeString(id); err != nil {
		return ""
	}
	return id
}

// Validate the fixed fields of W3C version 00 without depending on a tracer.
func traceIDFromTraceParent(h string) string {
	if len(h) != 55 || h[:3] != "00-" || h[35] != '-' || h[52] != '-' || h[36:52] == "0000000000000000" || strings.ToLower(h) != h {
		return ""
	}
	if _, err := hex.DecodeString(h[36:52] + h[53:]); err != nil {
		return ""
	}
	return NormalizeTraceID(h[3:35])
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
	parent = strings.TrimSpace(parent)
	if id := traceIDFromTraceParent(parent); id != "" && (customID == "" || id == customID) {
		ctx = WithTraceID(ctx, id)
		ctx = context.WithValue(ctx, parentKey{}, parent)
		if active != nil {
			ctx = active.extract(ctx, parent)
		}
		return ctx, id
	}
	if customID != "" {
		return WithTraceID(ctx, customID), customID
	}
	return EnsureTraceID(ctx, fallback)
}

func WithTraceID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	id = NormalizeTraceID(id)
	if id == "" {
		return ctx
	}
	ctx = commonlogs.WithTraceID(context.WithValue(ctx, traceIDKey{}, id), id)
	if active != nil {
		return active.bind(ctx, id)
	}
	return ctx
}

func TraceID(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if id, _ := ctx.Value(traceIDKey{}).(string); id != "" {
		return id
	}
	if active != nil {
		return active.id(ctx)
	}
	return ""
}

func TraceParent(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if active != nil {
		return active.parent(ctx)
	}
	parent, _ := ctx.Value(parentKey{}).(string)
	if traceIDFromTraceParent(parent) != TraceID(ctx) {
		return ""
	}
	return parent
}

func EnsureTraceID(ctx context.Context, id string) (context.Context, string) {
	id = NormalizeTraceID(id)
	current := TraceID(ctx)
	if current != "" && (id == "" || id == current) {
		return ctx, current
	}
	if id == "" {
		id = NewTraceID()
	}
	return WithTraceID(ctx, id), id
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
