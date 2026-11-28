package consul

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	api "github.com/hashicorp/consul/api"
	consulapi "github.com/hashicorp/consul/api"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/ml444/gkit/discovery"
)

type fakeAgent struct {
	services map[string]*consulapi.AgentServiceRegistration
}

func (f *fakeAgent) ServiceRegister(reg *consulapi.AgentServiceRegistration) error {
	f.services[reg.ID] = reg
	return nil
}

func (f *fakeAgent) ServiceDeregister(id string) error {
	delete(f.services, id)
	return nil
}

func (f *fakeAgent) UpdateTTL(string, string, string) error { return nil }

func (f *fakeAgent) UpdateTTLOpts(id, output, status string, q *consulapi.QueryOptions) error {
	if err := q.Context().Err(); err != nil {
		return err
	}
	return f.UpdateTTL(id, output, status)
}

type fakeHealth struct {
	entries map[string][]*consulapi.ServiceEntry
}

func (f *fakeHealth) Service(name, tag string, passingOnly bool, _ *consulapi.QueryOptions) ([]*consulapi.ServiceEntry, *consulapi.QueryMeta, error) {
	entries := f.entries[name]
	if len(entries) == 0 {
		return nil, nil, nil
	}
	return entries, nil, nil
}

func TestConsulRegistry_RegisterGetDeregister(t *testing.T) {
	agent := &fakeAgent{services: make(map[string]*consulapi.AgentServiceRegistration)}
	health := &fakeHealth{entries: make(map[string][]*consulapi.ServiceEntry)}

	reg, err := NewConsulRegistryWithAPI(agent, health, WithHealthCheck(false))
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	defer reg.Close()

	ctx := context.Background()
	meta, _ := json.Marshal(map[string]string{"env": "test"})
	health.entries["user"] = []*consulapi.ServiceEntry{{
		Service: &consulapi.AgentService{
			ID:      "ins-1",
			Service: "user",
			Address: "10.0.0.1",
			Port:    8080,
			Meta: map[string]string{
				"metadata": string(meta),
			},
		},
	}}

	ins := &discovery.ServiceInstance{
		ID: "ins-1", Name: "user", Address: "10.0.0.1", Port: 8080,
		Metadata: map[string]string{"env": "test"},
	}
	if err := reg.Register(ctx, ins); err != nil {
		t.Fatalf("register: %v", err)
	}

	instances, err := reg.GetServiceInstances(ctx, "user")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(instances) != 1 || instances[0].GetMetadata()["env"] != "test" {
		t.Fatalf("unexpected instances: %+v", instances)
	}

	instances[0] = &discovery.ServiceInstance{ID: "mutated"}
	cached, err := reg.GetServiceInstances(ctx, "user")
	if err != nil {
		t.Fatalf("get cached: %v", err)
	}
	if cached[0].GetID() != "ins-1" {
		t.Fatal("cache should not be mutated by caller")
	}

	if err := reg.Deregister(ctx, ins); err != nil {
		t.Fatalf("deregister: %v", err)
	}
	delete(health.entries, "user")
	time.Sleep(20 * time.Millisecond)
	_, err = reg.GetServiceInstances(ctx, "user")
	if !errors.Is(err, discovery.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestConsulRegistry_DeregisterInvalidatesCache(t *testing.T) {
	agent := &fakeAgent{services: make(map[string]*consulapi.AgentServiceRegistration)}
	health := &fakeHealth{entries: map[string][]*consulapi.ServiceEntry{
		"svc": {{
			Service: &consulapi.AgentService{ID: "1", Service: "svc", Address: "127.0.0.1", Port: 8080},
		}},
	}}

	reg, err := NewConsulRegistryWithAPI(agent, health, WithHealthCheck(false))
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	defer reg.Close()

	ctx := context.Background()
	if _, err := reg.GetServiceInstances(ctx, "svc"); err != nil {
		t.Fatalf("prime cache: %v", err)
	}

	health.entries["svc"] = nil
	if err := reg.Deregister(ctx, &discovery.ServiceInstance{ID: "1", Name: "svc"}); err != nil {
		t.Fatalf("deregister: %v", err)
	}

	time.Sleep(20 * time.Millisecond)
	_, err = reg.GetServiceInstances(ctx, "svc")
	if !errors.Is(err, discovery.ErrNotFound) {
		t.Fatalf("expected cache invalidation after deregister, got %v", err)
	}
}

func TestCloseAndDeregisterAreSafe(t *testing.T) {
	r, err := NewConsulRegistryWithAPI(&fakeAgent{services: make(map[string]*consulapi.AgentServiceRegistration)}, &fakeHealth{}, WithTTL(1))
	if err != nil {
		t.Fatal(err)
	}
	ins := &discovery.ServiceInstance{ID: "x", Name: "s"}
	if err = r.Register(context.Background(), ins); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
	if err = r.Deregister(context.Background(), ins); !errors.Is(err, discovery.ErrClosed) {
		t.Fatal(err)
	}
}

func TestConcurrentRegisterDeregisterClose(t *testing.T) {
	reg, err := NewConsulRegistryWithAPI(&fakeAgent{services: make(map[string]*consulapi.AgentServiceRegistration)}, &fakeHealth{}, WithHealthCheck(false))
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

func startConsulContainer(t *testing.T) (*consulapi.Client, func()) {
	t.Helper()
	ctx := context.Background()

	req := testcontainers.ContainerRequest{
		Image:        "hashicorp/consul:1.17",
		ExposedPorts: []string{"8500/tcp"},
		Cmd:          []string{"agent", "-dev", "-client=0.0.0.0"},
		WaitingFor:   wait.ForHTTP("/v1/status/leader").WithPort("8500/tcp").WithStartupTimeout(60 * time.Second),
	}

	container, err := testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: req,
		Started:          true,
	})
	if err != nil {
		t.Fatalf("start consul: %v", err)
	}

	host, err := container.Host(ctx)
	if err != nil {
		t.Fatalf("host: %v", err)
	}
	port, err := container.MappedPort(ctx, "8500/tcp")
	if err != nil {
		t.Fatalf("port: %v", err)
	}

	client, err := consulapi.NewClient(&consulapi.Config{Address: host + ":" + port.Port()})
	if err != nil {
		t.Fatalf("consul client: %v", err)
	}

	cleanup := func() {
		_ = container.Terminate(ctx)
	}
	return client, cleanup
}

func TestConsulRegistry_Integration(t *testing.T) {
	client, cleanup := startConsulContainer(t)
	defer cleanup()

	reg, err := NewConsulRegistryWithAPI(client.Agent(), client.Health(), WithHealthCheck(false))
	if err != nil {
		t.Fatalf("new registry: %v", err)
	}
	defer reg.Close()

	ctx := context.Background()
	ins := &discovery.ServiceInstance{
		ID: "ins-1", Name: "demo", Address: "127.0.0.1", Port: 8080,
	}
	if err := reg.Register(ctx, ins); err != nil {
		t.Fatalf("register: %v", err)
	}

	// Register updates health via agent; query may need a short wait for catalog.
	time.Sleep(500 * time.Millisecond)
	reg.serviceMap.Delete("demo")

	instances, err := reg.GetServiceInstances(ctx, "demo")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if len(instances) == 0 {
		t.Fatal("expected at least one instance")
	}

	if err := reg.Deregister(ctx, ins); err != nil {
		t.Fatalf("deregister: %v", err)
	}
}

type reviewBlockingAgent struct{ entered, release chan struct{} }

func (a *reviewBlockingAgent) ServiceRegister(*api.AgentServiceRegistration) error { return nil }
func (a *reviewBlockingAgent) ServiceDeregister(string) error                      { return nil }
func (a *reviewBlockingAgent) UpdateTTL(string, string, string) error {
	panic("context-free heartbeat called")
}
func (a *reviewBlockingAgent) UpdateTTLOpts(_, _, _ string, q *api.QueryOptions) error {
	close(a.entered)
	select {
	case <-q.Context().Done():
		return q.Context().Err()
	case <-a.release:
		return nil
	}
}
func TestRegressionCloseBlockedTTL(t *testing.T) {
	a := &reviewBlockingAgent{make(chan struct{}), make(chan struct{})}
	r, err := NewConsulRegistryWithAPI(a, &fakeHealth{}, WithTTL(2))
	if err != nil {
		t.Fatal(err)
	}
	r.Register(context.Background(), &discovery.ServiceInstance{ID: "1", Name: "svc"})
	<-a.entered
	done := make(chan error, 1)
	go func() { done <- r.Close() }()
	select {
	case <-done:
		close(a.release)
		return
	case <-time.After(time.Second):
		t.Error("Close blocked on uncancellable UpdateTTL")
	}
	close(a.release)
	<-done
}

type reviewLegacyAgent struct{}

func (reviewLegacyAgent) ServiceRegister(*api.AgentServiceRegistration) error { return nil }
func (reviewLegacyAgent) ServiceDeregister(string) error                      { return nil }
func (reviewLegacyAgent) UpdateTTL(string, string, string) error              { return nil }

func TestHeartbeatRejectsContextFreeAgent(t *testing.T) {
	if _, err := NewConsulRegistryWithAPI(reviewLegacyAgent{}, &fakeHealth{}); err != ErrContextUnsupported {
		t.Fatalf("expected context validation error, got %v", err)
	}
	r, err := NewConsulRegistryWithAPI(reviewLegacyAgent{}, &fakeHealth{}, WithHealthCheck(false))
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Close(); err != nil {
		t.Fatal(err)
	}
}
