package etcd

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	discovery "github.com/ml444/gkit/discovery"
	clientv3 "go.etcd.io/etcd/client/v3"
)

var _ discovery.ServiceRegistry = (*EtcdRegistry)(nil)

type etcdClient interface {
	Put(ctx context.Context, key, val string, opts ...clientv3.OpOption) (*clientv3.PutResponse, error)
	Delete(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.DeleteResponse, error)
	Get(ctx context.Context, key string, opts ...clientv3.OpOption) (*clientv3.GetResponse, error)
	Grant(ctx context.Context, ttl int64) (*clientv3.LeaseGrantResponse, error)
	KeepAlive(ctx context.Context, id clientv3.LeaseID) (<-chan *clientv3.LeaseKeepAliveResponse, error)
	Revoke(ctx context.Context, id clientv3.LeaseID) (*clientv3.LeaseRevokeResponse, error)
	Watch(ctx context.Context, key string, opts ...clientv3.OpOption) clientv3.WatchChan
	Close() error
}

type EtcdRegistry struct {
	client     etcdClient
	serviceTTL int64
	basePath   string
	serviceMap sync.Map
	leases     sync.Map
	closeCh    chan struct{}
	closeOnce  sync.Once
	opMu       sync.Mutex
	ctx        context.Context
	cancel     context.CancelFunc
	wg         sync.WaitGroup
	closeErr   error
	keepAlives sync.Map // key -> context.CancelFunc
}

type EtcdRegistryOption func(*EtcdRegistry)

func WithTTL(ttl int64) EtcdRegistryOption {
	return func(r *EtcdRegistry) {
		r.serviceTTL = ttl
	}
}

func WithBasePath(basePath string) EtcdRegistryOption {
	return func(r *EtcdRegistry) {
		r.basePath = basePath
	}
}

