package nacos

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nacos-group/nacos-sdk-go/v2/clients"
	"github.com/nacos-group/nacos-sdk-go/v2/clients/naming_client"
	"github.com/nacos-group/nacos-sdk-go/v2/common/constant"
	"github.com/nacos-group/nacos-sdk-go/v2/model"
	"github.com/nacos-group/nacos-sdk-go/v2/vo"

	"github.com/ml444/gkit/discovery"
)

var _ discovery.ServiceRegistry = (*NacosRegistry)(nil)

type namingClient interface {
	RegisterInstance(param vo.RegisterInstanceParam) (bool, error)
	DeregisterInstance(param vo.DeregisterInstanceParam) (bool, error)
	SelectInstances(param vo.SelectInstancesParam) ([]model.Instance, error)
	Subscribe(param *vo.SubscribeParam) error
}

type NacosRegistry struct {
	client          namingClient
	serviceMap      sync.Map
	opMu            sync.Mutex
	closed          atomic.Bool
	subscriptions   sync.Map
	closeErr        error
	timeout         time.Duration
	cacheTTL        time.Duration
	closeOnce       sync.Once
	clientCloseOnce sync.Once
	ownsClient      bool
}

// cacheEntry holds cached instances with an expiry so stale entries are
// refetched from Nacos instead of being served forever.
type cacheEntry struct {
	instances []discovery.ServiceInstancer
	expireAt  time.Time
}

type NacosRegistryOption func(*NacosRegistry)

// WithClientOwnership controls whether Close shuts down the SDK client.
// The registry owns an injected client by default; disable this for a shared
// client. A client created by NewNacosRegistry is always owned by the registry.
func WithClientOwnership(owned bool) NacosRegistryOption {
	return func(r *NacosRegistry) { r.ownsClient = owned }
}

func WithTimeout(timeout time.Duration) NacosRegistryOption {
	return func(r *NacosRegistry) {
		r.timeout = timeout
	}
}

// WithCacheTTL sets how long discovered instances are cached locally before
// being refetched from Nacos. A value <= 0 disables caching (always query).
// Note: an active Subscribe keeps the cache fresh via push updates.
func WithCacheTTL(d time.Duration) NacosRegistryOption {
	return func(r *NacosRegistry) {
		r.cacheTTL = d
	}
}

