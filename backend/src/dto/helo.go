package dto

import "fmt"

// HomeAssistantComponentSRAT is the component identifier for the SRAT custom component.
const HomeAssistantComponentSRAT = "srat"

// ClientMessageEnvelope contains the routing metadata for inbound WebSocket
// messages sent by Home Assistant clients.
type ClientMessageEnvelope struct {
	Type string `json:"type"`
}

// WSProtocolVersionV2 is the JSON-envelope WebSocket protocol negotiated by v2 clients.
const WSProtocolVersionV2 = 2

// HeloMessage is the first inbound WebSocket handshake payload sent by the
// Home Assistant custom component after the connection is established.
//
// The payload intentionally uses "helo" instead of "hello" to keep the new
// client-to-server handshake unambiguous from the existing outbound welcome
// event streamed by SRAT.
type HeloMessage struct {
	Type            string   `json:"type"`
	Component       string   `json:"component"`
	Version         string   `json:"version"`
	HAVersion       *string  `json:"ha_version,omitempty"`
	EntryID         *string  `json:"entry_id,omitempty"`
	Capabilities    []string `json:"capabilities,omitempty"`
	ProtocolVersion int      `json:"protocol_version,omitempty"`
	Proto           int      `json:"proto,omitempty"`
}

// WantsV2 reports whether the client negotiated the v2 JSON envelope protocol.
// Clients may signal support via protocol_version/proto=2 or a "ws_v2"/"v2" capability.
func (msg HeloMessage) WantsV2() bool {
	if msg.ProtocolVersion >= WSProtocolVersionV2 || msg.Proto >= WSProtocolVersionV2 {
		return true
	}
	for _, capability := range msg.Capabilities {
		if capability == "ws_v2" || capability == "v2" {
			return true
		}
	}
	return false
}

// Validate checks whether the helo payload is usable by the backend handshake
// router.
func (msg HeloMessage) Validate() error {
	if msg.Type != ClientEventTypes.CLIENTEVENTTYPEHELO.String() {
		return fmt.Errorf("invalid helo type %q", msg.Type)
	}
	if msg.Component == "" {
		return fmt.Errorf("component is required")
	}
	if msg.Version == "" {
		return fmt.Errorf("version is required")
	}
	return nil
}
