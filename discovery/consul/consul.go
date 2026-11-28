package consul

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	consulapi "github.com/hashicorp/consul/api"

	"github.com/ml444/gkit/discovery"
)

var ErrContextUnsupported = errors.New("consul: TTL health checks require an agent with UpdateTTLOpts context support")
var _ discovery.ServiceRegistry = (*ConsulRegistry)(nil)

type agentAPI interface {
	ServiceRegister(*consulapi.AgentServiceRegistration) error
	ServiceDeregister(string) error
	UpdateTTL(string, string, string) error
}

type healthAPI interface {
	Service(string, string, bool, *consulapi.QueryOptions) ([]*consulapi.ServiceEntry, *consulapi.QueryMeta, error)
}

// ConsulRegistry implements discovery.ServiceRegistry using Consul
type ConsulRegistry struct {
	agent       agentAPI
	health      healthAPI
	serviceMap  sync.Map
	opMu        sync.Mutex
	wg          sync.WaitGroup
	healthCheck bool
	ttl         int
	cacheTTL    time.Duration
	ttlCancels  sync.Map
	closeOnce   sync.Once
	closed      chan struct{}
	ctx         context.Context
	cancel      context.CancelFunc
}

// cacheEntry holds cached instances with an expiry so stale entries are
// refetched from Consul instead of being served forever.
type cacheEntry struct {
	instances []discovery.ServiceInstancer
	expireAt  time.Time
}

type ConsulRegistryOption func(*ConsulRegistry)

func WithHealthCheck(enable bool) ConsulRegistryOption {
	return func(r *ConsulRegistry) {
		r.healthCheck = enable
	}
}

func WithTTL(ttl int) ConsulRegistryOption {
	return func(r *ConsulRegistry) {
		r.ttl = ttl
	}
}

// WithCacheTTL sets how long discovered instances are cached locally before
// being refetched from Consul. A value <= 0 disables caching (always query).
func WithCacheTTL(d time.Duration) ConsulRegistryOption {
	return func(r *ConsulRegistry) {
		r.cacheTTL = d
	}
}

func NewConsulRegistry(config *consulapi.Config, options ...ConsulRegistryOption) (*ConsulRegistry, error) {
	client, err := consulapi.NewClient(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create consul client: %w", err)
	}
	return NewConsulRegistryWithAPI(client.Agent(), client.Health(), options...)
}

// NewConsulRegistryWithAPI accepts an injected agent. TTL health checks require
// UpdateTTLOpts so heartbeat requests can be cancelled during shutdown. The
// standard Consul SDK agent implements this method.
func NewConsulRegistryWithAPI(agent agentAPI, health healthAPI, options ...ConsulRegistryOption) (*ConsulRegistry, error) {
	registry := &ConsulRegistry{
		agent:  agent,
		health: health,

		healthCheck: true,
		ttl:         60,
		cacheTTL:    10 * time.Second,
		closed:      make(chan struct{}),
	}

	for _, option := range options {
		option(registry)
	}

	if registry.ttl <= 0 {
		return nil, fmt.Errorf("consul: TTL must be positive")
	}
	// A context-free heartbeat cannot be interrupted during Close. Reject it
	// rather than silently leaking a blocked heartbeat or hanging shutdown.
	if registry.healthCheck {
		if _, ok := agent.(ttlAgentWithContext); !ok {
			return nil, ErrContextUnsupported
		}
	}
	registry.ctx, registry.cancel = context.WithCancel(context.Background())
	return registry, nil
}

func copyInstances(instances []discovery.ServiceInstancer) []discovery.ServiceInstancer {
	result := make([]discovery.ServiceInstancer, len(instances))
	copy(result, instances)
	return result
}