func NewEtcdRegistry(endpoints []string, options ...EtcdRegistryOption) (*EtcdRegistry, error) {
	client, err := clientv3.New(clientv3.Config{
		Endpoints:   endpoints,
		DialTimeout: 5 * time.Second,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create etcd client: %w", err)
	}
	return NewEtcdRegistryWithClient(client, options...)
}

func NewEtcdRegistryWithClient(client etcdClient, options ...EtcdRegistryOption) (*EtcdRegistry, error) {
	registry := &EtcdRegistry{
		client:     client,
		serviceTTL: 60,
		basePath:   "/gkit/services",
		closeCh:    make(chan struct{}),
	}

	for _, option := range options {
		option(registry)
	}

	if registry.serviceTTL <= 0 {
		return nil, fmt.Errorf("etcd: TTL must be positive")
	}
	registry.ctx, registry.cancel = context.WithCancel(context.Background())
	registry.startWatching()
	return registry, nil
}

func instanceKey(basePath string, instance discovery.ServiceInstancer) string {
	return fmt.Sprintf("%s/%s/%s", basePath, instance.GetName(), instance.GetID())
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

func (r *EtcdRegistry) grantAndKeepAlive(ctx context.Context, key string) (clientv3.LeaseID, error) {
	resp, err := r.client.Grant(ctx, r.serviceTTL) // Grant 用调用方 ctx 控制超时 OK
	if err != nil {
		return 0, fmt.Errorf("failed to create lease: %w", err)
	}

	kaCtx, cancel := context.WithCancel(r.ctx)
	ch, err := r.client.KeepAlive(kaCtx, resp.ID)
	if err != nil {
		cancel()
		_, _ = r.client.Revoke(ctx, resp.ID)
		return 0, fmt.Errorf("failed to keepalive: %w", err)
	}
	r.keepAlives.Store(key, cancel)
	r.wg.Add(1)
	go func(leaseID clientv3.LeaseID) {
		defer r.wg.Done()
		defer cancel()
		for {
			select {
			case _, ok := <-ch:
				if !ok {
					return
				}
			case <-kaCtx.Done():
				return
			case <-r.closeCh:
				return
			}
		}
	}(resp.ID)

	return resp.ID, nil
}

func (r *EtcdRegistry) Register(ctx context.Context, instance discovery.ServiceInstancer) error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.ctx.Err() != nil {
		return discovery.ErrClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	defer func() { stop(); cancel() }()
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	key := instanceKey(r.basePath, instance)
	// 幂等：先清理旧 lease + 旧 keepalive goroutine
	if old, ok := r.leases.LoadAndDelete(key); ok {
		if id, ok := old.(clientv3.LeaseID); ok {
			_, _ = r.client.Revoke(ctx, id)
		}
	}
	if c, ok := r.keepAlives.LoadAndDelete(key); ok {
		c.(context.CancelFunc)()
	}

	value, err := marshalInstance(instance)
	if err != nil {
		return fmt.Errorf("failed to marshal instance: %w", err)
	}

	leaseID, err := r.grantAndKeepAlive(ctx, key)
	if err != nil {
		return err
	}

	_, err = r.client.Put(ctx, key, string(value), clientv3.WithLease(leaseID))
	if err != nil {
		if c, ok := r.keepAlives.LoadAndDelete(key); ok {
			c.(context.CancelFunc)()
		}
		_, _ = r.client.Revoke(ctx, leaseID)
		return fmt.Errorf("failed to put instance into etcd: %w", err)
	}

	r.leases.Store(key, leaseID)
	r.serviceMap.Delete(instance.GetName())
	return nil
}

func (r *EtcdRegistry) Deregister(ctx context.Context, instance discovery.ServiceInstancer) error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.ctx.Err() != nil {
		return discovery.ErrClosed
	}
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(r.ctx, cancel)
	defer func() { stop(); cancel() }()
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	key := instanceKey(r.basePath, instance)
	if c, ok := r.keepAlives.LoadAndDelete(key); ok {
		c.(context.CancelFunc)()
	}
	if leaseVal, ok := r.leases.Load(key); ok {
		if leaseID, ok := leaseVal.(clientv3.LeaseID); ok {
			_, _ = r.client.Revoke(ctx, leaseID)
		}
		r.leases.Delete(key)
	}

	if _, err := r.client.Delete(ctx, key); err != nil {
		return fmt.Errorf("failed to delete instance from etcd: %w", err)
	}

	r.serviceMap.Delete(instance.GetName())
	return nil
}

func (r *EtcdRegistry) GetServiceInstances(ctx context.Context, serviceName string) ([]discovery.ServiceInstancer, error) {
	if instances, ok := r.serviceMap.Load(serviceName); ok {
		return copyInstances(instances.([]discovery.ServiceInstancer)), nil
	}

	prefix := fmt.Sprintf("%s/%s/", r.basePath, serviceName)
	resp, err := r.client.Get(ctx, prefix, clientv3.WithPrefix())
	if err != nil {
		return nil, fmt.Errorf("failed to get service instances: %w", err)
	}
	if len(resp.Kvs) == 0 {
		return nil, discovery.ErrNotFound
	}

	instances := make([]discovery.ServiceInstancer, 0, len(resp.Kvs))
	for _, kv := range resp.Kvs {
		var instance discovery.ServiceInstance
		if err := json.Unmarshal(kv.Value, &instance); err != nil {
			continue
		}
		instances = append(instances, &instance)
	}

	r.serviceMap.Store(serviceName, instances)
	return copyInstances(instances), nil
}

func (r *EtcdRegistry) Close() error {
	r.closeOnce.Do(func() {
		r.cancel()
		close(r.closeCh)
		r.opMu.Lock()
		defer r.opMu.Unlock()
		r.keepAlives.Range(func(key, value any) bool { value.(context.CancelFunc)(); r.keepAlives.Delete(key); return true })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		r.leases.Range(func(key, value any) bool {
			if id, ok := value.(clientv3.LeaseID); ok {
				_, _ = r.client.Revoke(ctx, id)
			}
			r.leases.Delete(key)
			return true
		})
		r.closeErr = r.client.Close()
		r.wg.Wait()
	})
	return r.closeErr
}

func (r *EtcdRegistry) invalidateCacheForKey(key string) {
	keyParts := strings.Split(key, "/")
	if len(keyParts) >= 2 {
		serviceName := keyParts[len(keyParts)-2]
		r.serviceMap.Delete(serviceName)
	}
}

func (r *EtcdRegistry) startWatching() {
	watchChan := r.client.Watch(r.ctx, r.basePath, clientv3.WithPrefix())

	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		for {
			select {
			case <-r.closeCh:
				return
			case resp, ok := <-watchChan:
				if !ok {
					select {
					case <-time.After(100 * time.Millisecond): // TODO: 指数退避 + jitter。
					case <-r.closeCh:
						return
					}
					watchChan = r.client.Watch(r.ctx, r.basePath, clientv3.WithPrefix())
					continue
				}
				for _, event := range resp.Events {
					r.invalidateCacheForKey(string(event.Kv.Key))
				}
			}
		}
	}()
}

// InvalidateCacheForKey exposes cache invalidation for tests.
func (r *EtcdRegistry) InvalidateCacheForKey(key string) {
	r.invalidateCacheForKey(key)
}
