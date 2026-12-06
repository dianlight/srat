"""WebSocket client for SRAT real-time updates.

Connects to the SRAT backend WebSocket endpoint (/ws) using the gorilla/websocket
protocol.  The backend sends text frames whose payload uses SSE-style formatting
for backwards compatibility::

    id: <sequence>
    event: <event_type>
    data: <json_payload>

Authentication uses the ``X-Remote-User-Id`` header required by the HA
middleware (see ``backend/src/server/ha_middleware.go``).
"""

from __future__ import annotations

import asyncio
from collections.abc import Awaitable, Callable
import contextlib
import json
import logging
from pathlib import Path
from typing import Any

import aiohttp
from homeassistant.core import HomeAssistant, callback
from homeassistant.helpers.aiohttp_client import async_get_clientsession

from .connection import homeassistant_auth_headers, iter_connection_hosts
from .sse_parser import parse_sse_frame

_LOGGER = logging.getLogger(__name__)

_MANIFEST_PATH = Path(__file__).with_name("manifest.json")


def _load_integration_version() -> str:
    """Load the integration version from the manifest."""
    try:
        manifest = json.loads(_MANIFEST_PATH.read_text(encoding="utf-8"))
    except (FileNotFoundError, OSError, json.JSONDecodeError):
        _LOGGER.warning("Unable to load SRAT integration version from manifest")
        return "0.0.0"

    version = manifest.get("version")
    if isinstance(version, str) and version:
        return version

    _LOGGER.warning("SRAT integration manifest version missing or invalid")
    return "0.0.0"


INTEGRATION_VERSION = _load_integration_version()


