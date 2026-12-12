package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"sync"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/server/ws"
	"github.com/dianlight/srat/service"
	"github.com/dianlight/tlog"
	"github.com/gorilla/mux"
	"github.com/gorilla/websocket"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
)

type WebSocketHandler struct {
	ctx            context.Context
	broadcaster    service.BroadcasterServiceInterface
	repairService  service.RepairServiceInterface
	problemService service.ProblemServiceInterface
	haService      service.HomeAssistantServiceInterface
	haComponentSvc service.HomeAssistantComponentServiceInterface
	mdnsService    service.MDNSServiceInterface
	rcloneService  service.RcloneServiceInterface
	state          *dto.ContextState
	upgrader       websocket.Upgrader
	eventMap       map[string]any
	ObjectMap      map[string]string
}

type WebSocketHandlerParams struct {
	fx.In
	Ctx            context.Context
	Broadcaster    service.BroadcasterServiceInterface
	RepairService  service.RepairServiceInterface
	ProblemService service.ProblemServiceInterface                `optional:"true"`
	HAService      service.HomeAssistantServiceInterface          `optional:"true"`
	HAComponentSvc service.HomeAssistantComponentServiceInterface `optional:"true"`
	MDNSService    service.MDNSServiceInterface                   `optional:"true"`
	RcloneService  service.RcloneServiceInterface                 `optional:"true"`
	State          *dto.ContextState
}

func NewWebSocketBroker(p WebSocketHandlerParams) *WebSocketHandler {
	// Instantiate a WebSocket broker
	state := p.State
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 1024,
		CheckOrigin: func(r *http.Request) bool {
			return checkWebSocketOrigin(state, r)
		},
	}

	reverseMap := reverseMap(dto.WebEventMap)

	return &WebSocketHandler{
		ctx:            p.Ctx,
		broadcaster:    p.Broadcaster,
		repairService:  p.RepairService,
		problemService: p.ProblemService,
		haService:      p.HAService,
		haComponentSvc: p.HAComponentSvc,
		mdnsService:    p.MDNSService,
		rcloneService:  p.RcloneService,
		state:          p.State,
		upgrader:       upgrader,
		eventMap:       dto.WebEventMap,
		ObjectMap:      reverseMap,
	}
}

// checkWebSocketOrigin enforces the shared dto.IsOriginAllowedForRequest policy
// (same normalization as CORS). Dev mode stays permissive; SecureMode allows
// empty Origin (non-browser HA component), exact matches against IngressOrigin
// plus AllowedOrigins, HA ingress proxy arrivals (X-Ingress-Path /
// X-Hass-Source), and same-host origins (Origin host == Host or
// X-Forwarded-Host) so user-specific HA URLs keep working without static config.
func checkWebSocketOrigin(state *dto.ContextState, r *http.Request) bool {
	return dto.IsOriginAllowedForRequest(state, r)
}

func reverseMap(m map[string]any) map[string]string {
	n := make(map[string]string, len(m))
	for k, v := range m {
		n[reflect.TypeOf(v).String()] = k
	}
	return n
}

type WsMessageSender struct {
	Connection *websocket.Conn
	ObjectMap  map[string]string
	Mutex      sync.Mutex
	seq        uint64
	v2         bool
}

// SetProtocolV2 sets the outbound protocol for this connection.
// Negotiation is resolved by the handler before the broadcaster starts sending.
func (self *WsMessageSender) SetProtocolV2(v2 bool) {
	self.Mutex.Lock()
	self.v2 = v2
	self.Mutex.Unlock()
}

func (self *WsMessageSender) writeMessage(messageType int, data []byte) errors.E {
	self.Mutex.Lock()
	defer self.Mutex.Unlock()

	if self.Connection == nil {
		return errors.New("WebSocket connection is nil")
	}

	err := self.Connection.WriteMessage(messageType, data)
	if err != nil {
		return errors.WithDetails(err, "message", "Failed to write message to WebSocket")
	}

	return nil
}

