# Spec Delta

## Purpose

Moves block push from the public consumer gRPC listener to its own loopback
listener, so the public listener can use a small receive limit.

## ADDED Requirements

### Requirement: Separate push listener
When `stream_publish_enable` is on, the gateway SHALL also serve the gRPC block
stream on `stream_publish_grpc_addr` (`OPT_STREAM_PUBLISH_GRPC_ADDR`, default
`127.0.0.1:9602`), with the same authentication, heartbeat and re-verification
as `stream_grpc_addr` and with its own connection limiter (same caps). It SHALL stop on shutdown with the other
stream servers. When publish is off, the gateway SHALL NOT open it. The `stream_grpc_addr` listener
SHALL never publish.

#### Scenario: Publish on starts the push listener
- **WHEN** the gateway runs with `stream_enable: true` and `stream_publish_enable: true`
- **THEN** both `stream_grpc_addr` and `stream_publish_grpc_addr` accept `Subscribe` streams, and a client on each receives the same events

#### Scenario: Publish off
- **WHEN** the gateway runs with `stream_publish_enable: false`
- **THEN** nothing listens on `stream_publish_grpc_addr`

## MODIFIED Requirements

### Requirement: Push a block over the gRPC stream
The gRPC `Subscribe` stream on `stream_publish_grpc_addr` SHALL accept, on any
client message after the first, a block field: the gossip payload
`snappy(SSZ(SignedBeaconBlock))`, bytes only; an empty field means no block. A
block on the first message, on either gRPC listener, SHALL end the stream with
`InvalidArgument` and count no push; a first-message token SHALL be ignored. A
half-closed client SHALL keep receiving events. WebSocket SHALL stay read-only.

#### Scenario: Block on a later message
- **WHEN** an authorized client sends a block on its second `SubscribeRequest` on `stream_publish_grpc_addr`
- **THEN** the gateway processes the block and the subscription keeps streaming

#### Scenario: Block on the first message
- **WHEN** an authenticated client's first `SubscribeRequest` carries a block, on `stream_grpc_addr` or on `stream_publish_grpc_addr`
- **THEN** the gateway ends the stream with `InvalidArgument` and counts no push

#### Scenario: Existing read-only client
- **WHEN** a client that never sends a block subscribes and refreshes its token in time
- **THEN** it receives the same frames as before this change

#### Scenario: Half-closed client
- **WHEN** a client sends its first `SubscribeRequest` and then half-closes its send side
- **THEN** the stream keeps sending events until the token stops verifying

### Requirement: Push authorization
On every push the gateway SHALL verify the current token again before any other
check. It SHALL accept the push only when the stream arrived on
`stream_publish_grpc_addr`, `stream_publish_enable` and stream auth are on, the
token verifies, carries the `scope` grant `stream:publish`, and has a `chain_id`
that parses to the gateway's chain. A missing or unparsable `chain_id` SHALL
deny the push. Reading SHALL need no grant and SHALL keep its current chain rules.

#### Scenario: Read without grant
- **WHEN** a client with a valid `aud=stream` token and no `scope` subscribes
- **THEN** the client receives block and heartbeat frames and the stream stays open

### Requirement: Denied push ends the stream
A push denied because the current token no longer verifies SHALL end the stream
with `Unauthenticated`. A push denied for any other reason SHALL end the stream
with `PermissionDenied`. Each denied push SHALL publish nothing and count as
`denied`.

#### Scenario: Flag off
- **WHEN** `stream_publish_enable` is off and a client with `stream:publish` pushes a block
- **THEN** the gateway ends the stream with `PermissionDenied` and publishes nothing

#### Scenario: Token without the grant
- **WHEN** a client whose token has no `stream:publish` grant pushes a block
- **THEN** the gateway ends the stream with `PermissionDenied`

#### Scenario: Token of another chain
- **WHEN** a client whose token carries `stream:publish` and a `chain_id` other than the gateway's pushes a block
- **THEN** the gateway ends the stream with `PermissionDenied`

#### Scenario: Token without a chain
- **WHEN** a client whose token carries `stream:publish` and no `chain_id` pushes a block
- **THEN** the gateway ends the stream with `PermissionDenied`

