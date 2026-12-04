package dto

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSharedResourceSubfolderJSON pins the wire contract that makes partial
// updates safe (issue #184): an omitted subfolder is absent from the payload
// and decodes to nil, while an explicit "" is present and means the volume
// root. A client can therefore distinguish "keep" from "widen".
func TestSharedResourceSubfolderJSON(t *testing.T) {
	encoded, err := json.Marshal(SharedResource{Name: "ALICE"})
	require.NoError(t, err)
	assert.NotContains(t, string(encoded), `"subfolder"`, "an omitted subfolder stays out of the payload")

	encoded, err = json.Marshal(SharedResource{Name: "ALICE", Subfolder: new("")})
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"subfolder":""`)

	encoded, err = json.Marshal(SharedResource{Name: "ALICE", Subfolder: new("alice/private")})
	require.NoError(t, err)
	assert.Contains(t, string(encoded), `"subfolder":"alice/private"`)

	var decoded SharedResource
	require.NoError(t, json.Unmarshal([]byte(`{"name":"ALICE"}`), &decoded))
	assert.Nil(t, decoded.Subfolder)
	assert.Empty(t, decoded.SubfolderOrRoot())

	require.NoError(t, json.Unmarshal([]byte(`{"name":"ALICE","subfolder":""}`), &decoded))
	require.NotNil(t, decoded.Subfolder)
	assert.Empty(t, *decoded.Subfolder)
}
