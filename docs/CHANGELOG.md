# Optimum Gateway - Version History & Changelog

**Latest Release:** [v2.0.4](./versions/v2.0.4/release_notes.md) *(Hoodi only — Glamsterdam)*  
**Latest Docs:** [v2.0.4 Documentation](./versions/v2.0.4/index.md)

## Supported Versions

| Version                             | Status                                       | Docker Image                |
| ----------------------------------- | -------------------------------------------- | --------------------------- |
| v2.0.4                              | LATEST (Hoodi only)                          | `getoptimum/gateway:v2.0.4` |
| v2.0.2 (starts Glamsterdam support) | supported (Hoodi only) / upgrade recommended | `getoptimum/gateway:v2.0.2` |
| v2.0.1                              | supported (Hoodi only)                       | `getoptimum/gateway:v2.0.1` |
| v1.3.6                              | supported (Mainnet only)                     | `getoptimum/gateway:v1.3.6` |

## v2.0.4 (Current — Hoodi only)

**Docker Image:** `getoptimum/gateway:v2.0.4`

v2.0.4 is the current release for **Hoodi only** and the first public release after v2.0.2. Because Glamsterdam is live on Hoodi only, v2.0.4 targets Hoodi (`optimum_ethereum_hoodi_v0_2`) only; **Mainnet operators should continue running [v1.3.6](./versions/v1.3.6/release_notes.md)** (`optimum_ethereum_mainnet_v0_1`). v2.0.2 and v2.0.1 (Hoodi) stay supported. v1.3.6 (Mainnet) stays supported.

### Highlights

* **Fixed: repeated duplicate deliveries over mump2p.** Stops mump2p repair activity from redelivering an already delivered message about every 2 minutes. Upgrade every Hoodi gateway you run, because gateways on v2.0.1 or v2.0.2 can keep causing duplicates.
* **Fixed: stale `execution_payload` envelopes are skipped.** Envelopes more than 3 slots away from the current slot are no longer forwarded in either direction, matching beacon blocks.
* **New: `execution_payload` arrival measurements.** Adds `mump2p_gateway_execution_payload_arrival_mump2p_ms`, `mump2p_gateway_execution_payload_arrival_libp2p_ms`, `mump2p_gateway_execution_payload_first_seen_mump2p_total`, and `mump2p_gateway_execution_payload_first_seen_libp2p_total` on `/metrics`.
* **Hoodi only (`optimum_ethereum_hoodi_v0_2`).** Upgrading from v2.0.1 or v2.0.2 needs only the new image. If upgrading from v1.x on Hoodi, also update `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2` (no new API key or re-enrollment needed). Mainnet stays on v1.3.6.
* **Carries forward v2.0.2.** Includes `execution_payload` topic bridging, the mump2p v2 protocol, the Kubernetes `/dev/shm` `Memory` `emptyDir` requirement (Helm chart `0.5.0+`), and the Docker `--shm-size=1g` recommendation.

[Full release notes](./versions/v2.0.4/release_notes.md) · [Documentation](./versions/v2.0.4/index.md)

## v2.0.2 (Supported — Hoodi only)

**Docker Image:** `getoptimum/gateway:v2.0.2`

v2.0.2 stays supported for **Hoodi only** (`optimum_ethereum_hoodi_v0_2`). It prepared the Hoodi cluster for the **Glamsterdam (Gloas) hard fork** by adding `execution_payload` topic bridging on top of mump2p v2. Upgrade to [v2.0.4](./versions/v2.0.4/release_notes.md) for the fix that stops repeated duplicate deliveries over mump2p.

### Highlights