#### Scenario: Expired token at push
- **WHEN** the client's token has expired, no periodic re-verification has run since, and the client pushes a block
- **THEN** the gateway publishes nothing, counts the push as `denied`, and ends the stream with `Unauthenticated`

#### Scenario: Token downgrade
- **WHEN** a client with `stream:publish` refreshes to a token without the grant and then pushes a block
- **THEN** the gateway ends the stream with `PermissionDenied`

#### Scenario: Block on the consumer listener
- **WHEN** `stream_publish_enable` is on and a client whose token carries `stream:publish` and the gateway's `chain_id` pushes a block, in a message within 64 KiB, on `stream_grpc_addr`
- **THEN** the gateway publishes nothing, counts the push as `denied`, and ends the stream with `PermissionDenied`

### Requirement: Publish-enable configuration
The gateway SHALL provide `stream_publish_enable` (`OPT_STREAM_PUBLISH_ENABLE`,
default `false`). With it on, startup SHALL fail, naming both settings, when
`stream_enable` is off, `stream_require_auth` is off, `stream_only` is on,
`stream_publish_grpc_addr` is not a loopback IP literal with a non-zero port, or
it equals `stream_addr` or `stream_grpc_addr`. With it off, the gateway SHALL NOT
validate `stream_publish_grpc_addr`.

#### Scenario: Publish without stream
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_enable: false`
- **THEN** config validation fails with an error naming both settings

#### Scenario: Publish without auth
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_require_auth: false`
- **THEN** config validation fails with an error naming both settings

#### Scenario: Publish with stream-only
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_only: true`
- **THEN** config validation fails with an error naming both settings and stating that push needs the CL host, so `stream_only` must be off

#### Scenario: Publish on a public listener
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_publish_grpc_addr` set to `0.0.0.0:9602`, `:9602`, `[::]:9602`, or `localhost:9602`
- **THEN** config validation fails with an error naming `stream_publish_enable` and `stream_publish_grpc_addr`

#### Scenario: Push listener shares an address
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_publish_grpc_addr` equal to `stream_grpc_addr`
- **THEN** config validation fails with an error naming `stream_publish_grpc_addr` and `stream_grpc_addr`

#### Scenario: Public consumer listener with publish on
- **WHEN** the gateway starts with `stream_publish_enable: true`, `stream_require_auth: true`, `stream_grpc_addr: 0.0.0.0:9601`, and the default `stream_publish_grpc_addr`
- **THEN** config validation passes

#### Scenario: Push address ignored with publish off
- **WHEN** the gateway starts with `stream_publish_enable: false` and `stream_publish_grpc_addr: 0.0.0.0:9602`
- **THEN** config validation passes

### Requirement: Largest gossip block fits
The gRPC stream server on `stream_publish_grpc_addr` SHALL accept a client
message as large as the largest compressed gossip block plus 64 KiB for protobuf
framing and a token. The gRPC stream server on `stream_grpc_addr` SHALL accept
client messages up to 64 KiB whether `stream_publish_enable` is on or off, and
SHALL end a stream whose client sends a larger message with `ResourceExhausted`.

#### Scenario: Large message with publish on
- **WHEN** publish is on and an authorized client sends, on `stream_publish_grpc_addr`, a block field larger than 4 MiB that is within the receive limit
- **THEN** the gateway receives it and counts it by its outcome, with no size error

#### Scenario: Large message with publish off
- **WHEN** a client sends a message larger than 64 KiB on `stream_grpc_addr` with publish off
- **THEN** the gateway ends the stream with `ResourceExhausted`

#### Scenario: Large message on the consumer listener with publish on
- **WHEN** publish is on and a client sends a message larger than 64 KiB on `stream_grpc_addr`
- **THEN** the gateway ends the stream with `ResourceExhausted` and counts no push

#### Scenario: Token refresh on the consumer listener
- **WHEN** a client on `stream_grpc_addr` sends a token refresh that carries a 4 KiB token
- **THEN** the gateway accepts the refresh and the stream keeps streaming
