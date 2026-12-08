# Spec Delta

## Purpose

Lets an internal client of the gRPC consumer block stream push beacon blocks
into the gateway, which relays them to its consensus client and to mump2p under
the block source `stream`. Makes a failed token verification always end a
consumer stream, and keeps health independent of pushes and self-echoes.

## ADDED Requirements

### Requirement: Push a block over the gRPC stream
The gRPC `Subscribe` stream SHALL accept, on any client message after the first,
a beacon block as the gossip payload `snappy(SSZ(SignedBeaconBlock))`, bytes
only. An empty block field SHALL mean the message carries no block. A block on
the first message SHALL end the stream with `InvalidArgument` and SHALL NOT
count as a push; a token on the first message SHALL be ignored. A client that
half-closes its side SHALL keep receiving events. The WebSocket transport SHALL
stay read-only.

#### Scenario: Block on a later message
- **WHEN** an authorized client sends a block on its second `SubscribeRequest`
- **THEN** the gateway processes the block and the subscription keeps streaming

#### Scenario: Block on the first message
- **WHEN** an authenticated client's first `SubscribeRequest` carries a block
- **THEN** the gateway ends the stream with `InvalidArgument` and counts no push

#### Scenario: Existing read-only client
- **WHEN** a client that never sends a block subscribes and refreshes its token in time
- **THEN** it receives the same frames as before this change

#### Scenario: Half-closed client
- **WHEN** a client sends its first `SubscribeRequest` and then half-closes its send side
- **THEN** the stream keeps sending events until the token stops verifying

### Requirement: Token and block in one message
When one message carries both a token and a block, the gateway SHALL apply the
token as a refresh first and check the push against the refreshed token. A
message with a token and no block SHALL be a refresh only.

#### Scenario: Refresh adds the grant
- **WHEN** a client sends a refreshed token with `stream:publish` and a block in one message, and its previous token lacked the grant
- **THEN** the gateway accepts the push

### Requirement: Failed refresh ends the stream
On both transports, a refreshed token that fails verification, or names
another subject, SHALL end the stream: gRPC with `Unauthenticated`, WebSocket
with close code `1008`, whether or not the message carries a block.
A block in that message SHALL NOT be published and SHALL be counted as
`denied`.

#### Scenario: Invalid token-only refresh
- **WHEN** a client sends a token that fails verification and no block
- **THEN** the gateway ends the stream with `Unauthenticated`

#### Scenario: Invalid token with a block
- **WHEN** a client sends a token that fails verification together with a block
- **THEN** the gateway publishes nothing, counts the push as `denied`, and ends the stream with `Unauthenticated`

### Requirement: Push authorization
On every push the gateway SHALL verify the current token again, before any
other check. It SHALL accept the push only when the token verifies,
`stream_publish_enable` is on, stream auth is on, the token carries the
`scope` grant `stream:publish`, and the token's `chain_id` parses to the chain
whose topics the gateway publishes to. A missing or unparsable `chain_id`
SHALL deny the push. Reading the stream SHALL need no grant and SHALL keep its
current chain rules.

#### Scenario: Read without grant
- **WHEN** a client with a valid `aud=stream` token and no `scope` subscribes
- **THEN** the subscription works as before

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

### Requirement: Token re-verification ends the stream
The gateway SHALL re-verify the last token each consumer stream presented every
`stream_reauth_interval_sec`, on both transports. A failed re-verification
SHALL end the stream: gRPC with `Unauthenticated`, WebSocket with close code
`1008`. `stream_reauth_mode` SHALL no longer exist. Keeping the token fresh
SHALL be the client's responsibility.

#### Scenario: Expired token without push
- **WHEN** a client's token expires, the client sends no refresh, and the next re-verification runs
- **THEN** the gateway ends the stream (gRPC `Unauthenticated`, WebSocket `1008`), whether or not the client ever pushed

#### Scenario: Refresh before expiry
- **WHEN** a client's refresh is accepted before its current token expires
- **THEN** every later re-verification checks the refreshed token and the stream keeps streaming

#### Scenario: Old config with the removed key
- **WHEN** the gateway starts with a config that still sets `stream_reauth_mode: observe`
- **THEN** startup succeeds, the key has no effect, and a failed re-verification still ends the stream

### Requirement: Authenticate before reading
The gRPC `Subscribe` handler SHALL authenticate the token from metadata and
admit the connection under the connection caps before it reads the first
client message.

#### Scenario: No token
- **WHEN** a client opens `Subscribe` without a valid token in metadata
- **THEN** the gateway ends the stream with `Unauthenticated` without reading a client message

### Requirement: Publish-enable configuration
The gateway SHALL provide `stream_publish_enable` (`OPT_STREAM_PUBLISH_ENABLE`),
default `false`. Startup SHALL fail when it is on together with any of:
`stream_enable` off, `stream_require_auth` off, `stream_only` on, or a
`stream_grpc_addr` that is not loopback. Each error SHALL name both settings.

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
- **WHEN** the gateway starts with `stream_publish_enable: true` and `stream_grpc_addr` set to `0.0.0.0:9100`, `:9100`, or `[::]:9100`
- **THEN** config validation fails with an error naming both settings

