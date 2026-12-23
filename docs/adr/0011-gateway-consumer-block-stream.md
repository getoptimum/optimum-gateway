# ADR-0011: Gateway consumer block-stream API (WebSocket + gRPC)

**Status:** Approved (implemented)  
Amended 2026-09-08: gRPC keepalive enforcement and connection-age visibility.  
Amended 2026-09-08: in-band liveness heartbeat frame.  
Amended 2026-09-08: bidirectional `Subscribe` for in-band token refresh, and mid-stream re-authentication.  
Amended 2026-11-30: gRPC write path for internal pushers; re-auth modes removed.  
Amended 2026-12-08: block push moves to its own loopback listener; consumer listener receive limit 64 KiB.  
**Date:** 2026-08-05  

## Context

The gateway decodes each beacon-block arrival in `processBeaconBlockArrival()`
(`pkg/service/gossipsub-gateway/beacon_block_measures.go`), fed by the
`clMessages` and `mumP2PMessages` channels. We want operators to expose that
already-decoded stream to their own downstream consumers over WebSocket or gRPC,
gated per consumer.

Today the only HTTP surface is `pkg/routes/base.go` (`/health`, `/metrics`,
`/api/v1/self_info`, `GETOnly`) — there is no inbound-consumer path.

Two constraints shape the design:

* **New trust axis.** Existing auth (`auth_token`, `jwks_verifier`) is the
  gateway ↔ control-plane relationship: `OPT_API_KEY` mints the gateway's own
  JWT, and peer JWTs are verified at the handshake (`aud=p2p` / `services`).
  Consumers are a different relationship — operator ↔ its own consumers — and
  must never see `OPT_API_KEY`. They get their own credential.
* **Never backpressure the mesh.** Relay latency is the SLA, so fan-out to
  consumers must be non-blocking against the ingest goroutines. A stalled client
  must not slow forwarding.

## Decision

Add an opt-in, read-only consumer stream, off by default (same opt-in shape as
the Obol overlay). Four parts.

### 1. Broadcast hub (`pkg/service/streamhub`)

`processBeaconBlockArrival` runs **once per source observation** — before the
gateway's cross-path XXHash dedup (`isDuplicateMessage`) — so a block seen via
both libp2p and mump2p yields two events, one per `source`. The hub emits one
`BlockEvent` per observation into a fan-out. Event identity is
`(slot, proposer_index)`; consumers correlate the libp2p and mump2p views of the
same block by that identity and tell them apart by `source`.

The stream carries a small transport-neutral frame union, encoded per transport
(JSON/text over WS, proto over gRPC):

* `BlockEvent` — a block observation (metadata or raw; see Data model).
* `lagged` — a control frame sent after ring-buffer overflow, carrying the
  connection's cumulative `dropped` count so the consumer knows it missed events.

Each subscriber has a bounded ring buffer (default 64). On overflow the hub drops
the incoming event, increments the per-connection `dropped` counter, and sends a
`lagged` frame. The emit from ingest is a non-blocking send — it never waits on a
consumer, so a slow/stalled subscriber cannot backpressure ingest. At-most-once,
no replay (see Non-goals).

### 2. Two transports, one hub

WebSocket is read-only. gRPC is read-only except for gated internal pushers
(2026-11-30 amendment).

* **WebSocket** — `GET /api/v1/stream/blocks` on its own listener
  (`OPT_STREAM_ADDR`) and Fiber app, so `/metrics` and `/health` stay off the
  exposed port. Params: `mode=metadata|raw`, `topics=beacon_block`.
* **gRPC** — `BlockStreamService.Subscribe(SubscribeRequest) returns (stream
  BlockEvent)` on `OPT_STREAM_GRPC_ADDR`, from a new
  `proto/getoptimum/optimum_gateway/service/stream/v1/stream.proto`.

### 3. Auth — reuse the JWKS verifier

Consumers present a JWT minted by `auth.getoptimum.io` for a new audience
`stream`, verified against the JWKS the gateway already caches
(`OPT_REMOTE_AUTH_URL`) via `pkg/service/jwks_verifier`. Add
`AudStream = "stream"` next to `AudP2P` / `AudServices`.

* Token in the `Authorization` header for gRPC metadata and non-browser WS.
  Browsers cannot set WS request headers, so the token rides
  `Sec-WebSocket-Protocol`: the client offers two subprotocol values — a marker
  (`optimum.stream.v1`) and `bearer.<jwt>` — and the server authenticates from
  the `bearer.` value, selects **only the marker** as the negotiated subprotocol,
  and **never** echoes the token back as the selected subprotocol. Auth is
  verified **before** the subscriber is created / the WS upgrade completes;
  unauthenticated connections are rejected, never subscribed.