func (self *WsMessageSender) SendFunc(msg ws.Message) (retErr errors.E) {
	defer func() {
		if recovered := recover(); recovered != nil {
			retErr = errors.WithDetails(
				errors.Errorf("panic while sending WebSocket event: %v", recovered),
				"message", "Failed to marshal event data",
				"event_type", fmt.Sprintf("%T", msg.Data),
			)
		}
	}()

	safeData := dto.SanitizeWebEventData(msg.Data)
	typeName, ok := self.ObjectMap[reflect.TypeOf(msg.Data).String()]
	if !ok {
		return errors.Errorf("unknown event type for WebSocket: %T", msg.Data)
	}

	self.Mutex.Lock()
	defer self.Mutex.Unlock()

	if self.Connection == nil {
		return errors.New("WebSocket connection is nil")
	}

	self.seq++
	seq := self.seq
	v2 := self.v2

	var payload []byte
	var err error
	if v2 {
		id := uint64(msg.ID)
		envelope := dto.WebSocketEnvelopeV2{
			V:     dto.WSProtocolVersionV2,
			Event: typeName,
			Seq:   seq,
			ID:    &id,
			TS:    time.Now().UnixMilli(),
			Data:  safeData,
		}
		payload, err = json.Marshal(envelope)
		if err != nil {
			return errors.WithDetails(err, "message", "Failed to marshal v2 websocket envelope", "event_type", typeName)
		}
	} else {
		eventData, err := json.Marshal(safeData)
		if err != nil {
			return errors.WithDetails(err, "message", "Failed to marshal event data", "event_type", fmt.Sprintf("%T", msg.Data))
		}
		payload = fmt.Appendf(nil, "id: %d\nevent: %s\ndata: %s\n\n", msg.ID, typeName, eventData)
	}

	if err := self.Connection.WriteMessage(websocket.TextMessage, payload); err != nil {
		return errors.WithDetails(err, "message", "Failed to write message to WebSocket", "event", msg)
	}
	return nil
}

func (self *WsMessageSender) SendPing() errors.E {
	return self.writeMessage(websocket.PingMessage, nil)
}

func (self *WebSocketHandler) clearHomeAssistantComponentConnection() {
	if self.state == nil {
		return
	}

	self.state.HAWsComponent = nil
	if self.mdnsService != nil {
		self.mdnsService.OnComponentDisconnected()
	}
}

func (self *WebSocketHandler) setHomeAssistantComponentConnection(message dto.HeloMessage, sender *WsMessageSender) {
	if self.state == nil {
		return
	}

	self.state.HAWsComponent = &dto.HomeAssistantComponentConnection{
		Component:   message.Component,
		Version:     message.Version,
		HAVersion:   message.HAVersion,
		EntryID:     message.EntryID,
		ConnectedAt: time.Now(),
	}

	if message.Component == dto.HomeAssistantComponentSRAT && self.haComponentSvc != nil {
		// Fresh helo from the SRAT component: when the connected version
		// matches the installed files, Home Assistant restarted after the
		// install/upgrade and the restart reminder is stale. Best-effort
		// only; reconciliation must never fail the handshake.
		if err := self.haComponentSvc.NotifyComponentConnected(self.ctx); err != nil {
			slog.WarnContext(self.ctx, "Failed to reconcile restart-required problem after helo", "error", err)
		}
	}

	if self.repairService != nil {
		self.flushQueuedRepairCommands(sender)
	}
	if self.mdnsService != nil {
		self.mdnsService.OnComponentConnected(message)
	}
}

