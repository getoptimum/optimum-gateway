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
- Per-listener cap settings.

## Decisions

### D1. A second server instance of the same service
The push listener is a second gRPC server that serves the same
`BlockStreamService.Subscribe` handler code, with the publisher set and the large
receive limit. The public server never gets a publisher, so a block there, in a
message within 64 KiB and with a token that still verifies, takes the existing
"publish off" path: `PermissionDenied`, counted `denied`. A larger message ends
with `ResourceExhausted` and is not counted; a token that no longer verifies
ends with `Unauthenticated`.

Rejected: a separate push RPC (proto change, new client code for no gain), and a
per-message size check in the handler (impossible: gRPC has already decoded the
message).

### D2. Fixed 64 KiB limit on the public listener
Consumers send only the subscribe request and token refreshes, so 64 KiB is
ample (a JWT is a few KiB). It is a constant, applied with publish on or off.

Rejected: a config key. No deployment needs a different value.

### D3. Separate connection limiter for the push listener
The push server gets its own limiter (`NewPushConnLimiter`, same caps from
`stream_max_conns` and `stream_max_conns_per_sub`), so public consumers that
fill the caps cannot lock the pusher out. WS and public gRPC still share one
limiter. The limiter publishes a process-wide oldest-connection gauge; the push
limiter does not publish it, so it cannot overwrite the public value (push
connections are not in that gauge). The connection count gauge is additive and
stays correct. The caps now apply per limiter, not globally.

### D4. Loopback check moves to the push address
Push tokens travel over plaintext gRPC, so the push listener must stay on
loopback. The check (IP literal, loopback, non-zero port) moves from
`stream_grpc_addr` to `stream_publish_grpc_addr`, which must differ from the
other two stream addresses. `stream_grpc_addr` is then free to be public. A
proxy that serves public consumers still must not forward to the push port;
`SECURITY.md` states this.

## Risks / Trade-offs

- The push listener keeps the large receive limit, so any authenticated reader
  that reaches it can force a large message. That is why it must stay on
  loopback and never be proxied to public consumers. Accepted.
- Separate limiters: total stream connections can reach twice the configured
  cap in the worst case (public plus push); push is loopback-only and
  authenticated.

Bounded-memory numbers, wire compatibility, auth and external follow-ups are in
`proposal.md`.

## Migration Plan

See `proposal.md`.
