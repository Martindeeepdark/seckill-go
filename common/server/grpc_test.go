package server

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
)

// 修复前循环调用 kratosgrpc.UnaryInterceptor(i)，后一个会覆盖前一个；
// 本测试用真实的 gRPC 调用验证全部拦截器都挂上了
func TestGRPCServerRegistersAllInterceptors(t *testing.T) {
	var first, second atomic.Int32
	srv := NewGRPCServer("127.0.0.1:0", nil,
		func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			first.Add(1)
			return handler(ctx, req)
		},
		func(ctx context.Context, req any, _ *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
			second.Add(1)
			return handler(ctx, req)
		},
	)

	// kratos server 自带 grpc 健康检查服务，直接用它验证拦截器链
	startErr := make(chan error, 1)
	go func() { startErr <- srv.Start() }()
	t.Cleanup(func() {
		_ = srv.Stop(context.Background())
		<-startErr
	})

	// 等待监听就绪并拨号
	target := ""
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ep, err := srv.server.Endpoint(); err == nil && ep != nil {
			target = ep.Host
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if target == "" {
		t.Fatal("server endpoint not ready")
	}

	conn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{}); err != nil {
		t.Fatalf("health check: %v", err)
	}

	if first.Load() == 0 {
		t.Fatal("第一个拦截器未执行：被后续 UnaryInterceptor 覆盖")
	}
	if second.Load() == 0 {
		t.Fatal("第二个拦截器未执行")
	}
}
