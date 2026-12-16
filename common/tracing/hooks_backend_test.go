package tracing

import (
	"context"
	"strconv"
	"testing"
)

// recordingSpan 记录 Finish 收到的错误和属性，用于断言 span 的最终状态
type recordingSpan struct {
	name     string
	err      error
	finished bool
	attrs    map[string]string
}

func (s *recordingSpan) Finish(err error) { s.err = err; s.finished = true }
func (s *recordingSpan) String(k, v string) { s.attrs[k] = v }
func (s *recordingSpan) Int(k string, v int64) {
	s.attrs[k] = strconv.FormatInt(v, 10)
}

// recordingBackend 注入测试驱动，捕获每次 StartSpan 产生的 span
type recordingBackend struct{ spans []*recordingSpan }

func (b *recordingBackend) bind(ctx context.Context, _ string) context.Context { return ctx }
func (b *recordingBackend) extract(ctx context.Context, _ string) context.Context {
	return ctx
}
func (b *recordingBackend) id(context.Context) string     { return "" }
func (b *recordingBackend) parent(context.Context) string { return "" }
func (b *recordingBackend) start(ctx context.Context, name string, _ Kind) (context.Context, Span) {
	s := &recordingSpan{name: name, attrs: map[string]string{}}
	b.spans = append(b.spans, s)
	return ctx, s
}

// installRecordingBackend 替换全局驱动，测试结束后还原
func installRecordingBackend(t *testing.T) *recordingBackend {
	t.Helper()
	b := &recordingBackend{}
	previous := active
	active = b
	t.Cleanup(func() { active = previous })
	return b
}
