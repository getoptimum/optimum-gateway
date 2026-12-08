# Design

## Context

See `proposal.md` (Why) and `specs/stream-block-publish/spec.md`. gRPC decodes
a whole client message before the handler runs, so the receive limit is the only
bound on memory per message. Today one listener serves readers and pushers, so
it carries the large push limit for everyone.

## Goals / Non-Goals

**Goals:**
- Bound the memory a read-token holder can force per message to 64 KiB.
- Keep the stream protocol, auth, caps, heartbeat and re-verification unchanged.

**Non-Goals:**
- Proto or wire changes, TLS, rate limits, signature checks.
- A separate limiter or per-listener caps.

## Decisions

### D1. A second server instance of the same service
The push listener is a second gRPC server that serves the same
`BlockStreamService.Subscribe` handler code, with the publisher set and the large
receive limit. The public server never gets a publisher, so a block there takes
the existing "publish off" path: `PermissionDenied`, counted `denied`.

Rejected: a separate push RPC (proto change, new client code for no gain), and a
per-message size check in the handler (impossible: gRPC has already decoded the
message).

### D2. Fixed 64 KiB limit on the public listener
Consumers send only the subscribe request and token refreshes, so 64 KiB is
ample (a JWT is a few KiB). It is a constant, applied with publish on or off.

Rejected: a config key. No deployment needs a different value.

### D3. One shared connection limiter
The push server uses the same limiter as the other listeners. The limiter
publishes a process-wide oldest-connection gauge, and docs describe
`stream_max_conns` as a global cap. A second limiter would overwrite the gauge
and make the cap per listener.

Accepted risk: public consumers that fill `stream_max_conns` can lock out the
pusher. This is the same as today, when both share one listener.

### D4. Loopback check moves to the push address
Push tokens travel over plaintext gRPC, so the push listener must stay on
loopback. The check (IP literal, loopback, non-zero port) moves from
`stream_grpc_addr` to `stream_publish_grpc_addr`, which must differ from the
other two stream addresses. `stream_grpc_addr` is then free to be public. A
proxy that serves public consumers still must not forward to the push port;
`SECURITY.md` states this.

## Risks / Trade-offs

- Bounded memory: the public listener holds at most 64 KiB per message, so 256
  streams buffer at most 16 MiB, down from about 3 GiB. The push listener keeps
  the large limit, so any authenticated reader that reaches it can still force a
  large message; that is why it must stay on loopback and never be proxied to
  public consumers.
- Auth: unchanged. Push still needs `stream:publish` and the gateway's chain.
- Wire compatibility: unchanged. Clients that send more than 64 KiB on the
  public listener break (BREAKING, called out in the proposal).
- Latency and benchmarks: none. The change touches no hot path.
- External: turbonet gateway-bridge and infrastructure ansible need the new
  address (see proposal).

## Migration Plan

1. Archive `stream-block-publish`, then this change.
2. Render `stream_publish_grpc_addr` where publish is enabled.
3. Point pushers at `127.0.0.1:9602`. Rolling back means pushing to the old
   address again with the previous gateway version.