* **Hoodi Glamsterdam (Gloas) hard fork — `execution_payload` topic bridging.** Bridges the Gloas `execution_payload` GossipSub topic between CL clients and the mump2p mesh with no configuration changes required. Envelopes exceeding the consensus gossip size budget are safely skipped.
* **Hoodi only (`optimum_ethereum_hoodi_v0_2`).** Built for the Hoodi Glamsterdam hard fork. If upgrading from v1.x on Hoodi, also update `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2` (no new API key or re-enrollment needed). Mainnet stays on v1.3.6.
* **Execution payload telemetry.** Adds `mump2p_gateway_execution_payload_received_total`, `mump2p_gateway_execution_payload_skipped_total`, and `mump2p_gateway_execution_payload_size_bytes` on `/metrics`.
* **Carries forward v2.0.1.** Includes the mump2p v2 protocol, Kubernetes `/dev/shm` `Memory` `emptyDir` requirement (Helm chart `0.5.0+`), Docker `--shm-size=1g` recommendation, `allow_non_direct_cl_peers`, and mump2p v2 / SHM telemetry.

[Full release notes](./versions/v2.0.2/release_notes.md) · [Documentation](./versions/v2.0.2/index.md)

## v2.0.1 (Supported — Hoodi only)

**Docker Image:** `getoptimum/gateway:v2.0.1`

v2.0.1 stays supported for **Hoodi only**. **On Hoodi, this was a hard release**: the Hoodi cluster ID changed from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`**, so Hoodi operators upgrading from v1.x must update both the image and `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) together. Existing Hoodi API keys and enrolled credentials work without re-issuance. Upgrade to [v2.0.4](./versions/v2.0.4/release_notes.md) for Hoodi Glamsterdam `execution_payload` bridging and the fix that stops repeated duplicate deliveries over mump2p.

### Highlights

* **mump2p v2 protocol.** Upgrades the mesh protocol to mump2p v2 for improved stability and reliability.
* **Hard release for Hoodi (`optimum_ethereum_hoodi_v0_2`).** Update `gateway_cluster_id` / `OPT_GATEWAY_CLUSTER_ID` from `optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2` when upgrading from v1.x. No new API key or re-enrollment is needed.
* **Shared memory (`/dev/shm`) on Kubernetes.** The v2.0.1 container requires a `Memory` `emptyDir` mounted at `/dev/shm` (recommended `sizeLimit: 1Gi`) on Kubernetes. The official Helm chart (`0.5.0+`) mounts this by default (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`). Custom Kubernetes manifests or older charts must add this mount before upgrading. On Docker, passing `--shm-size=1g` is recommended.
* **Optional `allow_non_direct_cl_peers` flag (`OPT_ALLOW_NON_DIRECT_CL_PEERS`, default `false`).** Keeps `direct_cl_peers` auto-reconnect while disabling its connect-time peer-ID allowlist.
* **Expanded mump2p v2 telemetry.** Exposes mump2p v2 protocol (`mump2p_rlnc_*`, `mump2p_chunks_published_total`, `mump2p_config_info`, `mump2p_node_up_info`) and shared-memory (`mump2p_shm_*`) Prometheus metrics on `/metrics`.

[Full release notes](./versions/v2.0.1/release_notes.md) · [Documentation](./versions/v2.0.1/index.md)

## v1.3.6 (Supported — Mainnet only)

**Docker Image:** `getoptimum/gateway:v1.3.6`

v1.3.6 is the supported release for **Mainnet only** (`optimum_ethereum_mainnet_v0_1`). Hoodi has moved to mump2p v2 on v2.0.1 and Glamsterdam on **[v2.0.4](./versions/v2.0.4/release_notes.md)**. A Mainnet gateway already reachable on `33213` needs no configuration change.

### Highlights

* **Load-balancer announce address.** `agent_mump2p_announce_ip` and `agent_mump2p_announce_port` are the address other gateways dial. The gateway still listens on `agent_mump2p_port`. Unset, it announces the address it detects on the host.
* **Outbound-only gateways.** `agent_mump2p_not_dialable: true` registers the gateway and announces no mesh address. Other gateways do not dial it. Do not combine it with the announce IP or port.
* **Attestations are forwarded on each aggregation tick.** The gateway no longer holds them until 2s after the slot's block (4s without one) or cuts them off 8s into the slot. Attestations outside the current slot are still dropped.

[Full release notes](./versions/v1.3.6/release_notes.md) · [Documentation](./versions/v1.3.6/index.md)

## v1.3.5 (Unsupported)

**v1.3.5 is unsupported.** Docs for this release have been removed. Upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.3.4 (Unsupported)

**v1.3.4 is unsupported.** Docs for this release have been removed. Upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.3.3 (Unsupported)

**v1.3.3 is unsupported.** Docs for this release have been removed. It contained security vulnerabilities. Partners still on v1.3.3 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.3.2 (Unsupported)

**v1.3.2 is unsupported.** Docs for this release have been removed. It contained security vulnerabilities. Partners still on v1.3.2 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.3.1 (Deprecated)

**v1.3.1 is deprecated.** Docs for this release have been removed. Partners still on v1.3.1 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.3.0 (Deprecated)

**v1.3.0 is deprecated.** Docs for this release have been removed. Partners still on v1.3.0 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.2.0 (Deprecated)

**v1.2.0 is deprecated.** Docs for this release have been removed. Partners still on v1.2.0 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.1.1 (Deprecated)

**v1.1.1 is deprecated.** Docs for this release have been removed. Partners still on v1.1.1 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## v1.0.2 (Deprecated)

**v1.0.2 is deprecated.** Docs for this release have been removed. Partners still on v1.0.2 must upgrade to **[v2.0.4](./versions/v2.0.4/release_notes.md)** (`getoptimum/gateway:v2.0.4`) on Hoodi or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`) on Mainnet.

