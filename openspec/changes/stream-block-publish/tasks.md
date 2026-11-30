# Tasks

## 1. API and config

- [ ] 1.1 Add `bytes block = 4;` to `SubscribeRequest` in `proto/getoptimum/optimum_gateway/service/stream/v1/stream.proto`, with comments: empty means no block, a block on the first message is an error, token applies before block; update the `Subscribe` RPC comment that calls the stream read-only (D1); run `make proto` and verify `buf lint` passes and `go build ./...` succeeds
- [ ] 1.2 Add `StreamPublishEnable` (`stream_publish_enable` / `OPT_STREAM_PUBLISH_ENABLE`, default false) and its four `Validate` rules (needs `stream_enable`, needs `stream_require_auth`, not with `stream_only`, needs a loopback `stream_grpc_addr`) (D7); verify four failing cases, each error naming both settings, the `stream_only` error telling the operator to set `stream_only: false`, and one passing case in `pkg/config/config_test.go`
- [ ] 1.3 Add `entities.SourceStream = "stream"`; verify `SourceStream.String() == "stream"` in `pkg/entities/handshake_test.go`

## 2. Re-auth and authorization

- [ ] 2.1 Remove `StreamReauthMode` and its validation from `pkg/config`, and `ReauthMode`, the `Reauth*` constants, `Config.reauthInterval()` and `connAuth.failing` from `pkg/service/stream`; always run the re-auth ticker at `ReauthInterval`; make `reverify` cut on any failure and make a failed refresh end the stream on both transports (D11); remove `stream_reauth_mode` from `config/sample.app_conf.yml`; verify with a controllable authenticator (as the PR #120 tests do, not a real expired JWT): a failed re-auth ends a gRPC stream with `Unauthenticated` and a WS stream with close `1008`; a failed refresh ends both; an accepted refresh keeps the stream; a config file that still sets `stream_reauth_mode` loads
- [ ] 2.2 Add the `stream:publish` grant constant and a check that sets `CanPublish` when the scope grants include it and `chain_id` equals `authMgr.Chain()` (D2, D10); verify unit tests for: no scope, `stream:publish`, `p2p:publish` only, `stream:publish` among other grants, NBSP-separated value, `stream:publish` with another chain → `CanPublish: false` while `Authenticate` still succeeds
- [ ] 2.3 Change `ConsumerAuthenticator.Authenticate` to return `Identity{Subject, CanPublish}`; `allowAllAuthenticator` returns `CanPublish: false` (D2); update WS and gRPC callers; verify `go test ./pkg/service/stream/...` passes with no test expectation changed beyond those from 2.1
- [ ] 2.4 In gRPC `Subscribe`, authenticate from metadata and call `limiter.acquire` before the first `Recv` (D3, D9); verify a grpc test: no token → `Unauthenticated` with no message read; a valid token with an invalid mode → `InvalidArgument`

## 3. Gateway push entry point

- [ ] 3.1 Change `processBeaconBlockArrival` to return an arrival status (`fresh`, `stale`, `invalid`) and move the `lastBlockReceivedAt` stamp and its metric into the callers: CL always, mump2p only for messages not from the gateway's own node (D5, D12); verify existing tests in `pkg/service/gossipsub-gateway` pass, a stream arrival leaves `lastBlockReceivedAt` unchanged, and a mump2p self-message leaves it unchanged
- [ ] 3.2 Move `RecordMumMessageAt` after the self-message check in `processMumP2PMessage` and skip it for self-messages; move `RecordCLMessageAt` out of `publishToCLTopic` into its two existing callers (D12); verify a test that a self-message does not update `mump2p_health` and that the mump2p→CL and aggregated paths still update `cl_health`
- [ ] 3.3 Implement `(*Service).PublishStreamBlock(data) Outcome` per D5, computing the topic before the arrival; verify tests for: `accepted` with both networks published and subscribers seeing `source = "stream"` with the active topic; `duplicate` (block already seen from CL, still emitted once with `source = "stream"`); `stale` for a block more than 3 slots behind and one more than 3 slots ahead (emitted with `stale = true`, nothing published); `invalid`; propagation disabled or CL forwarding refused by gateway type → published to mump2p only, outcome `accepted`; after pushes alone, `lastBlockReceivedAt`, `HealthCL()` and `HealthMUM()` are unchanged

## 4. gRPC stream push path

- [ ] 4.1 Add `BlockPublisher` and `Outcome` to `pkg/service/stream`; `NewGRPCServer` takes the publisher (nil = publish off) (D4); verify `go build ./...`
- [ ] 4.2 Reject a block on the first `SubscribeRequest` with `InvalidArgument`, uncounted; verify a grpc test
- [ ] 4.3 Replace `recvTokens` and the refresh channel with a receive goroutine that verifies refreshes, stores the current token in an `atomic.Pointer[string]` read by re-auth, calls `Authenticate(current token)` on every push, calls the publisher, and on any end counts the outcome once, signals the send loop with the status, and returns (D3); verify grpc tests: flag off (nil publisher) → `PermissionDenied`; no grant → `PermissionDenied`; token of another chain → `PermissionDenied`; token that no longer verifies at push → `Unauthenticated`; downgrade to a grant-less token then push → `PermissionDenied`; refreshed token with the grant and a block in one message → accepted; invalid token with a block → `Unauthenticated`, push counted `denied`; undecodable push keeps the stream open; re-auth after an accepted refresh checks the refreshed token; read-only client unchanged
- [ ] 4.4 Set `grpc.MaxRecvMsgSize` to `consensus.MaxCompressedGossipSize()` + 64 KiB (D9); verify a grpc test pushing a block larger than 4 MiB together with a token is received and processed
- [ ] 4.5 Run `go test -race ./pkg/service/stream/... ./pkg/service/gossipsub-gateway/...` and verify it passes with the tests from 2.1, 2.4 and 4.3 included

## 5. Telemetry and bootstrapper

- [ ] 5.1 Add `stream` branches to `IncBlocksFirstSeen`, `IncreaseBadMessages`, and `IncParseSSZError` with their own label or bucket (stop counting non-libp2p as mump2p) (D8); verify unit tests per source, including a parse error from `stream`
- [ ] 5.2 In bootstrapper `composeBlockTelemetry`, give `SourceStream` the mump2p arrival-time rule: set `MumSeenAtMs` on create or when zero, leave the peer fields empty, skip `RecordBlockPathArrival` (D8); verify tests: a push-first slot records the push time as `MumSeenAtMs` and counts first-seen under `stream`; a later mump2p copy keeps that time and fills `OriginGatewayID` and `UpstreamPeerID`; a mump2p-first slot is unchanged by a later push
- [ ] 5.3 Add `stream_publish_total{outcome}`, counted once per push in the receive goroutine (D8); verify tests read it for an accepted push and a denied push, and that a block on the first message is not counted

## 6. Wiring and docs

- [ ] 6.1 In `cmd/main.go`, build `NewGRPCServer` after `gateway.NewService`, passing the gateway as publisher when `StreamPublishEnable` is on and nil otherwise; keep the server's `Run` after `srvGateway.Run()`; stop the gRPC server before `cancel()` on shutdown (D4); verify `go build ./cmd/...`
- [ ] 6.2 Document `stream_publish_enable` and its four constraints next to the other `stream_*` settings in `config/sample.app_conf.yml`, and the push path in the docs version being prepared (`docs/versions/<next>/02_configuration.md` and `06_block_stream.md`); in the same files remove `stream_reauth_mode`, describe that any failed re-auth or refresh ends the stream and that self-echoes no longer feed `mump2p_health`, and update the `mump2p_stream_reauth_failures_total` row in `metrics.md`; add a release-notes line for the removed setting; verify `stream_publish_enable` and its env var appear in each file and `stream_reauth_mode` appears in none of the new version's files
- [ ] 6.3 Amend ADR-0011: lift the "consumer write path" non-goal; the gRPC stream gains a write path for internal pushers; local subscribers may receive pushed blocks flagged `source = "stream"`, while other gateways see them as `mump2p`; remove the `observe`/`off` re-auth modes and state that any failed verification ends the stream; verify the ADR-0011 status line and `docs/adr/README.md` row mention the amendment

## 7. Verification

- [ ] 7.1 Run `gofmt -l .`, `go vet ./...`, the project linter target, and `go test -race ./...`; verify all pass and report any unavailable check by name
