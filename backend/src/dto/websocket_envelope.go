package dto

// WebSocketEnvelopeV2 is the v2 outbound WebSocket frame.
// It replaces SSE-style "id/event/data" text framing when negotiated via helo.
type WebSocketEnvelopeV2 struct {
	V     int     `json:"v"`
	Event string  `json:"event"`
	Seq   uint64  `json:"seq"`
	ID    *uint64 `json:"id,omitempty"`
	TS    int64   `json:"ts,omitempty"`
	Data  any     `json:"data"`
}
