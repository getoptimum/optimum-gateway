# Consumer Block Stream

The consumer block stream lets a gateway expose the beacon blocks it already
decodes to your own downstream consumers, over **WebSocket** or **gRPC**. It is
opt-in and off by default. It is read-only unless
`stream_publish_enable` adds a gRPC push path; see
[Push blocks](#push-blocks-grpc-only). Each consumer authenticates with its own
short-lived token, separate from the gateway's API key.

<svg viewBox="0 0 1340 940" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Consumer block-stream flow: mint an osc_ key, exchange it for a stream JWT, then connect over WebSocket or gRPC" style="width:100%;height:auto;max-width:1100px;display:block;margin:1.5rem auto;">
  <defs>
    <marker id="stream-op-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
      <path d="M0,0 L10,5 L0,10 L2.2,5 Z" fill="currentColor" fill-opacity="0.55"></path>
    </marker>
  </defs>

  <line x1="312" y1="170" x2="388" y2="170" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="350" y="156" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">mints</text>

  <line x1="592" y1="170" x2="708" y2="170" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="650" y="140" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">POST</text>
  <text x="650" y="157" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="500" fill="currentColor" fill-opacity="0.55">/stream/token</text>

  <line x1="972" y1="170" x2="1048" y2="170" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="1010" y="156" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">issues</text>

  <line x1="1150" y1="272" x2="1150" y2="548" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="1166" y="400" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">Bearer token</text>
  <text x="1166" y="420" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="500" fill="currentColor" fill-opacity="0.55">Authorization header</text>

  <line x1="1018" y1="650" x2="892" y2="650" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="955" y="636" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">connect</text>

  <line x1="468" y1="600" x2="312" y2="538" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="400" y="550" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">valid</text>

  <line x1="468" y1="740" x2="312" y2="764" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#stream-op-arrow)"></line>
  <text x="400" y="736" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">invalid</text>

  <path d="M 80,80 L 280,80 A 20,20 0 0 1 300,100 L 300,240 A 20,20 0 0 1 280,260 L 80,260 A 20,20 0 0 1 60,240 L 60,100 A 20,20 0 0 1 80,80 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="180" y="114" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Onboarding</text>
  <text x="180" y="152" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">Partner Console</text>
  <text x="180" y="192" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.72">console.getoptimum.xyz</text>
  <text x="180" y="214" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">per-gateway scope</text>

  <path d="M 400,100 A 90,20 0 0 1 580,100 L 580,240 A 90,20 0 0 1 400,240 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <path d="M 400,100 A 90,20 0 0 0 580,100" fill="none" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="490" y="152" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Credential</text>
  <text x="490" y="182" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">osc_ key</text>
  <text x="490" y="208" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">stream scope</text>

  <path d="M 740,80 L 940,80 A 20,20 0 0 1 960,100 L 960,240 A 20,20 0 0 1 940,260 L 740,260 A 20,20 0 0 1 720,240 L 720,100 A 20,20 0 0 1 740,80 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="840" y="114" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Auth service</text>
  <text x="840" y="152" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">auth</text>
  <text x="840" y="192" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.72">verifies osc_ key</text>
  <text x="840" y="214" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">signs stream JWT</text>

  <path d="M 1060,100 A 90,20 0 0 1 1240,100 L 1240,240 A 90,20 0 0 1 1060,240 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <path d="M 1060,100 A 90,20 0 0 0 1240,100" fill="none" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="1150" y="152" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Token</text>
  <text x="1150" y="182" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">Stream JWT</text>
  <text x="1150" y="208" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">aud=stream · ~1h</text>

  <path d="M 1050,560 L 1250,560 A 20,20 0 0 1 1270,580 L 1270,720 A 20,20 0 0 1 1250,740 L 1050,740 A 20,20 0 0 1 1030,720 L 1030,580 A 20,20 0 0 1 1050,560 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="1150" y="594" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Consumer</text>
  <text x="1150" y="632" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">Client connects</text>
  <text x="1150" y="672" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.72">WS :9600</text>
  <text x="1150" y="694" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.72">gRPC :9601</text>

  <path d="M 560,490 L 860,490 A 20,20 0 0 1 880,510 L 880,730 A 80,80 0 0 1 800,810 L 500,810 A 20,20 0 0 1 480,790 L 480,570 A 80,80 0 0 1 560,490 Z" fill="#B87CFF" fill-opacity="0.07" stroke="#B87CFF" stroke-opacity="1" stroke-width="2"></path>
  <text x="516" y="532" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="#B87CFF" fill-opacity="1" style="text-transform:uppercase">Gateway</text>
  <text x="516" y="578" text-anchor="start" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="28" font-weight="400" letter-spacing="-0.5" fill="currentColor">Optimum Gateway</text>
  <circle cx="524" cy="628" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="540" y="632" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Reads Authorization header</text>
  <circle cx="524" cy="660" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="540" y="664" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Verifies signature via JWKS</text>
  <circle cx="524" cy="692" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="540" y="696" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Checks aud=stream · exp</text>
  <circle cx="524" cy="724" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="540" y="728" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Admits or rejects the stream</text>

  <path d="M 80,440 L 280,440 A 20,20 0 0 1 300,460 L 300,600 A 20,20 0 0 1 280,620 L 80,620 A 20,20 0 0 1 60,600 L 60,460 A 20,20 0 0 1 80,440 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="180" y="482" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Allowed</text>
  <text x="180" y="524" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">Block stream</text>
  <text x="180" y="566" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">blocks · blobs</text>

  <path d="M 80,690 L 280,690 A 20,20 0 0 1 300,710 L 300,850 A 20,20 0 0 1 280,870 L 80,870 A 20,20 0 0 1 60,850 L 60,710 A 20,20 0 0 1 80,690 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="180" y="732" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Rejected</text>
  <text x="180" y="774" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">401</text>
  <text x="180" y="816" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">Unauthenticated</text>
</svg>

## Enable it

Add the stream fields to `config/app_conf.yml` and restart. Only `stream_enable`
is required; the rest have the defaults shown.

```yaml
stream_enable: true            # default: false
stream_only: false             # default: false — full gateway (CL + mesh publish)
stream_addr: 127.0.0.1:9600    # default — WebSocket listener (own port, off /metrics)
stream_grpc_addr: 127.0.0.1:9601 # default — gRPC listener
stream_require_auth: true      # verify consumer JWTs; false = loopback only
stream_max_conns: 256          # global connection cap
stream_max_conns_per_sub: 8    # per-consumer-key connection cap
stream_buffer_size: 64         # per-connection ring buffer (drop-on-overflow)
stream_publish_enable: false   # default: false (OPT_STREAM_PUBLISH_ENABLE) — gRPC block push, see below
```

Set `stream_only: true` if you only want the stream and do not run a consensus
client. The gateway still joins the mesh but does not publish. Because it never
starts the CL host, `/health` reports `cl_peers`, `cl_health` and
`subscribed_topics` as `skipped` and returns 200 on the mesh signals alone.
`/health` does not require `telemetry_enable`. If a `stream_only` node runs
inside a private network with no public IP, set `agent_mump2p_not_dialable:
true` (or `agent_mump2p_announce_ip` behind a TCP load balancer); see
[Mesh address](02_configuration.md#mesh-address).

The gateway verifies consumer tokens against the JWKS at your `remote_auth_url`,
so it must point at the same auth service that mints the stream tokens.

> **Exposure.** Listeners default to loopback (`127.0.0.1:9600` /
> `127.0.0.1:9601`), separate from the `/metrics` and `/health` port. Enabling
> the stream does not bind every interface. A non-loopback bind is an operator
> choice and must sit behind a trusted TLS-terminating proxy — the gateway does
> not terminate TLS. Disabling auth is allowed only on a loopback bind.

## Step 1 — mint a stream key (console)

Open the [Optimum Partner Console](https://console.getoptimum.xyz/) and select
the operator you are minting for. **Check the network picker (top right) first** —
the key is minted for the selected chain (Hoodi or Mainnet). Open
**Signal** → **Gateways & keys** (**Manage gateways**, or **Keys** on a
self-serve account, when Signal is not enabled), choose the
**Stream consumers** tab, create a key, name it after the downstream consumer,
and copy the value.

The **Stream consumers** tab is hidden while Optimum has consumer keys switched
off. Signal then says the account cannot mint a consumer token yet; contact
Optimum support.

* The raw `osc_` key is shown **once** and cannot be retrieved again — copy it
  before dismissing the dialog.
* Mint **one key per consumer**. Revocation and the per-connection cap are both
  per key, so a shared key cannot be cut off individually.
* Use a **Hoodi** key with a Hoodi gateway, and a **Mainnet** key with a
  Mainnet gateway. The picker must match the gateway's chain, the same rule as
  `ogw_live_` API keys.

## Step 2 — exchange the key for a JWT

The consumer swaps its `osc_` key for a JWT. The key is the request body, so
there is no `Authorization` header on this call:

```bash
curl -X POST https://auth.getoptimum.io/api/v1/stream/token \
  -H "content-type: application/json" \
  -d '{"stream_key":"osc_live_..."}'
```

```json
{
  "access_token": "eyJhbGciOiJFUzI1NiIsImtpZCI6...",
  "token_type": "Bearer",
  "expires_in": 3600,
  "operator_id": "1"
}
```

The `access_token` is the stream JWT. Decoded, its claims look like this — the
gateway checks `aud=stream`, and caps and revocation key off `sub`
(`as_<streamKeyId>`). Hoodi example:

```json
{
  "aud": "stream",
  "iss": "https://auth.getoptimum.io",
  "sub": "as_6772872d87e3e0e1f6a6c97630413fa9",
  "operator_id": "1",
  "chain_id": "560048",
  "cluster_ids": ["optimum_ethereum_hoodi_v0_1"],
  "iat": 1786709057,
  "exp": 1786712657
}
```

A Mainnet token uses `chain_id` `"1"` and
`cluster_ids: ["optimum_ethereum_mainnet_v0_1"]` (or the Mainnet cluster ID
Optimum assigned you at onboarding).

Tokens are short-lived (default `3600s`, ceiling `21600s`). A real consumer
re-runs this call to refresh before expiry — the same way an OAuth client renews
a token. The gateway verifies the signature locally against the published JWKS
and never calls back to auth, so revoking a key stops **new** tokens immediately
but an already-issued token keeps working until it expires. Keep the lifetime
short so a cutoff takes effect quickly.

## Step 3 — open a stream

There are two payload modes:

* **metadata** (default) — the decoded block event only: slot, proposer, roots,
  size, source, timing. No block bytes.
* **raw** — the same event **plus** the verbatim `ssz_snappy` block bytes as a
  base64 `raw` field.

Set the token once, then connect.

```bash
TOKEN=$(curl -s -X POST https://auth.getoptimum.io/api/v1/stream/token \
  -H "content-type: application/json" \
  -d '{"stream_key":"osc_live_..."}' | jq -r .access_token)
```

### WebSocket

```bash
wscat -H "Authorization: Bearer $TOKEN" \
  -c "ws://GATEWAY_HOST:9600/api/v1/stream/blocks?mode=metadata"
```

Each block arrives as one JSON frame (metadata mode):

```json
{
  "type": "block",
  "slot": 3706300,
  "proposer_index": 535778,
  "parent_root": "saTBS/MRxOtn3FMP5vZGLhMjcgDYoJo5ISec1nGpt8M=",
  "state_root": "HgD2msizU7N6A6663xIsK5LiauwtPVGTY4Gnbc9mfIg=",
  "block_size_bytes": 17365,
  "topic": "/eth2/c6ecb76c/beacon_block/ssz_snappy",
  "source": "mump2p",
  "received_at_ms": 1786689003070,
  "gateway_id": "ag_...",
  "fork_digest": "c6ecb76c",
  "stale": false
}
```

For **raw** mode, use `mode=raw`; the frame additionally carries the block bytes:

```json
{ "type": "block", "slot": 3706300, "...": "...", "raw": "8gAA...base64 ssz_snappy..." }
```

Browsers cannot set request headers, so pass the token via the
`Sec-WebSocket-Protocol` header instead — offer two values, the marker
`optimum.stream.v1` and `bearer.<jwt>`. The server negotiates only the marker
and never echoes the token.

### gRPC

```bash
grpcurl -plaintext \
  -import-path proto \
  -proto getoptimum/optimum_gateway/service/stream/v1/stream.proto \
  -H "authorization: Bearer $TOKEN" \
  -d '{"mode":"metadata"}' \
  GATEWAY_HOST:9601 \
  getoptimum.optimum_gateway.service.stream.v1.BlockStreamService/Subscribe
```

Each block is a `block` frame:

```json
{
  "block": {
    "slot": "3706300",
    "proposerIndex": "535778",
    "parentRoot": "saTBS/MRxOtn3FMP5vZGLhMjcgDYoJo5ISec1nGpt8M=",
    "stateRoot": "HgD2msizU7N6A6663xIsK5LiauwtPVGTY4Gnbc9mfIg=",
    "blockSizeBytes": "17365",
    "topic": "/eth2/c6ecb76c/beacon_block/ssz_snappy",
    "source": "mump2p",
    "receivedAtMs": "1786689003070",
    "gatewayId": "ag_...",
    "forkDigest": "c6ecb76c"
  }
}
```

The stream is open-ended, so stop it yourself: Ctrl-C for WebSocket, or
`-max-time <seconds>` for gRPC. A trailing gRPC `DeadlineExceeded` is your own
timeout expiring, not a server error.

### Lag signal

Each connection has a bounded buffer. If a consumer reads too slowly and the
buffer overflows, the gateway drops events and sends a lag frame with the
cumulative dropped count, then resumes. A slow consumer never stalls the gateway.

```json
{ "type": "lagged", "dropped": 12 }
```

Over gRPC the same signal is a `lagged` frame: `{ "lagged": { "dropped": "12" } }`.

### Liveness signal

A quiet feed and a broken one look identical over a healthy connection: the
transport stays up on its own pings while no blocks arrive. The gateway
therefore emits a heartbeat every `stream_heartbeat_interval_sec` (default
`20`), whether or not blocks are flowing. Setting it to `0` disables the frame
entirely, which puts you back to not being able to tell those two apart.

```json
{ "type": "heartbeat", "last_slot": 3706300, "expected_slot": 3706302, "silence_ms": 24120 }
```

Over gRPC the same signal is a `heartbeat` frame:
`{ "heartbeat": { "lastSlot": "3706300", "expectedSlot": "3706302", "silenceMs": "24120" } }`.

| Field | Meaning |
| --- | --- |
| `last_slot` | Last slot actually written to **your** connection; `0` before the first block |
| `expected_slot` | Slot the chain should be on now, derived from the wall clock |
| `silence_ms` | Milliseconds since the last block was written to your connection; `0` before the first |

`expected_slot - last_slot` is an **observation, not a verdict**. It also grows
for slots the chain legitimately skipped, and it is meaningless before the
first block, so correlate it against chain state before concluding anything. A
large, sustained difference says the feed you are attached to is behind; it
does not say which slots exist, and reconnecting will not recover a gap that
happened on the gateway's ingest side.

What the frame does prove is that the connection is alive and which slot was
last delivered to it. So alert on heartbeats going **missing**, which is the
failure this frame exists to expose, rather than on the arithmetic alone. For
loss on *your* connection specifically, `lagged` is the signal.

### Holding a stream open for weeks

Streams are meant to stay open indefinitely.

<svg viewBox="0 0 1100 668" xmlns="http://www.w3.org/2000/svg" role="img" aria-label="Long-running stream lifecycle: connect with stream JWT, receive blocks and heartbeats, send keepalives and in-band token refresh on the same connection, then reconnect after gateway GOAWAY" style="width:100%;height:auto;max-width:1040px;display:block;margin:1.25rem auto;">
  <defs>
    <marker id="lifecycle-arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
      <path d="M0,0 L10,5 L0,10 L2.2,5 Z" fill="currentColor" fill-opacity="0.55"></path>
    </marker>
    <marker id="lifecycle-arrow-open" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse" markerUnits="userSpaceOnUse">
      <path d="M0.5,0.5 L9,5 L0.5,9.5" fill="none" stroke="currentColor" stroke-opacity="0.35" stroke-width="1.25"></path>
    </marker>
  </defs>

  <text x="550" y="28" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Long-running stream lifecycle</text>

  <rect x="100" y="262" width="900" height="200" rx="8" fill="currentColor" fill-opacity="0.03" stroke="currentColor" stroke-opacity="0.18" stroke-width="1.25"></rect>

  <line x1="220" y1="190" x2="220" y2="610" stroke="currentColor" stroke-opacity="0.2" stroke-width="1.25" stroke-dasharray="4 4"></line>
  <line x1="880" y1="190" x2="880" y2="610" stroke="#B87CFF" stroke-opacity="0.35" stroke-width="1.25" stroke-dasharray="4 4"></line>

  <path d="M 130,66 L 310,66 A 20,20 0 0 1 330,86 L 330,166 A 20,20 0 0 1 310,186 L 130,186 A 20,20 0 0 1 110,166 L 110,86 A 20,20 0 0 1 130,66 Z" fill="currentColor" fill-opacity="0.035" stroke="currentColor" stroke-opacity="0.32" stroke-width="1.25"></path>
  <text x="220" y="96" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.55" style="text-transform:uppercase">Consumer</text>
  <text x="220" y="130" text-anchor="middle" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="22" font-weight="400" letter-spacing="-0.5" fill="currentColor">Stream consumer</text>
  <text x="220" y="156" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.72">WS :9600</text>
  <text x="220" y="176" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.6">gRPC :9601</text>

  <path d="M 780,46 L 1020,46 A 20,20 0 0 1 1040,66 L 1040,126 A 60,60 0 0 1 980,186 L 740,186 A 20,20 0 0 1 720,166 L 720,106 A 60,60 0 0 1 780,46 Z" fill="#B87CFF" fill-opacity="0.07" stroke="#B87CFF" stroke-opacity="1" stroke-width="2"></path>
  <text x="756" y="86" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="#B87CFF" fill-opacity="1" style="text-transform:uppercase">Gateway</text>
  <text x="756" y="122" text-anchor="start" font-family="&#34;ABC Diatype&#34;, &#34;Inter Tight&#34;, system-ui, sans-serif" font-size="28" font-weight="400" letter-spacing="-0.5" fill="currentColor">Optimum Gateway</text>
  <circle cx="762" cy="148" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="778" y="152" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Block stream listener</text>
  <circle cx="762" cy="172" r="2.5" fill="#B87CFF" fill-opacity="0.85"></circle>
  <text x="778" y="176" text-anchor="start" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="15" font-weight="500" fill="currentColor" fill-opacity="0.78">Verifies stream JWT</text>

  <line x1="232" y1="228" x2="868" y2="228" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="216" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">1 · Connect</text>
  <text x="550" y="248" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">Bearer stream JWT · WS or gRPC</text>

  <line x1="868" y1="300" x2="232" y2="300" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="288" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">Blocks</text>
  <text x="550" y="320" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">beacon blocks · blobs</text>

  <line x1="868" y1="348" x2="232" y2="348" stroke="currentColor" stroke-opacity="0.45" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="336" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">Heartbeats</text>
  <text x="550" y="368" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">every ~20s · alert if missing</text>

  <line x1="232" y1="396" x2="868" y2="396" stroke="currentColor" stroke-opacity="0.45" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="384" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">Keepalive pings</text>
  <text x="550" y="416" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">~every 30s · NAT / conntrack</text>

  <text x="550" y="437" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="13" font-weight="700" letter-spacing="0.4" fill="currentColor" fill-opacity="0.65">2 · same connection stays open (hours / weeks)</text>
  <text x="550" y="455" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="500" fill="currentColor" fill-opacity="0.45">alert on missing heartbeats — not on quiet slots</text>
  <text x="988" y="288" text-anchor="end" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="500" fill="currentColor" fill-opacity="0.4">↻ repeats</text>

  <line x1="232" y1="500" x2="868" y2="500" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="488" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">3 · In-band token refresh</text>
  <text x="550" y="520" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">{ &#34;token&#34;: &#34;eyJ…&#34; } · before exp · no reconnect required</text>

  <line x1="868" y1="552" x2="232" y2="552" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="540" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">GOAWAY</text>
  <text x="550" y="572" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">gateway restart or TLS reload</text>

  <line x1="232" y1="604" x2="868" y2="604" stroke="currentColor" stroke-opacity="0.55" stroke-width="1.25" marker-end="url(#lifecycle-arrow)"></line>
  <text x="550" y="592" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="11" font-weight="700" letter-spacing="1.1" fill="currentColor" fill-opacity="0.7" style="text-transform:uppercase">4 · Reconnect</text>
  <text x="550" y="624" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="14" font-weight="500" fill="currentColor" fill-opacity="0.55">new Bearer JWT · gap not replayed</text>
  <text x="550" y="650" text-anchor="middle" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="500" fill="currentColor" fill-opacity="0.45">Nothing is buffered across connections — detect gaps, do not assume replay</text>

  <path d="M 214,612 C 70,612 46,600 46,420 C 46,240 118,228 208,228" fill="none" stroke="currentColor" stroke-opacity="0.35" stroke-width="1.25" stroke-dasharray="6 4" marker-end="url(#lifecycle-arrow-open)"></path>
  <text x="38" y="420" text-anchor="middle" transform="rotate(-90 38 420)" font-family="Geist, ui-sans-serif, system-ui, sans-serif" font-size="12" font-weight="500" fill="currentColor" fill-opacity="0.45">repeat for weeks</text>
</svg>

Three obligations fall on the client.

**Send transport keepalives.** During a quiet stretch nothing between you and
the gateway generates traffic, and NAT and conntrack entries expire. The
gateway accepts client pings as often as every `stream_keepalive_min_time_sec`
(default `20`) and permits them with no active stream. Ping somewhat less often
than that, for example every 30s: pings faster than the minimum are answered
with GOAWAY `too_many_pings`. gRPC clients send no keepalives at all unless
configured, so this must be set explicitly.

**Reconnect on GOAWAY.** A gateway restart, or a reload of the TLS terminator
in front of it, sends GOAWAY. Reconnect, and account for the gap.

**Retry `Internal`, not only `Unavailable`.** A stream cut *after* its first
block ends as `Internal`, because response headers are already sent and a reset
is all that remains; cut *before* the first block it ends as `Unavailable`.
Most gRPC retry policies treat `Internal` as non-retryable, so a default
configuration will not reconnect you.

#### Gaps are permanent

Nothing is buffered across connections and nothing is ever replayed, so every
reconnect is a permanent hole. Detect holes rather than assuming their absence.

But **a gap in the slot sequence is not by itself evidence of loss**: slots the
network left empty are normal and produce no block at all. A jump from 100 to
102 may mean slot 101 was missed, or that nobody proposed it. Reconcile against
your own beacon node or an archive to tell the two apart. A `lagged` frame is
the one signal that says this connection definitely dropped events.

#### One event per observation, so deduplicate deliberately

The stream carries one event **per source observation**, by design: the same
block seen over both libp2p and mump2p arrives twice, distinguished by
`source`. Those two are not redundant, they are the cross-path comparison, and
collapsing them throws away the per-path arrival timing.

Same-source repeats used to reach consumers as well: one slot was measured
arriving twice over `mump2p` 9ms apart, with `block_size_bytes` differing
between the two (35053 vs 35047) because the block had been re-encoded. The
gateway now collapses those at the source on
`(source, slot, proposer_index, state_root)`, so you should not normally see
them. Do not treat that as absolute: the window is 30 seconds and the state is
per-process, so a gateway restart or a very late repeat can still let one
through.

Pick the key for what you are counting:

| You want | Key on |
| --- | --- |
| Unique blocks | `(slot, proposer_index, state_root)` |
| Per-path observations | `(slot, proposer_index, state_root, source)` |

`state_root` belongs in both. A proposer can equivocate and publish two
genuinely different blocks for one slot, so `(slot, proposer_index)` alone is
not a block identity and would silently discard the second one.

Never key on `block_size_bytes` or `received_at_ms`. Both are per-observation
and legitimately differ between paths, so they are not stable identity.

### Refreshing the token in-band

A stream held for weeks outlives its JWT. The gRPC request stream stays open
for exactly this: send another `SubscribeRequest` carrying only a `token` at
any time and the connection adopts it. Over WebSocket, send the same as a text
frame.

```json
{ "token": "eyJhbGciOi..." }
```

Refresh well before `exp`; every 45 minutes for a one-hour token is ample.
Every `stream_reauth_interval_sec` (default 60) the gateway re-verifies the last
accepted token. Any failure ends the stream: a refresh that does not verify, or a
token that expired without a refresh. gRPC returns `Unauthenticated`; WebSocket
closes `1008`. Implement refresh before you
rely on a long-lived stream.

> `grpcurl -d '{"mode":"..."}'` sends one message and half-closes, so it cannot
> refresh. That is a supported shape for a short session, and it is also how
> clients built against the previous server-streaming signature behave.

## Push blocks (gRPC only)

With `stream_publish_enable: true` (env `OPT_STREAM_PUBLISH_ENABLE`), a consumer
can push a beacon block into the gateway over the same gRPC `Subscribe` stream.
WebSocket stays read-only. The setting is off by default. Startup fails unless:

1. `stream_enable` is `true`.
2. `stream_require_auth` is `true`.
3. `stream_grpc_addr` is a loopback IP such as `127.0.0.1` (a hostname such as `localhost` fails), because push tokens travel over plaintext gRPC. Anything that can reach the gRPC listener can push with a granted token: a proxy forwarding external traffic to `stream_grpc_addr`, `network_mode: host`, or another container in the same pod. With push on, do not expose the gRPC listener through a proxy.
4. `stream_only` is `false`, because a push targets the CL and `stream_only` skips it.

The token needs the `stream:publish` grant in `scope` and a `chain_id` for this gateway's chain. Rules:

* Send the token in gRPC metadata. The first message selects the `mode` and topics. A `block` in the first message is rejected with `InvalidArgument`, and a token in it is ignored.
* Later messages may carry a `token`, a `block`, or both. The token applies first.
* `block` is `snappy(SSZ(SignedBeaconBlock))`.
* Every push re-verifies the current token. A denial ends the stream: `Unauthenticated` for a token that no longer verifies, `PermissionDenied` for a token without the `stream:publish` grant or with a missing or different `chain_id`.
* There is no per-push reply. `mump2p_stream_publish_total{outcome}` (`accepted`, `duplicate`, `stale`, `invalid`, `denied`) counts outcomes across all pushes; it cannot tell the outcome of one push.
* The gRPC receive limit is about 12 MiB.

> **Warning.** Grant `stream:publish` only to trusted internal apps. The gateway does not check the proposer signature and does not rate-limit pushes. An `accepted` push does not guarantee delivery: the mump2p publish can fail, and the propagation gates can keep it from the CL. A pushed block can still reach every gateway and its CL through mump2p, so a bad push can lower peer scores fleet-wide.

Subscribers on this gateway see a pushed block with `source` `stream`. Other
gateways see it as `mump2p`. The gateway's own mump2p self-echoes, including of a push, do not feed `mump2p_health` or the last-block time.

## Errors

Connection-time (gateway WebSocket / gRPC):

| Condition | WebSocket | gRPC |
| --- | --- | --- |
| Missing / bad token | `401 Unauthorized` | `Unauthenticated` |
| Invalid `mode` | `400 Bad Request` | `InvalidArgument` |
| Connection cap reached | `503 Service Unavailable` | `ResourceExhausted` |

Mid-stream:

| Condition | WebSocket | gRPC |
| --- | --- | --- |
| Presented token stopped verifying | close `1008`, reason `token expired, refresh required` | `Unauthenticated` |
| Refreshed token failed or has another subject | close `1008`, reason `token refresh rejected` | `Unauthenticated` |
| Gateway or terminator restarted | close | GOAWAY, then `Unavailable` |
| Stream cut after the first block | close | `Internal` |

Token exchange (`POST /api/v1/stream/token` on the auth service) is a different call. Unknown, suspended, or revoked `osc_` keys fail there as `401 invalid_key` — the gateway never sees that status on the stream.

## Metrics

Consumer stream series are exported on the telemetry port (`telemetry_port`,
default `48123`) when `stream_enable` is true. See
[Metrics — Consumer Block Stream](metrics.md#consumer-block-stream) for names
and types (`mump2p_stream_*`).

```bash
curl -s http://localhost:48123/metrics | grep mump2p_stream_
```

## Availability

The stream is live on **Hoodi and Mainnet**. Mint the consumer key in the
[Partner Console](https://console.getoptimum.xyz/) with the matching network
selected, and exchange it at `https://auth.getoptimum.io/api/v1/stream/token`.

| Network | Console picker | Cluster ID (typical) |
| --- | --- | --- |
| Hoodi | Hoodi | `optimum_ethereum_hoodi_v0_1` |
| Mainnet | Mainnet | `optimum_ethereum_mainnet_v0_1` |

Use the cluster ID Optimum assigned you at onboarding if it differs from the
table.
