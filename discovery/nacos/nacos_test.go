package nacos

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"

	"github.com/ml444/gkit/discovery"
)

type fakeNamingClient struct {
	instances map[string][]model.Instance
}

func (f *fakeNamingClient) RegisterInstance(param vo.RegisterInstanceParam) (bool, error) {
	f.instances[param.ServiceName] = append(f.instances[param.ServiceName], model.Instance{
		Ip:       param.Ip,
		Port:     param.Port,
		Metadata: param.Metadata,
	})
	return true, nil
}

func (f *fakeNamingClient) DeregisterInstance(param vo.DeregisterInstanceParam) (bool, error) {
	list := f.instances[param.ServiceName]
	remaining := make([]model.Instance, 0, len(list))
	for _, ins := range list {
		if ins.Ip != param.Ip || ins.Port != param.Port {
			remaining = append(remaining, ins)
		}
	}
	f.instances[param.ServiceName] = remaining
	return true, nil
}

func (f *fakeNamingClient) SelectInstances(param vo.SelectInstancesParam) ([]model.Instance, error) {
	return f.instances[param.ServiceName], nil
}

func (f *fakeNamingClient) Subscribe(param *vo.SubscribeParam) error {
	if param.SubscribeCallback != nil {
		param.SubscribeCallback(f.instances[param.ServiceName], nil)
	}
	return nil
}

func TestNacosRegistry_RegisterGetDeregister(t *testing.T) {
	client := &fakeNamingClient{instances: make(map[string][]model.Instance)}
	reg, err := newNacosRegistry(client)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	defer reg.Close()

	ctx := context.Background()
	ins := &discovery.ServiceInstance{
		ID: "1", Name: "order", Address: "127.0.0.1", Port: 8080,
		Metadata: map[string]string{"zone": "a"},
	}
	if err := reg.Register(ctx, ins); err != nil {
		t.Fatalf("register: %v", err)
	}

	instances, err := reg.GetServiceInstances(ctx, "order")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(instances) != 1 || instances[0].GetID() != "127.0.0.1:8080" {
		t.Fatalf("unexpected instances: %+v", instances)
	}

	if err := reg.Deregister(ctx, ins); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	_, err = reg.GetServiceInstances(ctx, "order")
	if !errors.Is(err, discovery.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestNacosRegistry_SubscribeUpdatesCache(t *testing.T) {
	client := &fakeNamingClient{instances: map[string][]model.Instance{
		"pay": {{Ip: "10.0.0.2", Port: 9000}},
	}}
	reg, err := newNacosRegistry(client)
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	defer reg.Close()

	if err := reg.Subscribe("pay", nil); err != nil {
		t.Fatalf("subscribe: %v", err)
	}

	instances, err := reg.GetServiceInstances(context.Background(), "pay")
	if err != nil {
		t.Fatalf("get cached: %v", err)
	}
	if len(instances) != 1 || instances[0].GetAddress() != "10.0.0.2" {
		t.Fatalf("unexpected instances: %+v", instances)
	}
}

type subscribedClient struct {
	fakeNamingClient
	unsubscribed int
}

func (c *subscribedClient) Unsubscribe(*vo.SubscribeParam) error { c.unsubscribed++; return nil }
func TestCloseUnsubscribesAndRejectsDeregister(t *testing.T) {
	c := &subscribedClient{fakeNamingClient: fakeNamingClient{instances: make(map[string][]model.Instance)}}
	r, err := newNacosRegistry(c)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Subscribe("svc", nil); err != nil {
		t.Fatal(err)
	}
	_ = r.Close()
	_ = r.Close()
	if c.unsubscribed != 1 {
		t.Fatal(c.unsubscribed)
	}
	if err = r.Deregister(context.Background(), &discovery.ServiceInstance{ID: "x"}); !errors.Is(err, discovery.ErrClosed) {
		t.Fatal(err)
	}
}

func TestConcurrentRegisterDeregisterClose(t *testing.T) {
	reg, err := newNacosRegistry(&fakeNamingClient{instances: make(map[string][]model.Instance)})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	ins := &discovery.ServiceInstance{ID: "race", Name: "svc"}
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = reg.Register(context.Background(), ins)
			_ = reg.Deregister(context.Background(), ins)
		}()
	}
	wg.Add(1)
	go func() { defer wg.Done(); _ = reg.Close() }()
	wg.Wait()
	_ = reg.Close()
}

func TestSubscriptionListenerCanCloseRegistry(t *testing.T) {
	client := &subscribedClient{fakeNamingClient: fakeNamingClient{instances: make(map[string][]model.Instance)}}
	reg, err := newNacosRegistry(client)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- reg.Subscribe("svc", func([]discovery.ServiceInstancer) { _ = reg.Close() }) }()
	select {
	case err := <-done:
		if !errors.Is(err, discovery.ErrClosed) {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("listener deadlocked registry close")
	}
}

type reviewCloser struct {
	fakeNamingClient
	closes atomic.Int32
}

type reviewFailedSubscription struct {
	subscribedClient
	err error
}

func (c *reviewFailedSubscription) Subscribe(*vo.SubscribeParam) error { return c.err }

func TestFailedSubscriptionIsUnsubscribed(t *testing.T) {
	want := errors.New("subscribe failed after callback registration")
	c := &reviewFailedSubscription{err: want}
	r, err := newNacosRegistry(c)
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Subscribe("svc", nil); !errors.Is(err, want) {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if c.unsubscribed != 1 {
		t.Fatalf("failed subscription cleanup calls=%d", c.unsubscribed)
	}
}

func (c *reviewCloser) CloseClient() { c.closes.Add(1) }
func TestRegressionCloseSDK(t *testing.T) {
	c := &reviewCloser{}
	r, _ := newNacosRegistry(c)
	r.Close()
	r.Close()
	if c.closes.Load() != 1 {
		t.Fatalf("SDK CloseClient calls=%d, want 1", c.closes.Load())
	}
}

func TestBorrowedSDKStaysOpen(t *testing.T) {
	c := &reviewCloser{}
	r, err := newNacosRegistry(c, WithClientOwnership(false))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if c.closes.Load() != 0 {
		t.Fatal("closed caller-owned SDK")
	}
}

type reviewSubRace struct {
	fakeNamingClient
	entered, release chan struct{}
	once             sync.Once
	read             atomic.Int32
}

func (c *reviewSubRace) Subscribe(p *vo.SubscribeParam) error {
	close(c.entered)
	<-c.release
	p.GroupName = "DEFAULT_GROUP"
	return nil
}
func (c *reviewSubRace) CloseClient() { c.once.Do(func() { close(c.release) }) }
func (c *reviewSubRace) Unsubscribe(p *vo.SubscribeParam) error {
	c.read.Store(int32(len(p.GroupName)))
	return nil
}
func TestRegressionSubscribeCloseRace(t *testing.T) {
	c := &reviewSubRace{entered: make(chan struct{}), release: make(chan struct{})}
	r, _ := newNacosRegistry(c)
	done := make(chan error, 1)
	go func() { done <- r.Subscribe("svc", nil) }()
	<-c.entered
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Fatal("subscription completed after close")
	}
	if c.read.Load() != int32(len("DEFAULT_GROUP")) {
		t.Fatal("SDK parameter was read before Subscribe completed")
	}
}
