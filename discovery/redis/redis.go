package redis

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/ml444/gkit/discovery"
	"github.com/redis/go-redis/v9"
)

var _ discovery.ServiceRegistry = (*RedisRegistry)(nil)

type RedisRegistry struct {
	client     redis.UniversalClient
	addr       string
	serviceTTL int64
	prefix     string
	serviceMap sync.Map
	closeCh    chan struct{}
	closeOnce  sync.Once
	wg         sync.WaitGroup
	renewals   sync.Map
	opMu       sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	closeErr   error
}

type RedisRegistryOption func(*RedisRegistry)

func WithTTL(ttl int64) RedisRegistryOption {
	return func(r *RedisRegistry) {
		r.serviceTTL = ttl
	}
}

func WithPrefix(prefix string) RedisRegistryOption {
	return func(r *RedisRegistry) {
		r.prefix = prefix
	}
}

func WithAddr(addr string) RedisRegistryOption {
	return func(r *RedisRegistry) {
		r.addr = addr
	}
}

func WithClient(client redis.UniversalClient) RedisRegistryOption {
	return func(r *RedisRegistry) {
		r.client = client
	}
}

func newRedisRegistry(options ...RedisRegistryOption) (*RedisRegistry, error) {
	registry := &RedisRegistry{
		serviceTTL: 60,
		prefix:     "gkit:services",
		addr:       "localhost:6379",
		closeCh:    make(chan struct{}),
	}

	for _, option := range options {
		option(registry)
	}

	if registry.serviceTTL <= 0 || registry.serviceTTL > int64((1<<63-1)/time.Second) {
		return nil, fmt.Errorf("redis: TTL must be positive and fit time.Duration")
	}
	registry.ctx, registry.cancel = context.WithCancel(context.Background())
	if registry.client == nil {
		registry.client = redis.NewClient(&redis.Options{Addr: registry.addr})
	}

	ctx := context.Background()
	if err := registry.client.Ping(ctx).Err(); err != nil {
		registry.cancel()
		return nil, fmt.Errorf("failed to connect to redis: %w", err)
	}

	registry.startWatching()
	return registry, nil
}

func NewRedisRegistry(options ...RedisRegistryOption) (*RedisRegistry, error) {
	return newRedisRegistry(options...)
}

func NewRedisRegistryWithClient(client redis.UniversalClient, options ...RedisRegistryOption) (*RedisRegistry, error) {
	return newRedisRegistry(append([]RedisRegistryOption{WithClient(client)}, options...)...)
}

func marshalInstance(instance discovery.ServiceInstancer) ([]byte, error) {
	if si, ok := instance.(*discovery.ServiceInstance); ok {
		return json.Marshal(si)
	}
	return json.Marshal(&discovery.ServiceInstance{
		ID:          instance.GetID(),
		Name:        instance.GetName(),
		Version:     instance.GetVersion(),
		Address:     instance.GetAddress(),
		Port:        instance.GetPort(),
		Metadata:    instance.GetMetadata(),
		HealthCheck: instance.GetHealthCheck(),
	})
}

func copyInstances(instances []discovery.ServiceInstancer) []discovery.ServiceInstancer {
	result := make([]discovery.ServiceInstancer, len(instances))
	copy(result, instances)
	return result
}

// getServiceKey returns the redis key for a service
func (r *RedisRegistry) getServiceKey(serviceName string) string {
	return fmt.Sprintf("%s:%s", r.prefix, serviceName)
}

// getInstanceKey returns the redis key for a service instance
func (r *RedisRegistry) getInstanceKey(serviceName, instanceID string) string {
	return fmt.Sprintf("%s:%s:%s", r.prefix, serviceName, instanceID)
}

// Register registers a service instance
type renewal struct {
	cancel context.CancelFunc
	done   chan struct{}
}