func NewNacosRegistry(serverConfigs []constant.ServerConfig, clientConfig constant.ClientConfig, options ...NacosRegistryOption) (*NacosRegistry, error) {
	client, err := clients.NewNamingClient(vo.NacosClientParam{
		ClientConfig:  &clientConfig,
		ServerConfigs: serverConfigs,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create nacos client: %w", err)
	}
	return NewNacosRegistryWithClient(client, append(options, WithClientOwnership(true))...)
}

func NewNacosRegistryWithClient(client naming_client.INamingClient, options ...NacosRegistryOption) (*NacosRegistry, error) {
	return newNacosRegistry(client, options...)
}

func newNacosRegistry(client namingClient, options ...NacosRegistryOption) (*NacosRegistry, error) {
	registry := &NacosRegistry{
		client:     client,
		ownsClient: true,

		timeout:  5 * time.Second,
		cacheTTL: 10 * time.Second,
	}

	for _, option := range options {
		option(registry)
	}

	return registry, nil
}

func copyInstances(instances []discovery.ServiceInstancer) []discovery.ServiceInstancer {
	result := make([]discovery.ServiceInstancer, len(instances))
	copy(result, instances)
	return result
}

func toDiscoveryInstances(serviceName string, instances []model.Instance) []discovery.ServiceInstancer {
	discoveryInstances := make([]discovery.ServiceInstancer, 0, len(instances))
	for _, instance := range instances {
		discoveryInstances = append(discoveryInstances, &discovery.ServiceInstance{
			ID:       fmt.Sprintf("%s:%d", instance.Ip, instance.Port),
			Name:     serviceName,
			Address:  instance.Ip,
			Port:     int(instance.Port),
			Metadata: instance.Metadata,
		})
	}
	return discoveryInstances
}

func (r *NacosRegistry) Register(ctx context.Context, instance discovery.ServiceInstancer) error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.closed.Load() {
		return discovery.ErrClosed
	}
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	nacosMetadata := make(map[string]string)
	if instance.GetMetadata() != nil {
		for k, v := range instance.GetMetadata() {
			nacosMetadata[k] = v
		}
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	success, err := r.client.RegisterInstance(vo.RegisterInstanceParam{
		Ip:          instance.GetAddress(),
		Port:        uint64(instance.GetPort()),
		ServiceName: instance.GetName(),
		Weight:      1.0,
		Enable:      true,
		Healthy:     true,
		Metadata:    nacosMetadata,
		ClusterName: "DEFAULT",
	})
	if err != nil {
		return fmt.Errorf("failed to register service: %w", err)
	}
	if !success {
		return fmt.Errorf("failed to register service: unknown error")
	}

	r.serviceMap.Delete(instance.GetName())
	return nil
}

func (r *NacosRegistry) Deregister(ctx context.Context, instance discovery.ServiceInstancer) error {
	r.opMu.Lock()
	defer r.opMu.Unlock()
	if r.closed.Load() {
		return discovery.ErrClosed
	}
	if instance == nil {
		return fmt.Errorf("instance cannot be nil")
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	success, err := r.client.DeregisterInstance(vo.DeregisterInstanceParam{
		Ip:          instance.GetAddress(),
		Port:        uint64(instance.GetPort()),
		ServiceName: instance.GetName(),
		Cluster:     "DEFAULT",
	})
	if err != nil {
		return fmt.Errorf("failed to deregister service: %w", err)
	}
	if !success {
		return fmt.Errorf("failed to deregister service: unknown error")
	}

	r.serviceMap.Delete(instance.GetName())

	return nil
}

func (r *NacosRegistry) GetServiceInstances(ctx context.Context, serviceName string) ([]discovery.ServiceInstancer, error) {
	if r.closed.Load() {
		return nil, discovery.ErrClosed
	}
	if v, ok := r.serviceMap.Load(serviceName); ok {
		if entry, ok := v.(*cacheEntry); ok && r.cacheTTL > 0 && time.Now().Before(entry.expireAt) {
			return copyInstances(entry.instances), nil
		}
	}

	ctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	default:
	}

	instances, err := r.client.SelectInstances(vo.SelectInstancesParam{
		ServiceName: serviceName,
		HealthyOnly: true,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to get service instances: %w", err)
	}
	if len(instances) == 0 {
		// Drop any stale cache entry so we do not keep serving removed instances.
		r.serviceMap.Delete(serviceName)
		return nil, discovery.ErrNotFound
	}

	discoveryInstances := toDiscoveryInstances(serviceName, instances)
	r.storeCache(serviceName, discoveryInstances)
	return copyInstances(discoveryInstances), nil
}

// storeCache caches instances with a TTL-based expiry (no-op when caching is off).
func (r *NacosRegistry) storeCache(serviceName string, instances []discovery.ServiceInstancer) {
	if r.cacheTTL <= 0 {
		return
	}
	r.serviceMap.Store(serviceName, &cacheEntry{
		instances: instances,
		expireAt:  time.Now().Add(r.cacheTTL),
	})
}

func (r *NacosRegistry) Close() error {
	r.closeOnce.Do(func() {
		r.closed.Store(true)
		if !r.opMu.TryLock() {
			// Interrupt an SDK operation before waiting for its lock. In the
			// uncontended case, unsubscribe before closing the SDK transport.
			r.shutdownClient()
			r.opMu.Lock()
		}
		defer r.opMu.Unlock()
		defer r.shutdownClient()
		if client, ok := r.client.(interface {
			Unsubscribe(*vo.SubscribeParam) error
		}); ok {
			r.subscriptions.Range(func(key, value any) bool {
				r.closeErr = errors.Join(r.closeErr, client.Unsubscribe(value.(*vo.SubscribeParam)))
				r.subscriptions.Delete(key)
				return true
			})
		}
	})
	return r.closeErr
}

func (r *NacosRegistry) shutdownClient() {
	if r.ownsClient {
		r.clientCloseOnce.Do(func() {
			if client, ok := r.client.(interface{ CloseClient() }); ok {
				client.CloseClient()
			}
		})
	}
}

type subscriptionCallback struct {
	mu              sync.Mutex
	active, pending bool
	instances       []discovery.ServiceInstancer
}

func (r *NacosRegistry) Subscribe(serviceName string, listener func([]discovery.ServiceInstancer)) error {
	callback := &subscriptionCallback{}
	param := &vo.SubscribeParam{ServiceName: serviceName, GroupName: constant.DEFAULT_GROUP, SubscribeCallback: func(services []model.Instance, err error) {
		if err != nil || r.closed.Load() {
			return
		}
		instances := toDiscoveryInstances(serviceName, services)
		r.storeCache(serviceName, instances)
		callback.mu.Lock()
		if !callback.active {
			// The SDK may call back inline while Subscribe owns opMu. Defer
			// user code until that call finishes so listeners may call Close.
			callback.pending, callback.instances = true, copyInstances(instances)
			callback.mu.Unlock()
			return
		}
		callback.mu.Unlock()
		if listener != nil && !r.closed.Load() {
			listener(copyInstances(instances))
		}
	}}
	if err := func() error {
		r.opMu.Lock()
		defer r.opMu.Unlock()
		if r.closed.Load() {
			return discovery.ErrClosed
		}
		r.subscriptions.Store(param, param)
		// The SDK mutates param and uses its callback address as identity.
		// Serialize SDK access and release the lock even if it panics.
		if err := r.client.Subscribe(param); err != nil {
			r.subscriptions.Delete(param)
			if client, ok := r.client.(interface {
				Unsubscribe(*vo.SubscribeParam) error
			}); ok {
				err = errors.Join(err, client.Unsubscribe(param))
			}
			return err
		}
		return nil
	}(); err != nil {
		return err
	}
	callback.mu.Lock()
	callback.active = true
	pending, instances := callback.pending, callback.instances
	callback.instances = nil
	callback.mu.Unlock()
	if pending && listener != nil && !r.closed.Load() {
		listener(instances)
	}
	if r.closed.Load() {
		return discovery.ErrClosed
	}
	return nil
}