func (r *ConsulRegistry) Register(ctx context.Context, instance discovery.ServiceInstancer) error {
	ctx, cancel := r.operation(ctx)
	defer cancel()
	r.opMu.Lock()
	defer r.opMu.Unlock()
	select {
	case <-r.closed:
		return discovery.ErrClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	service := &consulapi.AgentServiceRegistration{
		ID:      instance.GetID(),
		Name:    instance.GetName(),
		Address: instance.GetAddress(),
		Port:    instance.GetPort(),
	}

	if instance.GetMetadata() != nil {
		metaData, err := json.Marshal(instance.GetMetadata())
		if err == nil {
			service.Meta = map[string]string{
				"metadata": string(metaData),
			}
		}
	}

	if r.healthCheck {
		service.Check = &consulapi.AgentServiceCheck{
			TTL:                            fmt.Sprintf("%ds", r.ttl),
			DeregisterCriticalServiceAfter: fmt.Sprintf("%ds", r.ttl*2),
		}
	}

	if err := r.register(ctx, service); err != nil {
		return fmt.Errorf("failed to register service: %w", err)
	}

	if r.healthCheck {
		r.startTTLPings(instance.GetID())
	}

	r.serviceMap.Delete(instance.GetName())
	return nil
}

func (r *ConsulRegistry) Deregister(ctx context.Context, instance discovery.ServiceInstancer) error {
	ctx, cancel := r.operation(ctx)
	defer cancel()
	r.opMu.Lock()
	defer r.opMu.Unlock()
	select {
	case <-r.closed:
		return discovery.ErrClosed
	default:
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	if cancel, ok := r.ttlCancels.LoadAndDelete(instance.GetID()); ok {
		worker := cancel.(*ttlWorker)
		worker.cancel()
		<-worker.done
	}

	if err := r.deregister(ctx, instance.GetID()); err != nil {
		return fmt.Errorf("failed to deregister service: %w", err)
	}

	r.serviceMap.Delete(instance.GetName())

	return nil
}

func (r *ConsulRegistry) GetServiceInstances(ctx context.Context, serviceName string) ([]discovery.ServiceInstancer, error) {
	ctx, cancel := r.operation(ctx)
	defer cancel()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if v, ok := r.serviceMap.Load(serviceName); ok {
		if entry, ok := v.(*cacheEntry); ok && r.cacheTTL > 0 && time.Now().Before(entry.expireAt) {
			return copyInstances(entry.instances), nil
		}
	}

	services, _, err := r.health.Service(serviceName, "", true, (&consulapi.QueryOptions{}).WithContext(ctx))
	if err != nil {
		return nil, fmt.Errorf("failed to get service instances: %w", err)
	}

	if len(services) == 0 {
		// Drop any stale cache entry so we do not keep serving removed instances.
		r.serviceMap.Delete(serviceName)
		return nil, discovery.ErrNotFound
	}

	instances := make([]discovery.ServiceInstancer, 0, len(services))
	for _, service := range services {
		var metadata map[string]string
		if metaStr, ok := service.Service.Meta["metadata"]; ok {
			_ = json.Unmarshal([]byte(metaStr), &metadata)
		}

		instances = append(instances, &discovery.ServiceInstance{
			ID:       service.Service.ID,
			Name:     service.Service.Service,
			Address:  service.Service.Address,
			Port:     service.Service.Port,
			Metadata: metadata,
		})
	}

	if r.cacheTTL > 0 {
		r.serviceMap.Store(serviceName, &cacheEntry{
			instances: instances,
			expireAt:  time.Now().Add(r.cacheTTL),
		})
	}
	return copyInstances(instances), nil
}

func (r *ConsulRegistry) Close() error {
	r.closeOnce.Do(func() {
		r.cancel()
		close(r.closed)
		r.opMu.Lock()
		defer r.opMu.Unlock()
		r.ttlCancels.Range(func(key, value any) bool { value.(*ttlWorker).cancel(); r.ttlCancels.Delete(key); return true })
		r.wg.Wait()
	})
	return nil
}

type ttlWorker struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *ConsulRegistry) startTTLPings(serviceID string) {
	if old, ok := r.ttlCancels.LoadAndDelete(serviceID); ok {
		w := old.(*ttlWorker)
		w.cancel()
		<-w.done
	}
	ctx, cancel := context.WithCancel(r.ctx)
	w := &ttlWorker{cancel, make(chan struct{})}
	r.ttlCancels.Store(serviceID, w)
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer close(w.done)
		ticker := time.NewTicker(time.Duration(r.ttl) * time.Second / 2)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-r.closed:
				return
			case <-ticker.C:
				call, cancel := context.WithTimeout(ctx, 5*time.Second)
				_ = r.agent.(ttlAgentWithContext).UpdateTTLOpts(fmt.Sprintf("service:%s", serviceID), "", "passing", (&consulapi.QueryOptions{}).WithContext(call))
				cancel()
			}
		}
	}()
}

type ttlAgentWithContext interface {
	UpdateTTLOpts(string, string, string, *consulapi.QueryOptions) error
}

func (r *ConsulRegistry) operation(ctx context.Context) (context.Context, func()) {
	call, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	return call, func() { stop(); cancel() }
}

func (r *ConsulRegistry) register(ctx context.Context, service *consulapi.AgentServiceRegistration) error {
	if agent, ok := r.agent.(interface {
		ServiceRegisterOpts(*consulapi.AgentServiceRegistration, consulapi.ServiceRegisterOpts) error
	}); ok {
		return agent.ServiceRegisterOpts(service, (consulapi.ServiceRegisterOpts{}).WithContext(ctx))
	}
	return r.agent.ServiceRegister(service)
}

func (r *ConsulRegistry) deregister(ctx context.Context, id string) error {
	if agent, ok := r.agent.(interface {
		ServiceDeregisterOpts(string, *consulapi.QueryOptions) error
	}); ok {
		return agent.ServiceDeregisterOpts(id, (&consulapi.QueryOptions{}).WithContext(ctx))
	}
	return r.agent.ServiceDeregister(id)
}