func (r *RedisRegistry) stopRenew(key string) {
	if v, ok := r.renewals.LoadAndDelete(key); ok {
		w := v.(*renewal)
		w.cancel()
		<-w.done
	}
}
func (r *RedisRegistry) operation(ctx context.Context) (context.Context, func()) {
	c, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	return c, func() { stop(); cancel() }
}
func (r *RedisRegistry) Register(ctx context.Context, instance discovery.ServiceInstancer) error {
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.ctx.Err() != nil {
		return discovery.ErrClosed
	}
	ctx, cancel := r.operation(ctx)
	defer cancel()
	data, err := marshalInstance(instance)
	if err != nil {
		return err
	}
	key := r.getInstanceKey(instance.GetName(), instance.GetID())
	r.stopRenew(key)
	if err = r.client.Set(ctx, key, data, time.Duration(r.serviceTTL)*time.Second).Err(); err != nil {
		return fmt.Errorf("store instance: %w", err)
	}
	if err = r.client.SAdd(ctx, r.getServiceKey(instance.GetName()), instance.GetID()).Err(); err != nil {
		cleanup, c := context.WithTimeout(r.ctx, 5*time.Second)
		defer c()
		_ = r.client.Del(cleanup, key).Err()
		return fmt.Errorf("add instance: %w", err)
	}
	r.serviceMap.Delete(instance.GetName())
	r.startRenew(key, data)
	return nil
}
func (r *RedisRegistry) startRenew(key string, data []byte) {
	ctx, cancel := context.WithCancel(r.ctx)
	w := &renewal{cancel: cancel, done: make(chan struct{})}
	r.renewals.Store(key, w)
	ttl := time.Duration(r.serviceTTL) * time.Second
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer close(w.done)
		ticker := time.NewTicker(ttl / 2)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				call, c := context.WithTimeout(ctx, 5*time.Second)
				_ = r.client.Set(call, key, data, ttl).Err()
				c()
			}
		}
	}()
}
func (r *RedisRegistry) Deregister(ctx context.Context, instance discovery.ServiceInstancer) error {
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.ctx.Err() != nil {
		return discovery.ErrClosed
	}
	ctx, cancel := r.operation(ctx)
	defer cancel()
	key := r.getInstanceKey(instance.GetName(), instance.GetID())
	r.stopRenew(key)
	r.serviceMap.Delete(instance.GetName())
	removed, err := r.client.SRem(ctx, r.getServiceKey(instance.GetName()), instance.GetID()).Result()
	if err != nil {
		return fmt.Errorf("remove member: %w", err)
	}
	if err = r.client.Del(ctx, key).Err(); err != nil {
		return fmt.Errorf("delete instance: %w", err)
	}
	if removed == 0 {
		return discovery.ErrNotFound
	}
	return nil
}

// GetServiceInstances gets all instances of a service
func (r *RedisRegistry) GetServiceInstances(ctx context.Context, serviceName string) ([]discovery.ServiceInstancer, error) {
	if r.ctx.Err() != nil {
		return nil, discovery.ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Try to get from local cache first
	services, ok := r.serviceMap.Load(serviceName)
	if ok {
		return copyInstances(services.([]discovery.ServiceInstancer)), nil
	}

	// Get from Redis
	serviceKey := r.getServiceKey(serviceName)
	instanceIDs, err := r.client.SMembers(ctx, serviceKey).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to get service instances: %v", err)
	}

	// If no instances found
	if len(instanceIDs) == 0 {
		return nil, discovery.ErrNotFound
	}

	instances := make([]discovery.ServiceInstancer, 0, len(instanceIDs))

	// Get each instance data
	for _, instanceID := range instanceIDs {
		instanceKey := r.getInstanceKey(serviceName, instanceID)
		instanceData, err := r.client.Get(ctx, instanceKey).Bytes()
		if err != nil {
			// Skip if instance data not found or expired
			if err == redis.Nil {
				// Clean up stale instance ID
				r.client.SRem(ctx, serviceKey, instanceID)
			}
			continue
		}

		var instance discovery.ServiceInstance
		if err := json.Unmarshal(instanceData, &instance); err != nil {
			// Skip if we can't unmarshal the data
			continue
		}

		instances = append(instances, &instance)
	}

	// Update local cache
	if len(instances) == 0 {
		return nil, discovery.ErrNotFound
	}

	r.serviceMap.Store(serviceName, instances)
	return copyInstances(instances), nil
}

// startWatching starts watching for service changes
func (r *RedisRegistry) startWatching() {
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()

		// Periodically refresh services to clean up expired instances
		interval := r.serviceTTL / 2
		if interval <= 0 {
			interval = 1
		}
		ticker := time.NewTicker(time.Duration(interval) * time.Second)
		defer ticker.Stop()

		for {
			select {
			case <-r.closeCh:
				return
			case <-ticker.C:
				// Refresh synchronously within this tracked goroutine so we do
				// not spawn an unbounded number of untracked goroutines.
				r.refreshAllServices()
			}
		}
	}()
}

// refreshAllServices refreshes all services in the local cache
func (r *RedisRegistry) refreshAllServices() {
	// In Redis, we don't have a direct way to list all service keys
	// Instead, we'll refresh services that are already in our local cache.
	r.serviceMap.Range(func(key, _ interface{}) bool {
		serviceName := key.(string)
		// Drop the cached entry first so GetServiceInstances actually re-reads
		// from Redis; otherwise the refresh is a no-op (cache hit) and expired
		// instances are never evicted.
		r.serviceMap.Delete(serviceName)
		_, _ = r.GetServiceInstances(r.ctx, serviceName)
		return true
	})
}

// Close closes the registry
func (r *RedisRegistry) Close() error {
	r.closeOnce.Do(func() {
		r.cancel()
		r.opMu.Lock()
		defer r.opMu.Unlock()
		close(r.closeCh)
		r.renewals.Range(func(key, value any) bool { r.stopRenew(key.(string)); return true })
		r.wg.Wait()
		r.closeErr = r.client.Close()
	})
	return r.closeErr
}