// flushQueuedRepairCommands delivers repair commands queued while no Home Assistant
// component was connected on the helo connection itself: the broadcaster's relay
// listeners are registered only after negotiation resolves, so broadcasting here can
// silently drop them.
func (self *WebSocketHandler) flushQueuedRepairCommands(sender *WsMessageSender) {
	for _, queued := range self.repairService.FlushQueuedCommands() {
		if err := sender.SendFunc(ws.Message{Data: queued}); err != nil {
			slog.WarnContext(self.ctx, "Failed to send queued repair command", "repair_id", queued.RepairID, "error", err)
		}
	}
}

func (self *WebSocketHandler) handleInboundMessage(messageType int, payload []byte, sender *WsMessageSender) {
	if messageType != websocket.TextMessage {
		return
	}

	var envelope dto.ClientMessageEnvelope
	if err := json.Unmarshal(payload, &envelope); err != nil {
		slog.WarnContext(self.ctx, "Ignoring invalid inbound WebSocket payload", "error", err)
		return
	}

	switch envelope.Type {
	case dto.ClientEventTypes.CLIENTEVENTTYPEHELO.String():
		var message dto.HeloMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			slog.WarnContext(self.ctx, "Ignoring malformed helo message", "error", err)
			return
		}
		if err := message.Validate(); err != nil {
			slog.WarnContext(self.ctx, "Ignoring invalid helo message", "error", err)
			return
		}
		self.setHomeAssistantComponentConnection(message, sender)
		slog.InfoContext(self.ctx, "Home Assistant WebSocket handshake accepted", "component", message.Component, "version", message.Version, "entry_id", message.EntryID, "proto_v2", message.WantsV2())
	case dto.ClientEventTypes.CLIENTEVENTTYPEREPAIRLIFECYCLE.String():
		var message dto.RepairLifecycleMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			slog.WarnContext(self.ctx, "Ignoring malformed repair lifecycle message", "error", err)
			return
		}
		if err := message.Validate(); err != nil {
			slog.WarnContext(self.ctx, "Ignoring invalid repair lifecycle message", "error", err)
			return
		}
		if self.repairService != nil {
			if _, err := self.repairService.ApplyLifecycle(message); err != nil && !errors.Is(err, dto.ErrorNotFound) {
				slog.WarnContext(self.ctx, "Failed to apply repair lifecycle to repair service", "error", err, "repair_id", message.RepairID)
			}
		}
		slog.DebugContext(self.ctx, "Accepted Home Assistant repair lifecycle message", "repair_id", message.RepairID, "status", message.Status, "command_id", message.CommandID)

		// When the user confirms the "restart required" repair fix, restart Home Assistant.
		if message.Status == dto.RepairLifecycleStatusFixed && self.haComponentSvc != nil {
			if err := self.haComponentSvc.DismissRestartRequiredRepair(self.ctx); err != nil {
				slog.WarnContext(self.ctx, "Failed to dismiss restart-required repair after fix", "error", err)
			}
			if self.haService != nil {
				if err := self.haService.RestartHomeAssistant(self.ctx); err != nil {
					slog.WarnContext(self.ctx, "Failed to restart Home Assistant after repair fix", "error", err)
				}
			}
		}
	case dto.ClientEventTypes.CLIENTEVENTTYPEPROBLEMLIFECYCLE.String():
		var message dto.ProblemLifecycleMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			slog.WarnContext(self.ctx, "Ignoring malformed problem lifecycle message", "error", err)
			return
		}
		if err := message.Validate(); err != nil {
			slog.WarnContext(self.ctx, "Ignoring invalid problem lifecycle message", "error", err)
			return
		}
		if self.problemService != nil {
			if _, err := self.problemService.ApplyLifecycle(message.ProblemKey, message.Status, message.Error); err != nil && !errors.Is(err, dto.ErrorNotFound) {
				slog.WarnContext(self.ctx, "Failed to apply problem lifecycle to problem service", "error", err, "problem_key", message.ProblemKey)
			}
		}
		slog.DebugContext(self.ctx, "Accepted Home Assistant problem lifecycle message", "problem_key", message.ProblemKey, "status", message.Status)

		if message.Status == dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSFIXED && message.ProblemKey == "custom_component_restart_required" && self.haComponentSvc != nil {
			if err := self.haComponentSvc.DismissRestartRequiredRepair(self.ctx); err != nil {
				slog.WarnContext(self.ctx, "Failed to dismiss restart-required problem after fix", "error", err)
			}
			if self.haService != nil {
				if err := self.haService.RestartHomeAssistant(self.ctx); err != nil {
					slog.WarnContext(self.ctx, "Failed to restart Home Assistant after problem fix", "error", err)
				}
			}
		}
	case dto.ClientEventTypes.CLIENTEVENTTYPEHADROPBOXTOKEN.String():
		var message dto.HaDropboxTokenMessage
		if err := json.Unmarshal(payload, &message); err != nil {
			slog.WarnContext(self.ctx, "Ignoring malformed ha_dropbox_token message", "error", err)
			return
		}
		if err := message.Validate(); err != nil {
			slog.WarnContext(self.ctx, "Ignoring invalid ha_dropbox_token message", "error", err)
			return
		}
		if self.rcloneService == nil {
			slog.WarnContext(self.ctx, "Ignoring ha_dropbox_token: rclone service not available")
			return
		}
		if err := self.rcloneService.SetHaDropboxToken(message); err != nil {
			slog.WarnContext(self.ctx, "Failed to store ha_dropbox_token", "error", err)
			return
		}
		slog.InfoContext(self.ctx, "Accepted ha_dropbox_token from Home Assistant", "account_label", message.AccountLabel)
	default:
		slog.WarnContext(self.ctx, "Ignoring unsupported inbound WebSocket message type", "type", envelope.Type)
	}
}

