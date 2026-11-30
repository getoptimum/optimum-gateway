# Proposal

## Why

The consumer block stream (ADR-0011) is read-only: a client can observe beacon
blocks but cannot hand one to the gateway. An internal company application
running in the same container may obtain a beacon block first, and the gateway
should relay that block to its consensus client (CL) and to mump2p the same way
it relays blocks from either network today.

Stream re-authentication ships in the transitional `observe` mode, which keeps
a stream open after its token stops verifying. Revocation lag is then bounded
by connection lifetime, not token lifetime. That mode existed for consumers
that could not refresh in-band; Mimir shows no live stream connections across
the fleet over the last 7 days, so the transition is no longer needed. A push
path makes the gap worse, so this change closes it.

## What Changes

- The gRPC `Subscribe` stream accepts a beacon block from the client: the gossip
  payload `snappy(SSZ(SignedBeaconBlock))`, bytes only. WebSocket stays
  read-only.
- New block source `stream`. A pushed block passes the same filters as a block
  from the CL or mump2p (decode, stale check, dedup), is emitted to stream
  subscribers, is reported to the bootstrapper with its arrival time recorded
  as the mump2p time, and is published to mump2p and, through the existing CL
  forwarding gates, to the CL.
- A pushed block never affects health: not the last-block age, not
  `cl_health`, not `mump2p_health`. Self-messages echoed back by the local
  mump2p node stop feeding health too.
- Push is allowed only when all hold: `stream_publish_enable` is on, stream
  auth is on, and the current token verifies at push time, carries the new
  `scope` grant `stream:publish`, and has a `chain_id` equal to the gateway's
  chain. A token that fails verification ends the stream with
  `Unauthenticated`; any other denied push ends it with `PermissionDenied`.
- `stream_publish_enable` requires `stream_enable`, `stream_require_auth`, a
  loopback `stream_grpc_addr`, and `stream_only` off (push targets the CL, and
  `stream_only` has no CL host).
- The gRPC server authenticates from metadata and admits the connection before
  it reads the first message. When publish is on, it raises its receive limit
  above the largest gossip block; otherwise the 4 MiB default stays.
- WebSocket gets the same refresh handling as gRPC: the read pump verifies each
  refresh and re-auth checks the latest accepted token.
- **BREAKING** (config and read path): `stream_reauth_mode` is removed. With
  stream auth on, the gateway re-verifies the presented token every
  `stream_reauth_interval_sec`, and any failure ends the stream (gRPC
  `Unauthenticated`, WebSocket close `1008`). A refresh that fails verification
  also ends the stream. Keeping the token fresh is the client's job. An old
  config that still sets the key loads without error and gets the new
  behavior.
- No per-block acknowledgement. A new metric `stream_publish_total{outcome}`
  counts each push.
- Telemetry that splits beacon-block events by source gains a `stream` label,
  including parse errors and first-seen.
- **BREAKING** (internal API only): `stream.ConsumerAuthenticator.Authenticate`
  returns an identity with the push right, not just the subject.

## Capabilities

### New Capabilities
- `stream-block-publish`: an authorized gRPC stream client pushes beacon blocks
  that the gateway publishes to the CL and mump2p under the source `stream`.

### Modified Capabilities

None. No main specs exist yet under `openspec/specs/`. The re-auth and health
rules for the read path are stated as requirements of this change's spec.

## Impact

- Code: `pkg/service/stream` (gRPC server, WS server, auth, `transport.go`
  re-auth), `pkg/service/gossipsub-gateway` (push entry point, arrival path,
  health inputs), `pkg/service/bootstrapper`, `pkg/entities` (`SourceStream`),
  `pkg/service/auth_token`, `pkg/service/telemetry`, `pkg/config`,
  `cmd/main.go` (wiring order).
- API: `proto/.../stream/v1/stream.proto` gains a block field on
  `SubscribeRequest` and an updated RPC comment; regenerated `stream.pb.go`.
  Existing clients are unaffected on the wire.
- Dependency: `optimum-common` gains `GrantStreamPublish = "stream:publish"`
  (can start as a local constant until released).
- External: the auth service must mint `aud=stream` tokens with
  `scope: "stream:publish"` and a `chain_id` for internal pushers only.
- Config: `stream_reauth_mode` / `OPT_STREAM_REAUTH_MODE` is removed from
  `AppConfig`, its validation, and `config/sample.app_conf.yml`.
- Docs: ADR-0011 is amended — the "consumer write path" non-goal is lifted, the
  gRPC stream gains a write path, subscribers may receive client-pushed blocks,
  and the `observe`/`off` re-auth modes are gone. The next docs version and the
  release notes state the removed setting.