* No scope claim in v1 — `aud=stream` is the authorization. There is one topic
  (`beacon_block`), so a valid stream token grants read of the whole stream. The
  gateway still caps connections per `sub` and globally, but those caps are
  config-driven, not per-token. (If topics beyond `beacon_block` are added later,
  a scope claim can gate them then.) Since 2026-11-30 `scope` carries
  `stream:publish` for push; reading needs no scope.
* The verifier sits behind a `ConsumerAuthenticator` interface so an
  operator-local key mode can replace central auth later without touching the
  transport or hub. Interface now, local impl later.

### 4. Config (opt-in, off by default)

| Env / yaml                                                  | Default          | Purpose                                                         |
| ----------------------------------------------------------- | ---------------- | --------------------------------------------------------------- |
| `OPT_STREAM_ENABLE` / `stream_enable`                       | `false`          | Master switch for the consumer API.                             |
| `OPT_STREAM_ONLY` / `stream_only`                           | `false`          | Skip CL host/ingest; never publishes. Requires `stream_enable`. |
| `OPT_STREAM_ADDR` / `stream_addr`                           | `127.0.0.1:9600` | WebSocket/HTTP listener.                                        |
| `OPT_STREAM_GRPC_ADDR` / `stream_grpc_addr`                 | `127.0.0.1:9601` | gRPC listener.                                                  |
| `OPT_STREAM_REQUIRE_AUTH` / `stream_require_auth`           | `true`           | Verify consumer JWTs; `false` only for local dev.               |
| `OPT_STREAM_MAX_CONNS` / `stream_max_conns`                 | `256`            | Connection cap shared by WS and public gRPC; push has its own.  |
| `OPT_STREAM_MAX_CONNS_PER_SUB` / `stream_max_conns_per_sub` | `8`              | Per-subject connection cap.                                     |
| `OPT_STREAM_BUFFER_SIZE` / `stream_buffer_size`             | `64`             | Per-connection ring buffer depth (drop-on-overflow).            |

`OPT_REMOTE_AUTH_URL` (already present) supplies the JWKS/issuer.

### 5. Exposure

Both listeners bind to loopback by default, matching `pprof_addr`. Exposing a
consumer feed on every interface is something the operator opts into, not what
happens when they flip `stream_enable`.

| Topology                                            | Requirement                                                           |
| --------------------------------------------------- | --------------------------------------------------------------------- |
| Loopback bind (the default)                         | Nothing further.                                                      |
| Private network — VPC peering, WireGuard, Tailscale | Nothing further; the network layer supplies the encryption TLS would. |
| Public network                                      | TLS required, via a trusted terminating proxy.                        |

**Enforced at startup** (`validateStreamListener`, `pkg/config/config.go`): a
non-loopback bind requires `stream_require_auth=true`. An empty host counts as
non-loopback, so `:9600` does not slip through. Disabling auth is allowed only on
a loopback bind, for local dev.

**Not enforced, and cannot be:** the TLS obligation itself — the gateway cannot
detect whether a proxy terminates TLS in front of it. Native TLS is deliberately
not implemented; the proxy is the intended path and every real deployment already
has one. These two sentences are kept separate on purpose: one is a runtime check,
the other is an operator obligation, and blurring them hides which is which.

What TLS protects here is **not** block confidentiality — blocks are public
consensus data already broadcast on a public p2p network. It is:

1. **The consumer JWT**, which travels in the `Authorization` header or in a
   `bearer.<jwt>` `Sec-WebSocket-Protocol` offer for browsers (`bearerToken`,
   `pkg/service/stream/ws.go`). In plaintext it is sniffable and replayable until
   expiry. The blast radius is bounded — the stream is read-only by design, the
   connection caps still apply, and the key is centrally revocable — so this is a
   commercial exposure (unpaid access), not a safety one. Since 2026-11-30 this holds only for tokens without
   `stream:publish`; a token with that grant is valid on every push-enabled
   gateway of its chain and is a safety credential.
2. **Feed integrity**, which cuts differently by mode; see Data model below.

Read/idle timeouts, max frame size, and the connection caps are the other DoS
mitigations — see Consequences.

### Data model — `BlockEvent`

Two modes, both from the existing decode point:

* **metadata**: `slot`, `proposer_index`, `parent_root`, `state_root`,
  `block_size_bytes`, `topic`, `source` (`libp2p`|`mump2p`|`stream`), `received_at_ms`,
  `gateway_id`, `fork_digest`, `stale`.
