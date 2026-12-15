package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/tozd/go/errors"
)

func TestParseSupervisorMountError(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantKey     string
		wantMessage string
	}{
		{
			name:        "snake_case fields",
			body:        `{"result":"error","message":"Mount x is not reachable","error_key":"mount_activation_error"}`,
			wantKey:     "mount_activation_error",
			wantMessage: "Mount x is not reachable",
		},
		{
			name:        "camelCase fields",
			body:        `{"errorKey":"mount_activation_error","msg":"Mount x is not reachable"}`,
			wantKey:     "mount_activation_error",
			wantMessage: "Mount x is not reachable",
		},
		{
			name: "invalid json",
			body: `not-json`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key, message := parseSupervisorMountError([]byte(tt.body))
			assert.Equal(t, tt.wantKey, key)
			assert.Equal(t, tt.wantMessage, message)
		})
	}
}

func TestIsSupervisorMountActivationError(t *testing.T) {
	assert.True(t, isSupervisorMountActivationError([]byte(`{"error_key":"mount_activation_error"}`)))
	assert.True(t, isSupervisorMountActivationError([]byte(`{"errorKey":"mount_activation_error"}`)))
	assert.False(t, isSupervisorMountActivationError([]byte(`{"error_key":"mount_target_not_empty_error"}`)))
	assert.False(t, isSupervisorMountActivationError([]byte(`not-json`)))
}

func TestParseSupervisorMountTargetNotEmpty_OtherKey(t *testing.T) {
	path, ok := parseSupervisorMountTargetNotEmpty([]byte(`{"error_key":"mount_activation_error","message":"data at /data/share/x"}`))
	assert.False(t, ok)
	assert.Empty(t, path)
}

func TestIsSupervisorShutdownError(t *testing.T) {
	tests := []struct {
		name       string
		statusCode int
		body       string
		want       bool
	}{
		{
			name:       "400 with shutdown state message",
			statusCode: http.StatusBadRequest,
			body:       `{"result":"error","message":"System is not ready with state: shutdown"}`,
			want:       true,
		},
		{
			name:       "400 with plain shutdown text",
			statusCode: http.StatusBadRequest,
			body:       `System is not ready with state: shutdown`,
			want:       true,
		},
		{
			name:       "400 with unrelated message",
			statusCode: http.StatusBadRequest,
			body:       `{"result":"error","message":"boom"}`,
			want:       false,
		},
		{
			name:       "500 with shutdown state message",
			statusCode: http.StatusInternalServerError,
			body:       `{"result":"error","message":"System is not ready with state: shutdown"}`,
			want:       false,
		},
		{
			name:       "200 with shutdown state message",
			statusCode: http.StatusOK,
			body:       `{"result":"error","message":"System is not ready with state: shutdown"}`,
			want:       false,
		},
		{
			name:       "400 with empty body",
			statusCode: http.StatusBadRequest,
			body:       ``,
			want:       false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, isSupervisorShutdownError(tt.statusCode, []byte(tt.body)))
		})
	}
}

type stubMountClient struct {
	mount.ClientWithResponsesInterface
	getMountsResp *mount.GetMountsResponse
}

func (s stubMountClient) GetMountsWithResponse(_ context.Context, _ ...mount.RequestEditorFn) (*mount.GetMountsResponse, error) {
	return s.getMountsResp, nil
}

// TestNetworkGetAllMounted_SupervisorShutdownWrapsSentinel verifies the
// shutdown-state 400 surfaces as errSupervisorShutdown so internal callers
// can downgrade only that case, while unrelated 400s never match it.
func TestNetworkGetAllMounted_SupervisorShutdownWrapsSentinel(t *testing.T) {
	newService := func(body string) *SupervisorService {
		return &SupervisorService{
			state: &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor"},
			mount_client: stubMountClient{getMountsResp: &mount.GetMountsResponse{
				HTTPResponse: &http.Response{StatusCode: http.StatusBadRequest},
				Body:         []byte(body),
			}},
		}
	}

	svc := newService(`{"result":"error","message":"System is not ready with state: shutdown"}`)
	mounts, err := svc.NetworkGetAllMounted(context.Background())
	require.Error(t, err)
	assert.Nil(t, mounts)
	assert.True(t, errors.Is(err, errSupervisorShutdown), "shutdown 400 must wrap the shutdown sentinel, got %v", err)
	assert.Contains(t, err.Error(), supervisorShutdownMessage)

	svc = newService(`{"result":"error","message":"boom"}`)
	mounts, err = svc.NetworkGetAllMounted(context.Background())
	require.Error(t, err)
	assert.Nil(t, mounts)
	assert.False(t, errors.Is(err, errSupervisorShutdown), "unrelated 400 must not match the shutdown sentinel, got %v", err)
	assert.Contains(t, err.Error(), "boom")
}

func TestMarshalSupervisorMountRedacted(t *testing.T) {
	secret := "very-secret-password"
	mnt := mount.Mount{
		Name:     new("nasshare"),
		Username: new("_ha_mount_user_"),
		Password: &secret,
	}

	serialized := marshalSupervisorMountRedacted(mnt)
	require.Contains(t, serialized, supervisorMountPasswordRedacted)
	assert.NotContains(t, serialized, secret)
	assert.Contains(t, serialized, "nasshare")
	assert.Contains(t, serialized, "_ha_mount_user_")

	// The original mount must not be mutated for the actual API call.
	require.NotNil(t, mnt.Password)
	assert.Equal(t, secret, *mnt.Password)

	// NFS mounts carry no password and serialize unchanged.
	assert.JSONEq(t, `{"name":"nfs-share"}`, marshalSupervisorMountRedacted(mount.Mount{Name: new("nfs-share")}))
}
