package dto_test

import (
	"encoding/json"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHaNativeStorageModeMarshalJSON(t *testing.T) {
	tests := []struct {
		name string
		mode dto.HaNativeStorageMode
		want string
	}{
		{"zero value normalizes to auto", "", `"auto"`},
		{"auto", dto.HaNativeStorageModeAuto, `"auto"`},
		{"on", dto.HaNativeStorageModeOn, `"on"`},
		{"off", dto.HaNativeStorageModeOff, `"off"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := json.Marshal(tt.mode)
			require.NoError(t, err)
			assert.Equal(t, tt.want, string(got))
		})
	}
}

func TestHaNativeStorageModeSemantics(t *testing.T) {
	tests := []struct {
		name      string
		mode      dto.HaNativeStorageMode
		supported bool
		guard     bool
		ha        bool
		local     bool
	}{
		{"off disables guard and HA backend", dto.HaNativeStorageModeOff, true, false, false, true},
		{"auto supported offers both and keeps guard", dto.HaNativeStorageModeAuto, true, true, true, true},
		{"auto unsupported offers local and keeps guard", dto.HaNativeStorageModeAuto, false, true, false, true},
		{"on supported offers only HA", dto.HaNativeStorageModeOn, true, true, true, false},
		{"on unsupported offers nothing", dto.HaNativeStorageModeOn, false, true, false, false},
		{"zero value behaves like auto", "", false, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.guard, tt.mode.GuardEnabled())
			assert.Equal(t, tt.ha, tt.mode.OffersHABackend(tt.supported))
			assert.Equal(t, tt.local, tt.mode.OffersLocalBackend())
		})
	}
}

func TestParseHaNativeStorageMode(t *testing.T) {
	tests := []struct {
		raw  string
		want dto.HaNativeStorageMode
	}{
		{"", dto.HaNativeStorageModeAuto},
		{"auto", dto.HaNativeStorageModeAuto},
		{"ON", dto.HaNativeStorageModeOn},
		{" off ", dto.HaNativeStorageModeOff},
		{"garbage", dto.HaNativeStorageModeAuto},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			assert.Equal(t, tt.want, dto.ParseHaNativeStorageMode(tt.raw))
		})
	}
}

func TestIsHaNativeStorageSupported(t *testing.T) {
	str := func(v string) *string { return &v }
	tests := []struct {
		name       string
		supervisor *string
		core       *string
		want       bool
	}{
		{"supported at threshold", str("2026.10.1"), str("2026.11.0"), true},
		{"supported above threshold", str("2026.12.0"), str("2026.12.2"), true},
		{"supervisor below threshold", str("2026.10.0"), str("2026.11.0"), false},
		{"core below threshold", str("2026.10.1"), str("2026.10.4"), false},
		{"missing supervisor", nil, str("2026.11.0"), false},
		{"missing core", str("2026.10.1"), nil, false},
		{"empty core", str("2026.10.1"), str(""), false},
		{"invalid supervisor", str("not-a-version"), str("2026.11.0"), false},
		{"leading v tolerated", str("v2026.10.1"), str("v2026.11.0"), true},
		{"prerelease below threshold", str("2026.10.1"), str("2026.11.0-dev.1"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, dto.IsHaNativeStorageSupported(tt.supervisor, tt.core))
		})
	}
}

func TestContextStateHaNativeStorageSupportFallsBackToComponent(t *testing.T) {
	supervisor := "2026.10.1"
	core := "2026.11.0"
	state := &dto.ContextState{SupervisorVersion: &supervisor}
	assert.False(t, state.HaNativeStorageSupported(), "no core version is known yet")

	state.HAWsComponent = &dto.HomeAssistantComponentConnection{HAVersion: &core}
	assert.Equal(t, &core, state.EffectiveHACoreVersion())
	assert.True(t, state.HaNativeStorageSupported())

	state.HACoreVersion = new("2026.10.0")
	assert.False(t, state.HaNativeStorageSupported(), "/info core version wins over the handshake")
}