## Important: Deprecated Versions

**The following versions are deprecated and no longer supported. Upgrade to v2.0.4 on Hoodi or v1.3.6 on Mainnet. v1.3.2 and v1.3.3 are unsupported because they contained security vulnerabilities.**

| Version     | Status     |
| ----------- | ---------- |
| v1.3.5      | DEPRECATED |
| v1.3.4      | DEPRECATED |
| v1.3.3      | DEPRECATED |
| v1.3.2      | DEPRECATED |
| v1.3.1      | DEPRECATED |
| v1.3.0      | DEPRECATED |
| v1.2.0      | DEPRECATED |
| v1.1.1      | DEPRECATED |
| v1.0.2      | DEPRECATED |
| v0.0.1-rc1  | DEPRECATED |
| v0.0.1-rc2  | DEPRECATED |
| v0.0.1-rc3  | DEPRECATED |
| v0.0.1-rc4  | DEPRECATED |
| v0.0.1-rc5  | DEPRECATED |
| v0.0.1-rc6  | DEPRECATED |
| v0.0.1-rc7  | DEPRECATED |
| v0.0.1-rc8  | DEPRECATED |
| v0.0.1-rc9  | DEPRECATED |
| v0.0.1-rc10 | DEPRECATED |
| v0.0.1-rc11 | DEPRECATED |
| v0.0.1-rc12 | DEPRECATED |

### Required Action

Move to the current release for your network (`v2.0.4` on **Hoodi**, `v1.3.6` on **Mainnet**). `docker restart` alone keeps the old image, so recreate the container. On **Hoodi** when upgrading from v1.x, also update `gateway_cluster_id` in `config/app_conf.yml` (or `OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2`.

```bash
export OPT_API_KEY=ogw_live_xxx
docker pull getoptimum/gateway:v2.0.4   # Hoodi (use v1.3.6 for Mainnet)
docker rm -f optimum-gateway
docker run --name optimum-gateway --rm \
  --shm-size=1g \
  -p 33212:33212/tcp \
  -p 33213:33213/tcp \
  -p 127.0.0.1:48123:48123/tcp \
  -e OPT_API_KEY=$OPT_API_KEY \
  -v $(pwd)/config:/app/config \
  -v $(pwd)/data/libp2p:/tmp/libp2p \
  -v $(pwd)/data/mump2p:/tmp/mump2p \
  getoptimum/gateway:v2.0.4 \
  -config=/app/config/app_conf.yml
```

If you run with `--network host`, add it to this command, drop the `-p` flags and add `-e OPT_TELEMETRY_ADDR=127.0.0.1`. On Kubernetes (Hoodi v2.0.x), ensure `/dev/shm` is mounted as a `Memory` `emptyDir` volume (enabled by default in Helm chart `0.5.0+`; see [Kubernetes (Helm)](./versions/v2.0.4/05_kubernetes.md#shared-memory)).

## Support

Contact the Optimum team through your provided support channels.
