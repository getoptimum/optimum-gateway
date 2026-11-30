# Design

## Context

See `proposal.md` (Why) and `specs/stream-block-publish/spec.md` for the
required behavior. Current code that shapes the approach:

- `GRPCServer.Subscribe` (`pkg/service/stream/grpc.go`) reads the first
  `SubscribeRequest` before it authenticates from metadata and acquires a
  connection slot; the per-connection `maxConcurrentStreams=256` is the only
  bound before auth. It then starts `recvTokens` on its own goroutine. The send
  loop is the only writer and the only place that returns a status. It applies
  refreshed tokens (`connAuth.accept`, which ignores a failed refresh) and runs
  periodic re-auth (`connAuth.reverify`), which cuts a stream only in `enforce`
  mode (default `observe`) with `Unauthenticated` ("token expired, refresh
  required"); WS closes with `1008`. In `off` mode no re-auth ticker runs.
  `connAuth.failing` exists only to log the `observe` transition once. The
  refresh channel (`offerLatest`) and the re-auth tick are separate `select`
  arms, so a tick can check a token whose refresh is still queued.
- `ConsumerAuthenticator.Authenticate` returns only the subject. WS and gRPC both
  use it. `VerifyStreamToken` (`auth_token/manager.go`) checks only the
  audience; the p2p path also checks `chain_id`. `Verify` is local: it checks
  the signature against a cached, background-refreshed JWKS.
- `processBeaconBlockArrival` (`gossipsub-gateway/beacon_block_measures.go`)
  stamps `lastBlockReceivedAt` for every source, decodes, calls the
  bootstrapper, emits to the hub (deduplicated per source), and returns
  `(slot, forward bool)`. Stale means more than 3 slots away in either
  direction (`utils.DiffUint64`). It is called concurrently from the CL and
  mump2p ingest goroutines.
- Health reads `lastBlockReceivedAt` (`health.go`), `HealthCL()` and
  `HealthMUM()`. `RecordCLMessageAt` runs on every CL receive and inside
  `publishToCLTopic` (callers: mump2p beacon path, aggregated path).
  `RecordMumMessageAt` runs in `handleMessagesFromMumP2PNode` before the
  self-message check, so an echo of the gateway's own mump2p publish can keep
  `mump2p_health` green, and with `ExcludeSelfMessages=false` can also stamp
  `lastBlockReceivedAt`.
- `isDuplicateMessage` is a non-atomic `Get`+`Put` on a shared xxHash cache.
- `publishToCLTopic` returns `nil` when the topic is not subscribed.
  `ShouldForwardMessageToCLP2P` gates CL forwarding by the gateway's own type
  and token; `propagationDisabled` is the dynamic switch.
- Bootstrapper `composeBlockTelemetry` fills `MumSeenAtMs` for mump2p only when
  empty, and fills the mump2p peer fields while `UpstreamPeerID` is empty
  ("Publish sets t_mum_seen with no peer"). First-seen counts the first source
  of a slot.
- `cmd/main.go` builds the stream servers before the gateway service, because
  the gateway takes the hub as an emit sink; the gRPC server starts listening
  after `srvGateway.Run()`. Shutdown runs `cancel()`, then stops the stream
  servers, then the gateway.
- Telemetry switches on `entities.Source` with only `libp2p` and `mump2p`
  branches; `IncParseSSZError` sends every non-libp2p source to the mump2p
  bucket.
- In `stream_only` mode the CL host, libp2p subscriptions and CL ingest are
  off; mump2p runs.
- The gRPC server uses the default 4 MiB `MaxRecvMsgSize`;
  `consensus.MaxCompressedGossipSize()` is larger. `forkMgr` exposes the active
  digest but no slot-to-fork mapping.
- `optimum-common/pkg/config` loads YAML with a plain `yaml.Unmarshal`, so an
  unknown key is ignored rather than rejected.
- Mimir shows `mump2p_stream_reauth_failures_total` on 330 instances with zero
  increase, and a zero 7-day maximum of `sum(mump2p_stream_connections)` (1 h
  step). Gateways that do not push to Mimir are not visible.

## Goals / Non-Goals

**Goals:**
- Reuse the existing arrival, dedup, bootstrapper and publish paths; add no new
  queue or long-lived goroutine.
- Keep the read path and the WS transport unchanged, except that any failed
  token verification ends the stream (D11).
- Keep `pkg/service/stream` free of an import on the gateway package.
- Keep health independent of pushes and of the gateway's own echoes.

**Non-Goals:**
- Proposer signature verification of pushed blocks.
- A push rate limit (only internal apps push; see Risks).
- Pushing attestations or other topics.
- A per-block ack frame (can be added to the `BlockEvent` oneof later).
- A new field in `LatencyComparator` or the centralized latency record.

## Decisions

### D1. Block field on `SubscribeRequest`, not a new RPC
Add `bytes block = 4;` to `SubscribeRequest`. Empty means "no block" (proto3
default). The stream is already bidirectional, so one connection carries reads,
token refreshes and pushes. Update the `Subscribe` RPC comment, which still
calls the stream read-only.
*Alternative:* a separate `Publish` RPC with an ack stream — cleaner split, but a
second stream for one client kind and no stated need for acks.

### D2. Authenticator returns an identity
Change `ConsumerAuthenticator.Authenticate(token) (Identity, error)` where
`Identity` holds `Subject` and `CanPublish bool`. The JWKS implementation sets
`CanPublish` when the `scope` grants include `stream:publish` and `chain_id`
equals `authMgr.Chain()`. A chain mismatch does not fail `Authenticate`, so
reading keeps its audience-only rule. `allowAllAuthenticator` returns
`CanPublish: false`. WS ignores `CanPublish`.

### D3. Receive goroutine owns refresh and push
`Subscribe` order: authenticate from metadata, `limiter.acquire`, then the first
`Recv` (mode, topics; a block here returns `InvalidArgument`, uncounted). Then
the receive goroutine replaces `recvTokens`:
- It holds the current token and stores it in an `atomic.Pointer[string]` that
  periodic re-auth reads. The refresh channel and `offerLatest` go away, so a
  tick always checks the latest accepted token.
- A message with a token: `Authenticate` it (same-subject rule). On failure, or
  another subject, end the stream with `Unauthenticated`; a block in the same
  message counts as `denied`. On success store the token.
- A message with a block: if the publisher is nil, deny with
  `PermissionDenied`. Else `Authenticate(current token)`: failure denies with
  `Unauthenticated`; `!CanPublish` denies with `PermissionDenied`. Otherwise
  call the publisher. `Authenticate` is local and takes microseconds, so it
  does not delay the publish.
- On any end, the goroutine counts the push outcome once, sends the status on a
  1-buffered channel, and returns. The send loop selects on that channel and
  returns the status.
*Alternative:* route pushes through the send loop — it would serialize publishes
behind `stream.Send` and heartbeat writes to a slow client.

### D4. Publisher interface in the stream package
`stream` declares
`type BlockPublisher interface { PublishStreamBlock(data []byte) Outcome }`.
The gateway service implements it. `NewGRPCServer` moves after
`gateway.NewService` in `cmd/main.go` because the publisher must exist when the
server is built; the server still starts listening after `srvGateway.Run()`. A
nil publisher means publish is off. On shutdown, stop the gRPC server before
`cancel()`; a push in flight during shutdown may fail to publish.

### D5. One entry point in the gateway
`(*Service).PublishStreamBlock(data) Outcome`:
1. Topic: the beacon-block topic of `forkMgr.ActiveDigest()`.
2. `processBeaconBlockArrival(l, topic, data, now, SourceStream, "", "")`. It
   returns an arrival status (`fresh`, `stale`, `invalid`) instead of
   `forward bool`; the CL and mump2p callers map `fresh` to today's `true`.
   It emits and reports to the bootstrapper as for any source.
3. `invalid` → `invalid`; `stale` → `stale`; `isDuplicateMessage(data)` →
   `duplicate`.
4. mump2p: `nodeMumP2P.PublishMessage`, no type gate. `published` means the
   local pubsub accepted it.
5. CL: skip when `propagationDisabled`, `ShouldForwardMessageToCLP2P` is false,
   or the topic is not subscribed; else `publishToCLTopic`.
6. Return `accepted`. Publish errors are logged and counted by the existing
   per-network counters.
*Alternative:* reuse `processMumP2PBeaconBlock` — it takes a `*P2PMessage`
with mump2p metadata and self-message rules.

### D6. Topic from the active digest
The client sends bytes only. `forkMgr` has no slot-to-fork mapping, so the
gateway cannot cheaply reject a block of the other fork. Accepted risk below.

### D7. Config
`StreamPublishEnable bool yaml:"stream_publish_enable" env:"OPT_STREAM_PUBLISH_ENABLE" default:"false"`.
`Validate` rejects it with `stream_enable` off, `stream_require_auth` off,
`stream_only` on, or a non-loopback `stream_grpc_addr`; each error names both
settings. Push targets the CL and `stream_only` has no CL host, so that error
tells the operator to set `stream_only: false`. Bringing up the CL inside
`stream_only` would make it equal to `stream_only: false`. The pusher runs in
the same container, and the gRPC server has no TLS, so the push token never
leaves loopback.

### D8. Telemetry and bootstrapper
- `entities.SourceStream = "stream"`.
- `IncBlocksFirstSeen`, `IncreaseBadMessages`, `IncParseSSZError`: explicit
  `stream` branch with its own label or bucket.
- Bootstrapper `composeBlockTelemetry`: `SourceStream` shares the mump2p rule
  for the arrival time. On create, set `MumSeenAtMs`; leave the peer fields
  empty; do not call `RecordBlockPathArrival`. On update, set `MumSeenAtMs`
  only when it is zero. A later mump2p copy fills the peer fields because
  `UpstreamPeerID` is still empty. First-seen counts the slot's first source,
  so a push-first slot counts under `stream`.
- New counter `stream_publish_total{outcome}` (`accepted`, `duplicate`,
  `stale`, `invalid`, `denied`), counted once per push in the receive
  goroutine.

### D9. Receive size
`grpc.MaxRecvMsgSize(consensus.MaxCompressedGossipSize() + 64 KiB)` on the stream
server; 64 KiB covers protobuf framing and a JWT in the same message. D3 makes
auth and the connection caps run before the first message is read.

### D10. Grant constant
`GrantStreamPublish = "stream:publish"` belongs in `optimum-common` next to the
p2p grants. Until that release, keep a local constant in `auth_token` and parse
`scope` with the same SP-only split. The `aud=stream` check keeps this grant off
p2p tokens, so the p2p role fallback in `CanPublish` is unaffected.

### D11. Any failed token verification ends the stream
Remove `StreamReauthMode` from `AppConfig` and its validation, and remove
`ReauthMode`, `ReauthOff`, `ReauthObserve`, `ReauthEnforce` and
`Config.reauthInterval()` from `pkg/service/stream`. The re-auth ticker always
runs at `ReauthInterval`; with auth off the allow-all authenticator never
fails. `reverify` returns "cut" on any failure; `connAuth.failing` and the
`observe` transition log go away. A failed refresh also ends the stream (D3);
WS gets the same rule with close `1008`. gRPC keeps `Unauthenticated`, and both
log the subject. `mump2p_stream_reauth_failures_total` stays and now counts
cuts. No deprecated field is kept: the YAML loader ignores the old key, and
Mimir shows no stream consumers that the change could break.
*Alternative:* keep the field and fail startup on a non-`enforce` value — louder
for operators, but extra code for a setting no visible consumer uses.

### D12. Health inputs
- Move the `lastBlockReceivedAt` stamp and its metric out of
  `processBeaconBlockArrival` into its callers: the CL path always, the mump2p
  path only when the message is not from the gateway's own node, the stream
  path never.
- Move `RecordMumMessageAt` into `processMumP2PMessage` after `messageFromSelf`
  is known, and skip it for self-messages.
- Move `RecordCLMessageAt` out of `publishToCLTopic` into its two existing
  callers after a successful publish; `PublishStreamBlock` does not call it.
The self-message rule also changes today's behavior: an echo of a CL block the
gateway published to mump2p no longer keeps `mump2p_health` green. That is
intended — an echo does not prove the mump2p network is alive.

## Risks / Trade-offs

- [No signature check and no rate limit: a client with the grant can push any
  bytes with a decodable header; dedup drops only byte-identical copies.
  Through mump2p a bad push reaches every gateway, which forwards it to its CL
  as `source = "mump2p"`, so invalid blocks lower gossipsub scores fleet-wide
  and can occupy the subscriber dedup key of the real block] → only internal
  company apps get `stream:publish`; push needs the flag (off by default), a
  loopback listener, auth, and a token for the gateway's chain.
- [Fork boundary: a block of the other fork goes to the active digest's topic,
  CL peers REJECT it] → rare; clients can skip blocks whose stream `fork_digest`
  differs; a topic field can be added later.
- [xxHash dedup over compressed bytes misses re-encodings, and its `Get`+`Put`
  is not atomic, so two concurrent arrivals may both publish] → same limits the
  gateway already has between its CL and mump2p paths.
- [A pushed block is emitted to all local subscribers, including the pusher,
  before the duplicate check; other gateways' subscribers see it as `mump2p`]
  → by design; pushers drop their own echoes; ADR-0011's trust note is
  amended.
- [A push time recorded as `MumSeenAtMs` makes the latency record show the
  push, not the mump2p network, when the push comes first] → intended: the
  pusher is treated as another mump2p source; first-seen still shows `stream`.
- [Any failed verification ends the stream, including after a signing key
  leaves the JWKS] → clients refresh before `exp`; reconnecting is cheap.
- [An old config with `stream_reauth_mode: observe` silently switches to
  always-cut] → release notes and the next docs version state the removal;
  Mimir shows no live stream consumers. Gateways outside Mimir with long-lived
  consumers that never refresh will see their streams cut at token expiry.
- [A self-echo no longer feeds `mump2p_health`] → a gateway whose only mump2p
  traffic is its own echo now reports mump2p as unhealthy, which is correct.
- [A slow publish in the receive goroutine delays reading the next message] →
  re-auth reads the stored token, not the channel, so a queued refresh is not
  needed for the tick to pass while the current token is valid.

## Migration Plan

1. Ship with `stream_publish_enable: false`. Changes for existing deployments:
   a stream whose token stops verifying, or whose refresh fails, now ends;
   self-echoes no longer feed `mump2p_health`. Rollback is a release rollback;
   there is no setting for it.
2. Mint `aud=stream` tokens with `scope: "stream:publish"` and the gateway's
   `chain_id` for internal pushers only.
3. Enable the flag per host. Rollback: turn the flag off; pushes are then denied
   and reads continue.