* **raw**: the above plus the verbatim `ssz_snappy` bytes.

`DecodeBeaconBlockHeader` doesn't return a real `body_root`, so `block_root`
isn't cheaply derivable in metadata mode. It's left to raw mode (consumer-side)
or a later change rather than adding an SSZ decode on the hot path.

**What a consumer can verify.** The two modes carry different trust
requirements, and integrators need to know which they're in:

* **Raw mode degrades gracefully.** `Raw` is the verbatim `ssz_snappy`
  `SignedBeaconBlock`, so a consumer holding beacon state can check the proposer
  signature. Fabricated blocks are detectable consumer-side with no gateway
  signing.
* **Metadata mode does not.** `slot`, `proposer_index`, `parent_root`,
  `state_root` and friends arrive as gateway assertions with nothing to check
  them against.
* **Timing fields are unverifiable in both modes.** `received_at_ms`,
  `gateway_id`, and `stale` are gateway claims by construction — and for a
  latency-sensitive consumer they are the most valuable thing in the payload, so
  they are exactly what an on-path attacker would target.

**Metadata mode and all timing fields therefore require a trusted transport.**
Signing events gateway-side would close this without confidentiality, and the
gateway already holds an identity key — but it puts per-event crypto on a hot
path to reimplement, worse, what the proxy already provides. Not doing it.

### Keepalive enforcement and connection-age visibility (amended 2026-09-08)

Two gaps that only matter once a consumer holds a stream for weeks.

**Client keepalives were rejected.** gRPC-Go's `EnforcementPolicy` defaults to
`MinTime` 5m with `PermitWithoutStream` false, while this server pings every
54s. A consumer that enabled client keepalive at any rate useful to a
long-lived stream was therefore answered with GOAWAY `too_many_pings`: the
obvious mitigation for a stream dying to NAT or conntrack expiry made things
worse. `stream_keepalive_min_time_sec` now sets `MinTime`, with
`PermitWithoutStream: true`.

| Env / yaml                                                            | Default | Purpose                                 |
| --------------------------------------------------------------------- | ------- | --------------------------------------- |
| `OPT_STREAM_KEEPALIVE_MIN_TIME_SEC` / `stream_keepalive_min_time_sec` | `20`    | Shortest client ping interval accepted. |

It has to stay below the interval consumers are documented to use, so the
documented 30s and this 20s move together.

**Connection lifetime was invisible.** Authentication happens once, at
subscribe time (§3), so the age of the oldest live connection is the upper
bound on how long the gateway has trusted a single check. Nothing published
that. `ConnLimiter` now records each admitted connection's start time, keyed by
an id returned from `acquire` and passed back to `release`, so releasing a
newer connection cannot be mistaken for releasing the oldest.

The exported series is `mump2p_stream_oldest_connection_started_seconds`, a
**start timestamp rather than an age**. A timestamp stays correct between
scrapes and needs no ticker to keep it fresh; the age is `time() - <value>` at
query time. Zero means no connection is open. This follows the same convention
as the terminator's `stream_tls_cert_not_after_seconds`.

### Liveness heartbeat (amended 2026-09-08)

**A starved stream was indistinguishable from a quiet one.** The frame union
above is `BlockEvent` and `lagged` only, so silence carried no information. If
ingest stops, the gateway emits nothing while the connection stays healthy on
transport PINGs, and the consumer waits indefinitely with no data and no error.

Nothing in the path can backstop this. Measured against nginx 1.24 with
`grpc_read_timeout 10s` and a data-flowing control, the timer is reset by the
gateway's own PINGs: with PINGs on, a stream that had delivered at least one
block survived until the client's own 40s deadline; with PINGs off it was cut
in 11s. The gateway PINGs every 54s, so on any established stream that timeout
never fires regardless of its value. Only an in-band frame closes the gap.

The frame union therefore gains a third member:

* `heartbeat` — sent every `stream_heartbeat_interval_sec` whether or not
  blocks are flowing, carrying `last_slot` (the last slot written to that
  connection), `expected_slot` (from the wall clock) and `silence_ms`.

It is emitted from each transport's send loop, **never from the hub**. A
hub-sourced heartbeat would be dropped by the ring buffer exactly when liveness
proof matters most, would increment that connection's `dropped` counter and
fire a **false** `lagged` frame, and would need a frame-kind field on
`streamhub.BlockEvent`, polluting the ingest hot path.

| Env / yaml                                                            | Default | Purpose                                |
| --------------------------------------------------------------------- | ------- | -------------------------------------- |
| `OPT_STREAM_HEARTBEAT_INTERVAL_SEC` / `stream_heartbeat_interval_sec` | `20`    | Liveness frame interval; `0` disables. |

