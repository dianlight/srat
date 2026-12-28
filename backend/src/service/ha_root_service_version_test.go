package service

import (
	"context"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/root"
	"github.com/stretchr/testify/assert"
)

func TestApplySystemInfoStoresVersions(t *testing.T) {
	svc := &HaRootService{state: &dto.ContextState{}}

	svc.applySystemInfo(&root.SystemInfo{
		Supervisor:    new("2026.10.1"),
		Homeassistant: new("2026.11.0"),
	})

	assert.Equal(t, new("2026.10.1"), svc.state.SupervisorVersion)
	assert.Equal(t, new("2026.11.0"), svc.state.HACoreVersion)
	assert.True(t, svc.state.HaNativeStorageSupported())
}

func TestApplySystemInfoKeepsKnownVersionsWhenMissing(t *testing.T) {
	svc := &HaRootService{state: &dto.ContextState{
		SupervisorVersion: new("2026.10.1"),
		HACoreVersion:     new("2026.10.4"),
	}}

	svc.applySystemInfo(&root.SystemInfo{Hostname: new("ha")})

	assert.Equal(t, new("2026.10.1"), svc.state.SupervisorVersion)
	assert.Equal(t, new("2026.10.4"), svc.state.HACoreVersion)
	assert.False(t, svc.state.HaNativeStorageSupported())
}

func TestApplySystemInfoWithoutVersionsIsUnsupported(t *testing.T) {
	svc := &HaRootService{state: &dto.ContextState{}}

	svc.applySystemInfo(&root.SystemInfo{Homeassistant: new("2026.11.0")})

	assert.Nil(t, svc.state.SupervisorVersion)
	assert.False(t, svc.state.HaNativeStorageSupported())
}

func TestSubscribeVersionRefreshFlushesCacheOnStart(t *testing.T) {
	ctx := context.Background()
	eventBus := events.NewEventBus(ctx)
	svc := &HaRootService{apiContext: ctx, state: &dto.ContextState{}}
	unsubscribe := svc.subscribeVersionRefresh(eventBus)
	defer unsubscribe()

	setCachedSystemInfo(&root.SystemInfo{Hostname: new("stale")})
	eventBus.EmitHomeAssistant(events.HomeAssistantEvent{Type: events.EventTypes.START})

	_, found := getCachedSystemInfo()
	assert.False(t, found, "START must flush the cached /info response")

	setCachedSystemInfo(&root.SystemInfo{Hostname: new("kept")})
	eventBus.EmitHomeAssistant(events.HomeAssistantEvent{Type: events.EventTypes.STOP})

	_, found = getCachedSystemInfo()
	assert.True(t, found, "other events must not flush the cache")
	haRootSystemInfoCache.Flush()
}
