# Proposal

## Why

Review of the merged block-push change (`stream-block-publish`) found a memory
exposure on the public consumer gRPC listener. With `stream_publish_enable` on,
that listener raises its receive limit to the largest compressed gossip block
plus 64 KiB (about 11.7 MiB), because the one listener serves both readers and
pushers. gRPC decodes a whole message before any push check runs, so any holder
of a read-only consumer token can make the gateway buffer about 11.7 MiB per
message. With the default cap of 256 streams that is about 3 GiB.

The loopback rule for `stream_grpc_addr` does not close this: an on-box TLS
terminator that proxies public consumers to the loopback consumer port reaches
the same listener, so the rule is ineffective in that common topology.

## What Changes

- Block push moves to its own listener, `stream_publish_grpc_addr`, served by a
  second gRPC server for the same stream service. It uses the same
  authentication, heartbeat and re-verification, and keeps the large receive
  limit. It has its own connection limiter (same caps as the public
  listeners), so public consumers cannot fill its slots.
- The public `stream_grpc_addr` listener never publishes. A block pushed there
  is denied: the push counts as `denied` and the stream ends with
  `PermissionDenied`. Exceptions: a message over 64 KiB is rejected by gRPC
  first (`ResourceExhausted`, nothing counted), and a block whose current token
  no longer verifies ends with `Unauthenticated` (counted `denied`).
- The public `stream_grpc_addr` listener accepts client messages up to 64 KiB,
  with publish on or off. A larger message ends the stream with
  `ResourceExhausted`.
- New key `stream_publish_grpc_addr` (`OPT_STREAM_PUBLISH_GRPC_ADDR`), default
  `127.0.0.1:9602`. It is used only when `stream_publish_enable` is on.
- The loopback IP literal rule moves from `stream_grpc_addr` to
  `stream_publish_grpc_addr`, which must also have a non-zero port and differ
  from `stream_addr` and `stream_grpc_addr`. `stream_grpc_addr` may be any
  address the stream exposure rules allow.
- **BREAKING**: the client message limit on `stream_grpc_addr` drops from 4 MiB
  (publish off) or about 11.7 MiB (publish on) to 64 KiB. Pushers must connect
  to `stream_publish_grpc_addr`; a push on `stream_grpc_addr` is denied.

Non-goals:

- No proto or wire change: same RPC, same messages.
- No TLS on the push listener.
- No rate limiting and no block signature check.
- A shared limiter across all listeners, and per-listener cap settings.
- WebSocket is unchanged.
- No user docs version: publish is not documented in `docs/versions` yet.
- No per-listener labels on logs or metrics.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `stream-block-publish`: push is accepted only on a separate loopback
  listener, and the public consumer listener has a 64 KiB receive limit.

## Impact

- Config: new `stream_publish_grpc_addr` / `OPT_STREAM_PUBLISH_GRPC_ADDR`
  (default `127.0.0.1:9602`); the loopback check on `stream_grpc_addr` moves to
  it. `config/sample.app_conf.yml` is updated.
- New listener on port 9602 when publish is on; `SECURITY.md` lists it.
- Wire compatibility: none. Read-only clients are unaffected unless they send
  messages above 64 KiB.
- Metrics: no new or changed metric names. `stream_publish_total{outcome}` and
  the connection count covers both listeners; the oldest-connection gauge
  covers only the WS and public gRPC listeners.
- CL client compatibility: none.
- Docs: ADR-0011 is amended and `AGENTS.md` shutdown order is updated.
- External follow-ups: the turbonet gateway-bridge must point its
  `gateway_grpc_addr` at `127.0.0.1:9602`; infrastructure ansible must render
  `stream_publish_grpc_addr` wherever publish is enabled.
- Rollback: point pushers back at the old address and deploy the previous
  gateway version.
- Archive order: this change modifies a capability whose spec lands only when
  `stream-block-publish` is archived. Archive `stream-block-publish` before this
  change.
