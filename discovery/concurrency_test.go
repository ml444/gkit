package discovery

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type blockingRegistry struct {
	DefaultRegistry
	started, release chan struct{}
}

func (r *blockingRegistry) GetServiceInstances(ctx context.Context, _ string) ([]ServiceInstancer, error) {
	close(r.started)
	select {
	case <-r.release:
		return instances("a"), nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestSingleflightWaiterCanCancel(t *testing.T) {
	r := &blockingRegistry{started: make(chan struct{}), release: make(chan struct{})}
	c := NewDiscoveryClient(r)
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.GetAllInstances(context.Background(), "svc") }()
	<-r.started
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := c.GetAllInstances(ctx, "svc"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	close(r.release)
	<-done
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 100 {
				c.ClearCache()
				c.storeCache("svc", instances("a"))
				_, _ = c.getInstancesFromCache("svc")
			}
		}()
	}
	wg.Wait()
}
func TestLeastConnectionsServiceIsolation(t *testing.T) {
	lb := NewLeastConnectionsLoadBalancer()
	a := &ServiceInstance{Name: "a", ID: "same"}
	b := &ServiceInstance{Name: "b", ID: "same"}
	_, _ = lb.Select(context.Background(), []ServiceInstancer{a})
	_, _ = lb.Select(context.Background(), []ServiceInstancer{b})
	lb.Update(context.Background(), b, true)
	if lb.connections[loadKey(a)] != 1 || lb.connections[loadKey(b)] != 0 {
		t.Fatal("cross-service accounting")
	}
}

func BenchmarkDiscoveryCacheHit(b *testing.B) {
	c := NewDiscoveryClient(NewDefaultRegistry())
	c.storeCache("svc", instances("a", "b"))
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := c.GetServiceInstance(context.Background(), "svc"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