func (self *WebSocketHandler) readInboundMessages(
	conn *websocket.Conn,
	readErr chan<- error,
	sender *WsMessageSender,
	resolveNegotiation func(v2 bool),
	markFirstMessageReceived func() bool,
) {
	defer close(readErr)
	first := true

	for {
		messageType, payload, err := conn.ReadMessage()
		if err != nil {
			if first && resolveNegotiation != nil {
				resolveNegotiation(false)
			}
			readErr <- err
			return
		}

		if err := conn.SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
			if first && resolveNegotiation != nil {
				resolveNegotiation(false)
			}
			readErr <- err
			return
		}

		if first {
			first = false
			if markFirstMessageReceived != nil {
				markFirstMessageReceived()
			}
			v2 := false
			if messageType == websocket.TextMessage {
				var envelope dto.ClientMessageEnvelope
				if err := json.Unmarshal(payload, &envelope); err == nil && envelope.Type == dto.ClientEventTypes.CLIENTEVENTTYPEHELO.String() {
					var helo dto.HeloMessage
					if err := json.Unmarshal(payload, &helo); err == nil && helo.Validate() == nil {
						v2 = helo.WantsV2()
					}
				}
			}
			if resolveNegotiation != nil {
				resolveNegotiation(v2)
			}
		}

		self.handleInboundMessage(messageType, payload, sender)
	}
}

