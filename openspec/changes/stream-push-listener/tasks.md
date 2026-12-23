# Tasks

## 1. Config

- [x] 1.1 Add `StreamPublishGRPCAddr` (`stream_publish_grpc_addr` / `OPT_STREAM_PUBLISH_GRPC_ADDR`, default `127.0.0.1:9602`) in `pkg/config/config.go`; in `Validate`, with publish on, move the loopback IP literal check from `stream_grpc_addr` to it, reject port 0, and require it to differ from `stream_addr` and `stream_grpc_addr`, each error naming both settings (D4); update the field comments; verify `go build ./...`
- [x] 1.2 Update the config tests in `pkg/config/config_test.go`: the loopback cases move to `stream_publish_grpc_addr` (`0.0.0.0:9602`, `:9602`, `[::]:9602`, `localhost:9602`, port 0), add the equal-address cases for `stream_addr` and `stream_grpc_addr`, a pass case with a public `stream_grpc_addr` and publish on, and a pass case with publish off and `stream_publish_grpc_addr: 0.0.0.0:9602`; verify `go test ./pkg/config/...` — result: pass; `stream_publish_grpc_addr` empty value overrides the default and fails the loopback rule, so that case is kept

## 2. gRPC receive limit

- [x] 2.1 In `NewGRPCServer`, always set `grpc.MaxRecvMsgSize`: the 64 KiB constant by default, the largest compressed gossip block plus 64 KiB when a publisher is given (D1, D2); verify `go build ./...`
- [x] 2.2 Update the gRPC tests in `pkg/service/stream/grpc_test.go`: a message above 64 KiB on a server without a publisher ends the stream with `ResourceExhausted`; a 4 KiB token refresh is accepted; a server with a publisher still accepts a block field above 4 MiB; a block on a server without a publisher counts `denied` and ends with `PermissionDenied`; rename the test for the old 4 MiB publish-off limit; verify `go test ./pkg/service/stream/...` — result: pass under `-race`; added `TestGRPC_ConsumerListenerAcceptsLargeTokenRefresh`, renamed the old limit test to `TestGRPC_ConsumerListenerRejectsMessageOver64KiB`

## 3. Wiring

- [x] 3.1 In `cmd/main.go`, via the new `newStreamGRPCServers` (covered by `cmd/main_test.go`: publish off has no push server; a block is denied on the public server and published on the push server), always build the public gRPC server without a publisher; when `StreamPublishEnable` is on, set the address to `StreamPublishGRPCAddr` and build a second server with the gateway as publisher, with its own `NewPushConnLimiter` limiter (D1, D3); run it in its own goroutine and stop it after the public gRPC server and before `srvGateway.Stop()`; verify `go build ./cmd/...`

## 4. Docs

- [x] 4.1 Add `stream_publish_grpc_addr` and update the publish "Requires" text in `config/sample.app_conf.yml`; verify `grep stream_publish_grpc_addr config/sample.app_conf.yml`
- [x] 4.2 Add the 9602 row and the 9601 notes to the listener table in `SECURITY.md`; verify `grep OPT_STREAM_PUBLISH_GRPC_ADDR SECURITY.md`
- [x] 4.3 Amend ADR-0011 (status line, new section, diagram) and its row in `docs/adr/README.md`; verify `grep 2026-12-08 docs/adr/README.md docs/adr/0011-gateway-consumer-block-stream.md`
- [x] 4.4 Update the shutdown order and the stream servers entry in `AGENTS.md`; verify `grep "push server" AGENTS.md`

## 5. OpenSpec

- [x] 5.1 Write this change's artifacts; verify `openspec validate stream-push-listener --strict`
- [x] 5.2 Verify the change still validates after `stream-block-publish` is archived, in a scratch copy of `openspec/` (no scenario dropped): `openspec archive stream-block-publish --yes && openspec validate stream-push-listener --strict`

## 6. Verification

- [x] 6.1 Run `gofmt -l .`, `go build ./...` and `go vet ./pkg/config/... ./pkg/service/stream/... ./cmd/...`; verify no output from gofmt and no errors
- [ ] 6.2 Run `go test -race ./pkg/config/... ./pkg/service/stream/...`, then `make lint` and `CI_RUN=true PROMETHEUS_VALIDATION_SCHEME=legacy make test`; verify all pass and report pre-existing failures by name — result: NOT checked; gofmt, lint, stream tests pass; `-race` on pkg/config fails on `TestInitRuntime_GatewayIDFromSub` (InitRuntime/LogConfigState race, code untouched by this change); `make test` fails in pkg/routes, gossipsub-gateway, mum_p2p because `/dev/shm/go_shm_rlnc_semaphore_mump2p-protocol_lane_0` is missing (environment); both failures reproduce unchanged on origin/main (checked in a separate worktree)