The field shape follows the downstream `Heartbeat` record `optimum-stream`
already synthesizes for its own consumers, rather than inventing a second
vocabulary for the same idea, so it can pass the signal straight through
instead of inferring silence locally.

### Bidirectional Subscribe and mid-stream re-auth (amended 2026-09-08)

*Partly superseded 2026-11-30: `stream_reauth_mode` is removed and the gRPC client stream gains a push path (see below).*

**Auth was checked once and never again.** `Authenticate` runs at subscribe
time only (§3), so a weeks-long stream honors a one-hour token for weeks and a
revoked key keeps streaming. Connection age bounds the exposure, which is why
it is now published, but nothing shortened it.

`Subscribe` therefore becomes bidirectional: the client stream carries the
selection message first, then a refreshed JWT whenever the consumer has one.
The token a connection last presented is re-verified every
`stream_reauth_interval_sec`, gated by `stream_reauth_mode`. Re-verification
needs no new interface: the verifier already checks `exp`, so re-running
`Authenticate` on the current token surfaces expiry as a failure.

| Env / yaml                                                      | Default   | Purpose                                                                    |
| --------------------------------------------------------------- | --------- | -------------------------------------------------------------------------- |
| `OPT_STREAM_REAUTH_MODE` / `stream_reauth_mode`                 | `observe` | `off`, `observe` (count failures), or `enforce` (close `Unauthenticated`).  |
| `OPT_STREAM_REAUTH_INTERVAL_SEC` / `stream_reauth_interval_sec` | `60`      | Re-verification interval.                                                  |

It ships as `observe` because no existing consumer can refresh in-band yet;
`enforce` can only be turned on once they do.

This does **not** create a consumer write path, which stays a non-goal. The
client stream accepts exactly one field, `token`; nothing a consumer sends
reaches the hub, the mesh, or another subscriber.

Server-streaming to bidirectional streaming is wire-compatible: a client built
against the earlier stub sends one message and half-closes, which the new
handler serves unchanged. This is asserted by a test rather than assumed.
`buf breaking` flags the change under `RPC_SAME_CLIENT_STREAMING`; no per-rule
exception was added, because an exception would permanently permit future
client-streaming changes instead of recording this one. Regenerating against
the new proto *is* source-breaking at the call site, since `Subscribe` no
longer takes the request as an argument.

**`MaxConnectionAge` was considered and rejected** as a way to force
re-authentication. Because there is no replay (Non-goals), every forced
rotation is a permanent, customer-visible gap in the consumer's data. Paying a
guaranteed data loss on a fixed schedule to bound token staleness is the wrong
trade for this feed; in-band refresh bounds it without dropping a frame.

### Block push for internal pushers and enforced re-auth (amended 2026-11-30)

**The "consumer write path" non-goal is lifted.** The gRPC `Subscribe` client
stream gains a write path: an internal app can push a block into the gateway.

* **Gating.** Push needs `stream_publish_enable` (default `false`). Startup
  fails unless `stream_enable`, `stream_require_auth`, a loopback IP
  `stream_grpc_addr`, and `stream_only: false`. Loopback keeps the plaintext
  push token off the wire but is not a network boundary: a proxy in front of
  the gRPC listener, `network_mode: host`, or another container in the pod can
  reach it.
* **Authorization.** The `scope` claim carries the grant `stream:publish`, and
  a `chain_id` must match the gateway's chain (missing or unparsable denies). A
  token in the same message applies as a refresh first. Every push re-verifies
  the token. A denied push publishes nothing, counts `denied`, and ends the
  stream (`Unauthenticated` if the token no longer verifies, else
  `PermissionDenied`).
* **Accepted risk.** No signature check and no rate limit. A bad push reaches
  every gateway through mump2p and their CLs as `mump2p`, lowering gossipsub
  scores fleet-wide, and can take the subscriber dedup key of the real block.
  Only internal company apps get `stream:publish`.

**Trust note.** Every decodable authorized push reaches local subscribers
(pusher included) as `source = "stream"` before stale and duplicate checks.
Other gateways relay it as `mump2p`. Neither label proves a CL or mesh
observation. A consumer that needs validity checks the proposer signature in
raw mode.

**Re-auth is always enforced.** `stream_reauth_mode` and its `off` / `observe`
modes are removed. A config that still sets `stream_reauth_mode` loads; the key
has no effect. Any failed re-verification or rejected refresh ends the stream
(gRPC `Unauthenticated`, WebSocket `1008`). Consumers that never refresh are
cut at the first re-verification after their token expires.

