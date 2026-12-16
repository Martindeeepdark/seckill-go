package tracing

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestConsumeSuccessMarksSpanSucceeded(t *testing.T) {
	b := installRecordingBackend(t)
	err := Consume(context.Background(), "job.ok", time.Time{}, "body", func(_ context.Context, _ string) error {
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	s := b.spans[len(b.spans)-1]
	if !s.finished || s.err != nil {
		t.Fatalf("span not finished successfully: finished=%v err=%v", s.finished, s.err)
	}
	if s.attrs["job.outcome"] != "succeeded" {
		t.Fatalf("outcome = %q, want succeeded", s.attrs["job.outcome"])
	}
}

func TestConsumeErrorMarksSpanFailed(t *testing.T) {
	b := installRecordingBackend(t)
	sentinel := errors.New("boom")
	err := Consume(context.Background(), "job.err", time.Time{}, 1, func(_ context.Context, _ int) error {
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("handler error changed: %v", err)
	}
	s := b.spans[len(b.spans)-1]
	if !s.finished || !errors.Is(s.err, sentinel) {
		t.Fatalf("span should finish with handler error: finished=%v err=%v", s.finished, s.err)
	}
	if s.attrs["job.outcome"] != "failed" {
		t.Fatalf("outcome = %q, want failed", s.attrs["job.outcome"])
	}
}

// handler panic 时：span 必须以失败结束，panic 原样上抛
func TestConsumePanicMarksSpanFailedAndRethrows(t *testing.T) {
	b := installRecordingBackend(t)
	defer func() {
		r := recover()
		if r != "kapow" {
			t.Fatalf("panic value changed: %v", r)
		}
		s := b.spans[len(b.spans)-1]
		if !s.finished || s.err == nil || !strings.Contains(s.err.Error(), "consume panic") {
			t.Fatalf("span should finish failed on panic: finished=%v err=%v", s.finished, s.err)
		}
		if s.attrs["job.outcome"] != "failed" {
			t.Fatalf("outcome = %q, want failed", s.attrs["job.outcome"])
		}
	}()
	_ = Consume(context.Background(), "job.panic", time.Time{}, 1, func(_ context.Context, _ int) error {
		panic("kapow")
	})
}

// go-common queue 的超时语义：上下文已因超时中断而 handler 返回 nil，
// Job 记失败，span 不能报成功
func TestConsumeTimeoutWithNilReturnMarksSpanFailed(t *testing.T) {
	b := installRecordingBackend(t)
	timeoutErr := errors.New("queue: execution timed out")
	ctx, cancel := context.WithTimeoutCause(context.Background(), time.Millisecond, timeoutErr)
	defer cancel()
	time.Sleep(2 * time.Millisecond)

	err := Consume(ctx, "job.timeout", time.Time{}, 1, func(_ context.Context, _ int) error {
		return nil
	})
	if !errors.Is(err, timeoutErr) {
		t.Fatalf("expected timeout cause, got: %v", err)
	}
	s := b.spans[len(b.spans)-1]
	if !s.finished || !errors.Is(s.err, timeoutErr) {
		t.Fatalf("span should finish with timeout cause: finished=%v err=%v", s.finished, s.err)
	}
	if s.attrs["job.outcome"] != "failed" {
		t.Fatalf("outcome = %q, want failed", s.attrs["job.outcome"])
	}
}

func TestPrepareWorkerPanicMarksSpanFailedAndRethrows(t *testing.T) {
	b := installRecordingBackend(t)
	defer func() {
		r := recover()
		if r != 42 {
			t.Fatalf("panic value changed: %v", r)
		}
		s := b.spans[len(b.spans)-1]
		if !s.finished || s.err == nil || !strings.Contains(s.err.Error(), "worker panic") {
			t.Fatalf("span should finish failed on panic: finished=%v err=%v", s.finished, s.err)
		}
	}()
	run := PrepareWorker(context.Background())
	_ = run(context.Background(), func(context.Context) error {
		panic(42)
	})
}