### Requirement: Filtering of a pushed block
A pushed block SHALL pass the same filters as a block from the CL or mump2p.
The gateway SHALL decode the header, treat a block more than 3 slots away from
the current slot as stale, and treat a block it has already handled from any
source as a duplicate. Stale, duplicate and undecodable pushes SHALL NOT be
published.

#### Scenario: Duplicate block
- **WHEN** a client pushes a block the gateway already received from the CL
- **THEN** subscribers receive it once with `source = "stream"`, the gateway publishes nothing, and counts the push as `duplicate`

#### Scenario: Stale block
- **WHEN** a client pushes a block more than 3 slots behind or ahead of the current slot
- **THEN** subscribers receive it with `source = "stream"` and `stale = true`, the gateway publishes nothing, and counts the push as `stale`

#### Scenario: Undecodable payload
- **WHEN** a client pushes bytes that are not a valid snappy-compressed beacon block
- **THEN** the gateway publishes nothing, counts the push as `invalid`, and keeps the stream open

### Requirement: Emit and bootstrapper report
For every decodable push, the gateway SHALL emit the block to stream
subscribers with `source = "stream"` and the beacon-block topic of the active
fork digest, before the stale and duplicate checks. It SHALL report the block to
the bootstrapper like any arrival, recording the push time as the mump2p
arrival time when none is recorded yet for that slot.

#### Scenario: Push arrives before mump2p
- **WHEN** a slot's block arrives first by push and later from mump2p
- **THEN** the latency record holds the push time as the mump2p time, the later mump2p copy fills only the mump2p peer fields, and the first-seen counter for `stream` increases by one

#### Scenario: Self-echo of a push
- **WHEN** `ExcludeSelfMessages` is off, a block is pushed once, and the local mump2p node delivers it back to the gateway
- **THEN** subscribers receive one event with `source = "stream"` and one with `source = "mump2p"`, and health does not change

### Requirement: Publication of a pushed block
A fresh push SHALL be published to mump2p with no further gate, and to the CL
subject to the same propagation switch and forwarding rules as a block from
mump2p. The topic SHALL be the beacon-block topic of the active fork digest.

#### Scenario: Fresh block
- **WHEN** CL forwarding is enabled for this block and an authorized client pushes a fresh block the gateway has not seen
- **THEN** the gateway publishes it to mump2p and to the CL, and subscribers receive it with `source = "stream"`

#### Scenario: CL forwarding gated off
- **WHEN** CL propagation is disabled by dynamic config, or the gateway type does not forward this block to the CL, and a client pushes a fresh block
- **THEN** the gateway publishes it to mump2p only and counts the push as `accepted`

### Requirement: Health ignores pushes and self-echoes
A pushed block SHALL NOT update the last-block-received time, `cl_health`, or
`mump2p_health`. A message the local mump2p node delivers from the gateway's
own node ID SHALL NOT update `mump2p_health` or the last-block-received time.

#### Scenario: Networks silent while pushing
- **WHEN** the CL and mump2p deliver no messages while a client keeps pushing blocks that the gateway publishes
- **THEN** the health check reports the last block as stale and both `cl_health` and `mump2p_health` as failing

#### Scenario: Self-echo
- **WHEN** the local mump2p node delivers a block that the gateway itself published
- **THEN** `mump2p_health` and the last-block-received time do not change

### Requirement: Push outcome metric
The gateway SHALL send no per-push reply. It SHALL count each push exactly once
in `stream_publish_total` by outcome: `accepted`, `duplicate`, `stale`,
`invalid`, or `denied`.

#### Scenario: Outcome counted
- **WHEN** an authorized client pushes a fresh block
- **THEN** `stream_publish_total{outcome="accepted"}` increases by one and no extra frame is sent on the stream

#### Scenario: Denied push counted once
- **WHEN** a client without the grant pushes a block
- **THEN** `stream_publish_total{outcome="denied"}` increases by one

### Requirement: Source `stream` in telemetry
Every metric that splits beacon-block events by source SHALL report blocks with
source `stream` under their own label, not drop them or count them as another
source.

#### Scenario: Parse error by stream
- **WHEN** a pushed block fails to decode
- **THEN** the parse-error and bad-message metrics count it under `stream`, not under mump2p

### Requirement: Largest gossip block fits
When `stream_publish_enable` is on, the gRPC stream server SHALL accept a
client message as large as the largest compressed gossip block plus protobuf
framing and a token. When it is off, the server SHALL keep the gRPC default
receive limit of 4 MiB.

#### Scenario: Large message with publish on
- **WHEN** publish is on and an authorized client sends a block field larger than 4 MiB that is within the configured receive limit
- **THEN** the gateway receives and processes it without a size error

#### Scenario: Large message with publish off
- **WHEN** publish is off and a client sends a message larger than 4 MiB
- **THEN** the gateway ends the stream with `ResourceExhausted`
