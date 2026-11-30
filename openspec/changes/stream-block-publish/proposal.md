# Proposal

## Why

The consumer block stream (ADR-0011) is read-only: a client can observe beacon
blocks but cannot hand one to the gateway. A trusted client may obtain a beacon
block elsewhere, and the gateway should relay that block to its consensus
client (CL) and to mump2p the same way it relays blocks from either network
today.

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
  from the CL or mump2p: it runs through the existing arrival path (decode,
  stream emit, stale check, dedup) and is published to mump2p and, through the
  existing CL forwarding gates, to the CL.
- Push is allowed only when all hold: the new config flag
  `stream_publish_enable` is on, stream auth is on, the current token carries
  the new `scope` grant `stream:publish`, and the token has not expired. A push
  with an expired token closes the stream with `Unauthenticated`; any other
  denied push closes it with `PermissionDenied`.
- `stream_publish_enable` cannot be combined with `stream_only`: push targets
  the CL, and `stream_only` has no CL host.
- **BREAKING** (config and read path): `stream_reauth_mode` is removed. With
  stream auth on, the gateway re-verifies the presented token every
  `stream_reauth_interval_sec`, and any failure ends the stream (gRPC
  `Unauthenticated`, WebSocket close `1008`). Keeping the token fresh is the
  client's job. An old config that still sets the key loads without error and
  gets the new behavior.
- The stream verifier starts reading the `scope` claim of `aud=stream` tokens.
  Reading the stream still needs no grant.
- No per-block acknowledgement. A new metric counts each push outcome, and the
  publish result per target network (CL, mump2p).
- Every telemetry function that switches on the block source gains a `stream`
  branch. Pushed blocks do not feed the gateway's own liveness signal (health
  check, last-block timestamp) or the centralized latency record.
- The gRPC server raises its receive limit above the largest gossip block.
- **BREAKING** (internal API only): `stream.ConsumerAuthenticator.Authenticate`
  returns the verified claims needed for the push check, not just the subject.

## Capabilities

### New Capabilities
- `stream-block-publish`: an authorized gRPC stream client pushes beacon blocks
  that the gateway publishes to the CL and mump2p under the source `stream`.

### Modified Capabilities

None. No main specs exist yet under `openspec/specs/`. The re-auth rule for the
read path is stated as a requirement of this change's spec.

## Impact

- Code: `pkg/service/stream` (gRPC server, WS server, auth, `transport.go`
  re-auth), `pkg/service/gossipsub-gateway`
  (push entry point, arrival path), `pkg/service/bootstrapper`, `pkg/entities`
  (`SourceStream`), `pkg/service/telemetry`, `pkg/config`, `cmd/main.go`
  (wiring order).
- API: `proto/.../stream/v1/stream.proto` gains a block field on
  `SubscribeRequest`; regenerated `stream.pb.go`. Existing clients are
  unaffected.
- Dependency: `optimum-common` gains `GrantStreamPublish = "stream:publish"`
  (can start as a local constant until released).
- External: the auth service must mint `aud=stream` tokens with
  `scope: "stream:publish"` for clients allowed to push.
- Config: `stream_reauth_mode` / `OPT_STREAM_REAUTH_MODE` is removed from
  `AppConfig`, its validation, and `config/sample.app_conf.yml`.
- Docs: ADR-0011 is amended — the "consumer write path" non-goal is lifted, the
  gRPC stream gains a write path, subscribers may receive client-pushed blocks,
  and the `observe`/`off` re-auth modes are gone. The next docs version and the
  release notes state the removed setting.
