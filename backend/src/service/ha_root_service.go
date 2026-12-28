package service

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/root"
	gocache "github.com/patrickmn/go-cache"
)

const (
	haRootSystemInfoCacheKey     = "ha_root_system_info"
	haRootSystemInfoCacheExpiry  = 24 * time.Hour
	haRootSystemInfoCacheCleanup = 1 * time.Hour
)

var haRootSystemInfoCache = gocache.New(haRootSystemInfoCacheExpiry, haRootSystemInfoCacheCleanup)

var _ha_root_api_mutex sync.Mutex

type HaRootServiceInterface interface {
	GetSystemInfo() (*root.SystemInfo, error)
	GetAvailableUpdates() ([]root.UpdateItem, error)
	RefreshUpdates() error
	ReloadUpdates() error
}

type HaRootService struct {
	apiContext       context.Context
	apiContextCancel context.CancelFunc
	client           root.ClientWithResponsesInterface
	state            *dto.ContextState
}

type HaRootServiceParams struct {
	fx.In
	ApiContext       context.Context
	ApiContextCancel context.CancelFunc
	Client           root.ClientWithResponsesInterface `optional:"true"`
	State            *dto.ContextState
	EventBus         events.EventBusInterface `optional:"true"`
}

func NewHaRootService(lc fx.Lifecycle, in HaRootServiceParams) HaRootServiceInterface {
	s := &HaRootService{
		apiContext:       in.ApiContext,
		apiContextCancel: in.ApiContextCancel,
		client:           in.Client,
		state:            in.State,
	}
	if in.EventBus != nil {
		unsubscribe := s.subscribeVersionRefresh(in.EventBus)
		lc.Append(fx.Hook{
			OnStop: func(context.Context) error {
				unsubscribe()
				return nil
			},
		})
	}
	return s
}

// subscribeVersionRefresh flushes the cached /info response and re-checks the
// detected versions when Home Assistant reports STARTED. A HA upgrade can flip
// the HA-native storage capability, and the cache lives 24 hours otherwise.
// It returns the unsubscribe function.
func (s *HaRootService) subscribeVersionRefresh(eventBus events.EventBusInterface) func() {
	return eventBus.OnHomeAssistant(func(ctx context.Context, event events.HomeAssistantEvent) errors.E {
		if event.Type != events.EventTypes.START {
			return nil
		}
		FlushHaRootSystemInfoCache()
		if _, err := s.GetSystemInfo(); err != nil {
			slog.DebugContext(ctx, "ha_root_service: version re-check after HA start failed", "error", err)
		}
		return nil
	})
}

func (s *HaRootService) GetSystemInfo() (*root.SystemInfo, error) {
	_ha_root_api_mutex.Lock()
	defer _ha_root_api_mutex.Unlock()

	if !s.state.HACoreReady {
		return nil, errors.New("HA Core is not ready")
	}

	// Try cache first
	if cached, found := getCachedSystemInfo(); found {
		s.applySystemInfo(cached)
		return cached, nil
	}
	if s.client == nil {
		return nil, errors.New("HA Root client is not initialized")
	}
	resp, err := s.client.GetSystemInfoWithResponse(s.apiContext)
	if err != nil {
		return nil, errors.Errorf("Error getting system info from ha_root: %w", err)
	}
	if resp.StatusCode() != 200 || resp.JSON200 == nil || resp.JSON200.Data == nil {
		return nil, errors.Errorf("Error getting system info from ha_root: %d", resp.StatusCode())
	}
	setCachedSystemInfo(resp.JSON200.Data)
	s.applySystemInfo(resp.JSON200.Data)
	return resp.JSON200.Data, nil
}

// applySystemInfo stores the Supervisor and Core versions reported by the
// /info endpoint so capabilities and the storage-mode resolver can gate on
// them. Missing fields keep the previously known value.
func (s *HaRootService) applySystemInfo(info *root.SystemInfo) {
	if s == nil || s.state == nil || info == nil {
		return
	}
	if info.Supervisor != nil {
		s.state.SupervisorVersion = info.Supervisor
	}
	if info.Homeassistant != nil {
		s.state.HACoreVersion = info.Homeassistant
	}
	slog.Debug("ha_root_service: detected Home Assistant versions",
		"supervisor", s.state.SupervisorVersion,
		"core", s.state.EffectiveHACoreVersion(),
		"ha_native_storage_supported", s.state.HaNativeStorageSupported())
}

func (s *HaRootService) GetAvailableUpdates() ([]root.UpdateItem, error) {
	_ha_root_api_mutex.Lock()
	defer _ha_root_api_mutex.Unlock()

	if !s.state.HACoreReady {
		return []root.UpdateItem{}, nil // No update if HA is not ready
	}

	if s.client == nil {
		return nil, errors.New("HA Root client is not initialized")
	}
	resp, err := s.client.GetAvailableUpdatesWithResponse(s.apiContext)
	if err != nil {
		return nil, errors.Errorf("Error getting available updates from ha_root: %w", err)
	}
	if resp.StatusCode() != 200 || resp.JSON200 == nil || resp.JSON200.Data == nil || resp.JSON200.Data.AvailableUpdates == nil {
		return nil, errors.Errorf("Error getting available updates from ha_root: %d", resp.StatusCode())
	}
	return *resp.JSON200.Data.AvailableUpdates, nil
}

func (s *HaRootService) RefreshUpdates() error {
	_ha_root_api_mutex.Lock()
	defer _ha_root_api_mutex.Unlock()

	if s.client == nil {
		return errors.New("HA Root client is not initialized")
	}
	resp, err := s.client.RefreshUpdatesWithResponse(s.apiContext)
	if err != nil {
		return errors.Errorf("Error refreshing updates from ha_root: %w", err)
	}
	if resp.StatusCode() != 200 {
		return errors.Errorf("Error refreshing updates from ha_root: %d", resp.StatusCode())
	}
	return nil
}

func (s *HaRootService) ReloadUpdates() error {
	_ha_root_api_mutex.Lock()
	defer _ha_root_api_mutex.Unlock()

	if s.client == nil {
		return nil
	}
	resp, err := s.client.ReloadUpdatesWithResponse(s.apiContext)
	if err != nil {
		return errors.Errorf("Error reloading updates from ha_root: %w", err)
	}
	if resp.StatusCode() != 200 {
		return errors.Errorf("Error reloading updates from ha_root: %d", resp.StatusCode())
	}
	return nil
}

func getCachedSystemInfo() (*root.SystemInfo, bool) {
	if cached, found := haRootSystemInfoCache.Get(haRootSystemInfoCacheKey); found {
		if info, ok := cached.(*root.SystemInfo); ok {
			return info, true
		}
	}
	return nil, false
}

func setCachedSystemInfo(info *root.SystemInfo) {
	haRootSystemInfoCache.Set(haRootSystemInfoCacheKey, info, haRootSystemInfoCacheExpiry)
}

// FlushHaRootSystemInfoCache drops the cached Supervisor /info response. It is
// called when Home Assistant reports STARTED so a version upgrade is picked up
// immediately instead of after the 24-hour expiry.
func FlushHaRootSystemInfoCache() {
	haRootSystemInfoCache.Flush()
}