class SRATWebSocketClient:
    """WebSocket client for SRAT real-time updates.

    Connects to the ``/ws`` endpoint using the WebSocket protocol with
    automatic reconnection and ping/pong keep-alive.
    """

    def __init__(
        self,
        hass: HomeAssistant,
        host: str,
        port: int,
        reconnect_interval: int = 5,
        integration_version: str | None = None,
        addon_slug: str | None = None,
        endpoint_resolver: Callable[[], Awaitable[tuple[str, int]]] | None = None,
    ) -> None:
        """Initialize the SRAT WebSocket client."""
        self._hass = hass
        self._host = host
        self._port = port
        self._connection_hosts = iter_connection_hosts(host, addon_slug)
        self._reconnect_interval = reconnect_interval
        self._integration_version = integration_version or INTEGRATION_VERSION
        self._addon_slug = addon_slug
        self._listeners: dict[str, list[Callable[[Any], None]]] = {}
        self._task: asyncio.Task | None = None
        self._connected = False
        self._should_reconnect = True
        self._ws: aiohttp.ClientWebSocketResponse | None = None
        self._send_lock = asyncio.Lock()
        self._endpoint_resolver = endpoint_resolver
        self._connection_start_time: float | None = None
        self._last_seq: int | None = None

    async def _refresh_connection_endpoint(self) -> None:
        """Refresh host/port when a dynamic endpoint resolver is configured."""
        if self._endpoint_resolver is None:
            return

        try:
            host, port = await self._endpoint_resolver()
        except Exception:
            _LOGGER.debug(
                "Failed to refresh SRAT endpoint from resolver", exc_info=True
            )
            return

        self._host = host
        self._port = port
        # Preserve existing host fallback behavior for hostnames like core-*/local-*.
        self._connection_hosts = iter_connection_hosts(host, self._addon_slug)

    def _start_listener_task(self) -> None:
        """Start (or restart) the listener background task."""
        task = self._hass.async_create_background_task(
            self._listen_loop(), "srat_ws_listener"
        )
        task.add_done_callback(self._on_listener_task_done)
        self._task = task

    def _on_listener_task_done(self, task: asyncio.Task) -> None:
        """Log listener task completion; watchdog owns restart (single watchdog)."""
        if not self._should_reconnect:
            return

        if task.cancelled():
            return

        exc = task.exception()
        if exc is not None:
            _LOGGER.warning(
                "SRAT WebSocket listener task crashed (%s); watchdog will restart",
                exc,
            )
        else:
            _LOGGER.warning(
                "SRAT WebSocket listener task stopped unexpectedly; watchdog will restart"
            )

    @property
    def connected(self) -> bool:
        """Return whether the client is connected."""
        return self._connected

    @callback
    def register_listener(
        self, event_type: str, listener: Callable[[Any], None]
    ) -> Callable[[], None]:
        """Register a listener for a specific event type.

        Returns a callable to unregister the listener.
        """
        self._listeners.setdefault(event_type, []).append(listener)

        def _remove_listener() -> None:
            try:
                self._listeners[event_type].remove(listener)
            except (ValueError, KeyError):
                return
            if not self._listeners[event_type]:
                del self._listeners[event_type]

        return _remove_listener

    async def async_connect(self) -> None:
        """Start the WebSocket connection."""
        self._should_reconnect = True
        if self._task is not None and not self._task.done():
            return
        self._start_listener_task()

    async def async_ensure_running(self) -> None:
        """Ensure the listener task is running while reconnect is enabled."""
        if not self._should_reconnect:
            return
        if self._task is None or self._task.done():
            _LOGGER.warning("SRAT WebSocket listener task not running; restarting")
            self._start_listener_task()

    async def async_disconnect(self) -> None:
        """Disconnect from the WebSocket."""
        self._should_reconnect = False
        if self._task and not self._task.done():
            self._task.cancel()
            with contextlib.suppress(asyncio.CancelledError):
                await self._task
        self._connected = False

    async def _listen_loop(self) -> None:
        """Main WebSocket listen loop with automatic reconnection."""
        session = async_get_clientsession(self._hass)
        headers = homeassistant_auth_headers()

        while self._should_reconnect:
            reconnect_reason = "WebSocket closed"
            was_connected = False

            await self._refresh_connection_endpoint()

            for candidate_host in self._connection_hosts:
                url = f"ws://{candidate_host}:{self._port}/ws"
                try:
                    _LOGGER.debug("Connecting to SRAT WebSocket at %s", url)
                    async with session.ws_connect(
                        url,
                        headers=headers,
                        heartbeat=30,
                        autoclose=True,
                        autoping=True,
                    ) as ws:
                        self._connected = True
                        was_connected = True
                        self._ws = ws
                        self._connection_start_time = self._hass.loop.time()
                        self._last_seq = None
                        _LOGGER.info("Connected to SRAT WebSocket at %s", url)
                        await self._send_helo(ws)

                        clean_close = False
                        async for msg in ws:
                            if msg.type == aiohttp.WSMsgType.TEXT:
                                self._parse_ws_message(msg.data)
                            elif msg.type == aiohttp.WSMsgType.ERROR:
                                reconnect_reason = str(ws.exception())
                                _LOGGER.warning(
                                    "SRAT WebSocket error: %s", ws.exception()
                                )
                                break
                            elif msg.type in (
                                aiohttp.WSMsgType.CLOSE,
                                aiohttp.WSMsgType.CLOSING,
                                aiohttp.WSMsgType.CLOSED,
                            ):
                                _LOGGER.debug("SRAT WebSocket closed")
                                clean_close = True
                                break
                        else:
                            # The WebSocket connection was closed cleanly
                            # but we didn't receive a close message in the iteration
                            # (e.g., connection closed immediately after helo)
                            clean_close = True
                        break  # Successfully connected, break out of host loop
                except (
                    aiohttp.ClientError,
                    ConnectionError,
                    OSError,
                    RuntimeError,
                    TimeoutError,
                ) as err:
                    reconnect_reason = str(err)
                    self._connected = False
                    self._ws = None
                    _LOGGER.debug(
                        "SRAT WebSocket connection failed for %s: %s",
                        url,
                        err,
                    )
                    continue  # Try next host
                except asyncio.CancelledError:
                    _LOGGER.debug("SRAT WebSocket listener cancelled")
                    self._should_reconnect = False
                    break

            self._connected = False
            if not self._should_reconnect:
                break

            if was_connected:
                # Flap detection: if previous connection was short-lived, apply backoff
                now = self._hass.loop.time()
                if self._connection_start_time is not None:
                    connection_duration = now - self._connection_start_time
                    # If connection lasted less than 5 seconds, treat as a flap
                    if connection_duration < 5.0 and not clean_close:
                        _LOGGER.warning(
                            "SRAT WebSocket connection lost (%s) after %.1fs (flap detected), "
                            "reconnecting in %ss",
                            reconnect_reason,
                            connection_duration,
                            self._reconnect_interval,
                        )
                        try:
                            await asyncio.sleep(self._reconnect_interval)
                        except asyncio.CancelledError:
                            self._should_reconnect = False
                            break
                    else:
                        _LOGGER.warning(
                            "SRAT WebSocket connection lost (%s) after %.1fs, reconnecting immediately",
                            reconnect_reason,
                            connection_duration,
                        )
                else:
                    # Fallback if we didn't track start time
                    _LOGGER.warning(
                        "SRAT WebSocket connection lost (%s), reconnecting immediately",
                        reconnect_reason,
                    )
            else:
                _LOGGER.warning(
                    "SRAT WebSocket connection failed (%s), reconnecting in %ss",
                    reconnect_reason,
                    self._reconnect_interval,
                )
                try:
                    await asyncio.sleep(self._reconnect_interval)
                except asyncio.CancelledError:
                    self._should_reconnect = False
                    break

    async def _send_helo(self, ws: aiohttp.ClientWebSocketResponse) -> None:
        """Send HELO message to the SRAT backend."""
        payload: dict[str, Any] = {
            "type": "helo",
            "component": "srat",
            "version": self._integration_version,
            "ha_version": None,
            "entry_id": None,
            "capabilities": ["ws_v2"],
            "protocol_version": 2,
        }
        if self._addon_slug:
            payload["addon_slug"] = self._addon_slug
        await self._ws_send_json(ws, payload)

    async def _ws_send_json(
        self, ws: aiohttp.ClientWebSocketResponse, message: dict[str, Any]
    ) -> None:
        """Send a JSON message over the WebSocket."""
        async with self._send_lock:
            await ws.send_json(message)

    def _parse_ws_message(self, data: str) -> None:
        """Parse a WebSocket message (v2 JSON envelope or v1 SSE frame)."""
        event: str | None = None
        payload: Any = None

        # v2 JSON envelope: {"v":2,"event":"...","seq":...,"id":...,"ts":...,"data":...}
        parsed: Any = None
        try:
            parsed = json.loads(data)
        except (json.JSONDecodeError, TypeError, ValueError):
            parsed = None

        if isinstance(parsed, dict) and parsed.get("v") == 2 and "event" in parsed:
            event = parsed.get("event")
            if not isinstance(event, str) or not event:
                _LOGGER.debug("Malformed SRAT WS v2 frame: missing event")
                return

            seq = parsed.get("seq")
            if isinstance(seq, int) and not isinstance(seq, bool):
                last_seq = self._last_seq
                if last_seq is not None and seq <= last_seq:
                    _LOGGER.debug(
                        "Dropping stale/duplicate SRAT WS v2 frame: event=%s seq=%s last_seq=%s",
                        event,
                        seq,
                        last_seq,
                    )
                    return
                if last_seq is not None and seq > last_seq + 1:
                    _LOGGER.debug(
                        "SRAT WS v2 sequence gap: event=%s seq=%s last_seq=%s",
                        event,
                        seq,
                        last_seq,
                    )
                self._last_seq = seq
            elif seq is not None:
                _LOGGER.debug(
                    "Malformed SRAT WS v2 frame: invalid seq type %s",
                    type(seq).__name__,
                )

            payload = parsed.get("data", {})
            if payload is None:
                payload = {}
        else:
            frame = parse_sse_frame(data)
            if frame is None:
                return
            event = frame["event"]
            data_str = frame["data"]
            try:
                payload = json.loads(data_str) if data_str else {}
            except json.JSONDecodeError as err:
                _LOGGER.debug("Failed to parse WS message: %s", err)
                return

        for listener in list(self._listeners.get(event, [])):
            try:
                listener(payload)
            except Exception:
                _LOGGER.exception("SRAT WS listener failed for event %s", event)

    async def async_send_repair_lifecycle_event(
        self,
        *,
        repair_id: str,
        status: str,
        command_id: str | None = None,
        error: str | None = None,
        details: dict[str, Any] | None = None,
    ) -> None:
        """Send a repair lifecycle event to the backend over the active WebSocket."""
        if not self._connected or self._ws is None:
            _LOGGER.debug(
                "Skipping repair lifecycle send while disconnected: %s/%s",
                repair_id,
                status,
            )
            return

        payload: dict[str, Any] = {
            "repair_id": repair_id,
            "status": status,
        }
        if command_id is not None:
            payload["command_id"] = command_id
        if error is not None:
            payload["error"] = error
        if details is not None:
            payload["details"] = details

        await self._ws_send_json(
            self._ws, {"event": "repair_lifecycle", "data": payload}
        )

    async def async_send_ha_dropbox_token(
        self,
        *,
        token_json: str,
        client_id: str = "",
        client_secret: str = "",
        account_label: str = "",
    ) -> None:
        """Forward the HA Dropbox OAuth token to the backend (task 050)."""
        if not self._connected or self._ws is None:
            _LOGGER.debug("Skipping ha_dropbox_token send while disconnected")
            return

        payload: dict[str, Any] = {
            "type": "ha_dropbox_token",
            "token_json": token_json,
        }
        if client_id:
            payload["client_id"] = client_id
        if client_secret:
            payload["client_secret"] = client_secret
        if account_label:
            payload["account_label"] = account_label

        await self._ws_send_json(self._ws, payload)