### Separate push listener (amended 2026-12-08)

**This replaces the 2026-11-30 gating rule that required a loopback
`stream_grpc_addr`.** Push is served only on its own listener,
`stream_publish_grpc_addr` (`OPT_STREAM_PUBLISH_GRPC_ADDR`, default
`127.0.0.1:9602`), a second gRPC server for the same `Subscribe` RPC. The
address must be a loopback IP literal with a non-zero port and must differ from
`stream_addr` and `stream_grpc_addr`. It is opened only when
`stream_publish_enable` is on, and it has the same authentication, heartbeat and
re-auth. Its connection limiter is separate (same caps) so public consumers
cannot fill its slots; WS and public gRPC share one limiter. The push limiter
leaves the process-wide oldest-connection gauge to the public one.

The public `stream_grpc_addr` never publishes: a block there publishes nothing,
counts `denied` and ends the stream with `PermissionDenied`. A message over
64 KiB is rejected by gRPC first (`ResourceExhausted`, nothing counted), and a
block whose current token no longer verifies ends with `Unauthenticated`
(counted `denied`). It accepts client
messages up to 64 KiB, with publish on or off, so a read-token holder can no
longer make the gateway buffer a message of about 11.7 MiB per stream. The push
listener keeps the receive limit of the largest compressed gossip block plus
64 KiB.

**Why.** gRPC decodes the full message before the push check runs, so the
receive limit is the only bound, and one listener cannot be both small for
readers and large for pushers. The loopback rule did not help either: an
on-box TLS terminator that proxies public consumers to the loopback consumer
port reaches the same listener. A separate listener keeps the large limit off
every port that public consumers can reach, provided the proxy never forwards
to the push port.

## Architecture

```mermaid
flowchart LR
  CL[CL libp2p] --> CH[clMessages]
  MUM[mump2p mesh] --> MCH[mumP2PMessages]
  CH --> DEC[processBeaconBlockArrival<br/>decode once]
  MCH --> DEC
  DEC -->|forward| MESH[relay to mesh / CL]
  DEC -.non-blocking emit.-> HUB[(StreamHub<br/>bounded ring per sub)]
  HUB --> WS[WebSocket server<br/>OPT_STREAM_ADDR]
  HUB --> GRPC[gRPC server<br/>OPT_STREAM_GRPC_ADDR]
  HUB --> PUSH[gRPC push server<br/>OPT_STREAM_PUBLISH_GRPC_ADDR]
  PUSHER[internal pusher] --> PUSH
  WS --> AUTH{JWKS verify<br/>aud=stream}
  GRPC --> AUTH
  PUSH --> AUTH
  AUTH --> C1[consumer]
  AUTH --> C2[consumer]
```

## Alternatives considered

* **Transport:** WS-only (no typed path) or gRPC-only (not browser-native).
  Chose both on one hub.
* **Auth:** operator-local static keys or operator-signed JWTs — self-contained,
  but the operator owns key storage, rotation, and revocation. Chose central
  JWKS and kept the `ConsumerAuthenticator` seam for a local mode later.
* **Payload:** metadata-only (can't reconstruct the block) or raw-only (least
  convenient). Chose both.

## Consequences

* New public surface means DoS exposure — but only once an operator moves off the
  loopback default. Mitigations: auth-before-subscribe, connection caps (global +
  per-`sub`), read/idle timeouts, max frame size, WS keepalive, gRPC keepalive,
  TLS at the proxy.
* Central-auth coupling, bounded by the `ConsumerAuthenticator` seam.
* Drop-on-lag means slow consumers miss events — surfaced via `lagged`/`dropped`
  rather than silently.
* Requires the auth service to mint `aud=stream` tokens.
* Authentication is checked once per connection, so revocation lag is bounded
  by connection lifetime rather than token lifetime (amended 2026-09-08).
  `mump2p_stream_oldest_connection_started_seconds` is what makes that bound
  observable. Mid-stream re-auth shortens it. Since 2026-11-30 it always enforces:
  a connection whose token stops verifying is closed
  (`mump2p_stream_reauth_failures_total` counts periodic re-verification
  closes; rejected refreshes count in `mump2p_stream_auth_failures_total`).

## Non-goals (v1)

* Replay/backfill or a last-N buffer for late joiners.
* Topics beyond beacon blocks (attestations/aggregated later; a scope claim can
  gate them when they land).
* Any consumer write path — lifted 2026-11-30 for gated internal pushers on
  gRPC only. Ordinary consumers and WebSocket stay read-only.