// HandleWebSocket handles the WebSocket upgrade and connection
// This method should be called from an HTTP handler that matches the /ws path
func (self *WebSocketHandler) HandleWebSocket(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if recoverErr := recover(); recoverErr != nil {
			slog.ErrorContext(self.ctx, "WebSocket handler panicked", "panic", recoverErr)
		}
	}()

	if self.ctx.Err() != nil {
		http.Error(w, "service shutting down", http.StatusServiceUnavailable)
		return
	}

	conn, err := self.upgrader.Upgrade(w, r, nil)
	if err != nil {
		// A failed handshake means the peer is not speaking WebSocket
		// (health probes or plain-HTTP fetches of /ws). The upgrader already
		// answered with an HTTP error, so this is client-caused noise, not a
		// server fault: log at debug without a stack trace.
		if _, ok := errors.AsType[websocket.HandshakeError](err); ok {
			tlog.DebugContext(self.ctx, "Ignoring non-WebSocket request to /ws", "remote", r.RemoteAddr, "error", err)
			return
		}
		slog.ErrorContext(self.ctx, "Failed to upgrade connection to WebSocket", "error", err)
		return
	}
	defer self.clearHomeAssistantComponentConnection()
	defer conn.Close()

	// Handle ping/pong for connection health
	if err := conn.SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
		slog.WarnContext(self.ctx, "Failed to set initial WebSocket read deadline", "error", err)
		return
	}
	conn.SetPingHandler(func(appData string) error {
		if err := conn.SetReadDeadline(time.Now().Add(60 * time.Second)); err != nil {
			return err
		}
		return conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(5*time.Second))
	})
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(60 * time.Second))
	})

	slog.DebugContext(self.ctx, "WebSocket client connected")

	wsMessageSender := &WsMessageSender{
		Connection: conn,
		ObjectMap:  self.ObjectMap,
		Mutex:      sync.Mutex{},
	}
	if self.ctx.Err() != nil {
		slog.DebugContext(self.ctx, "Skipping WebSocket channel processing during shutdown")
		return
	}

	negotiationResolved := make(chan struct{})
	var negotiationMu sync.Mutex
	negotiationDone := false
	var firstMessageReceived bool
	resolveNegotiation := func(v2 bool) {
		negotiationMu.Lock()
		defer negotiationMu.Unlock()
		if negotiationDone {
			return
		}
		negotiationDone = true
		wsMessageSender.SetProtocolV2(v2)
		close(negotiationResolved)
	}
	markFirstMessageReceived := func() bool {
		negotiationMu.Lock()
		defer negotiationMu.Unlock()
		if firstMessageReceived {
			return false
		}
		firstMessageReceived = true
		return true
	}

	readErr := make(chan error, 1)
	go self.readInboundMessages(conn, readErr, wsMessageSender, resolveNegotiation, markFirstMessageReceived)

	// Resolve protocol negotiation before starting the broadcaster so v2 clients cannot
	// nondeterministically receive an initial v1 frame (and so seq stays per-connection).
	select {
	case <-negotiationResolved:
	case <-time.After(200 * time.Millisecond):
		negotiationMu.Lock()
		if !negotiationDone && !firstMessageReceived {
			negotiationDone = true
			wsMessageSender.SetProtocolV2(false)
			close(negotiationResolved)
		}
		waitForReadLoop := !negotiationDone && firstMessageReceived
		negotiationMu.Unlock()
		if waitForReadLoop {
			select {
			case <-negotiationResolved:
			case <-self.ctx.Done():
				resolveNegotiation(false)
				return
			}
		}
	case <-self.ctx.Done():
		resolveNegotiation(false)
		return
	}

	go self.broadcaster.ProcessWebSocketChannel(wsMessageSender.SendFunc)

	// Start ping ticker
	pingTicker := time.NewTicker(30 * time.Second)
	defer pingTicker.Stop()

	for {
		select {
		case <-self.ctx.Done():
			return
		case err, ok := <-readErr:
			if !ok {
				return
			}
			if websocket.IsCloseError(err, websocket.CloseNormalClosure, websocket.CloseGoingAway) || errors.Is(err, io.EOF) {
				tlog.TraceContext(self.ctx, "WebSocket client disconnected", "err", err)
				return
			}
			tlog.TraceContext(self.ctx, "Inbound WebSocket reader stopped", "err", err)
			return
		case <-pingTicker.C:
			// Send ping to keep connection alive
			err := wsMessageSender.SendPing()
			if err != nil {
				tlog.TraceContext(self.ctx, "Error sending ping to WebSocket client", "err", err)
				return
			}
		}
	}
}

func (self *WebSocketHandler) RegisterWs(router *mux.Router) {
	router.HandleFunc("/ws", self.HandleWebSocket)
}
