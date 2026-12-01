# Optimum Gateway - Version History & Changelog

**Latest Release:** [v2.0.0](./versions/v2.0.0/release_notes.md)  
**Latest Docs:** [v2.0.0 Documentation](./versions/v2.0.0/index.md)

## Supported Versions

| Version | Status    | Docker Image                |
| ------- | --------- | --------------------------- |
| v2.0.0  | CURRENT   | `getoptimum/gateway:v2.0.0` |
| v1.3.6  | supported | `getoptimum/gateway:v1.3.6` |
| v1.3.5  | supported | `getoptimum/gateway:v1.3.5` |

## v2.0.0 (Current)

**Docker Image:** `getoptimum/gateway:v2.0.0`

v2.0.0 is the current release. **On Hoodi, this is a hard release**: the Hoodi cluster ID changes from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`**, so Hoodi operators must update both the image and `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) together. Existing Hoodi API keys and enrolled credentials work without re-issuance. Mainnet cluster ID is unchanged. v1.3.6 and v1.3.5 stay supported. v1.3.4 is now unsupported and its docs have been removed.

### Highlights

* **mump2p v2 protocol.** Upgrades the mesh protocol to mump2p v2 for improved stability and reliability.
* **Hard release for Hoodi (`optimum_ethereum_hoodi_v0_2`).** Update `gateway_cluster_id` / `OPT_GATEWAY_CLUSTER_ID` from `optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2` when upgrading to v2.0.0. No new API key or re-enrollment is needed.
* **Shared memory (`/dev/shm`) on Kubernetes.** The v2.0.0 container requires a `Memory` `emptyDir` mounted at `/dev/shm` (recommended `sizeLimit: 1Gi`) on Kubernetes. The official Helm chart (`0.5.0+`) mounts this by default (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`). Custom Kubernetes manifests or older charts must add this mount before upgrading. On Docker, passing `--shm-size=1g` is recommended.
* **Optional `allow_non_direct_cl_peers` flag (`OPT_ALLOW_NON_DIRECT_CL_PEERS`, default `false`).** Keeps `direct_cl_peers` auto-reconnect while disabling its connect-time peer-ID allowlist.
* **Expanded mump2p v2 telemetry.** Exposes mump2p v2 protocol (`mump2p_rlnc_*`, `mump2p_chunks_published_total`, `mump2p_config_info`, `mump2p_node_up_info`) and shared-memory (`mump2p_shm_*`) Prometheus metrics on `/metrics`.

[Full release notes](./versions/v2.0.0/release_notes.md) · [Documentation](./versions/v2.0.0/index.md)

## v1.3.6 (Supported)

**Docker Image:** `getoptimum/gateway:v1.3.6`

v1.3.6 stays supported. A gateway already reachable on `33213` needs no configuration change. v1.3.5 stays supported.

### Highlights

* **Load-balancer announce address.** `agent_mump2p_announce_ip` and `agent_mump2p_announce_port` are the address other gateways dial. The gateway still listens on `agent_mump2p_port`. Unset, it announces the address it detects on the host.
* **Outbound-only gateways.** `agent_mump2p_not_dialable: true` registers the gateway and announces no mesh address. Other gateways do not dial it. Do not combine it with the announce IP or port.
* **Attestations are forwarded on each aggregation tick.** The gateway no longer holds them until 2s after the slot's block (4s without one) or cuts them off 8s into the slot. Attestations outside the current slot are still dropped.

[Full release notes](./versions/v1.3.6/release_notes.md) · [Documentation](./versions/v1.3.6/index.md)

## v1.3.5 (Supported)

**Docker Image:** `getoptimum/gateway:v1.3.5`

v1.3.5 stays supported. No partner configuration change.

### Highlights

* **HTML-parser denial of service ([CVE-2026-78661](https://www.cve.org/CVERecord?id=CVE-2026-78661)).** The image is built with `golang.org/x/net` v0.62.0. v1.3.4 carries v0.60.0. The gateway does not parse HTML; the bump clears the advisory from the image.
* **Oversized consensus requests are rejected before they are allocated ([GHSA-q3pr-7m34-94pc](https://github.com/getoptimum/optimum-gateway/security/advisories/GHSA-q3pr-7m34-94pc)).** Each request/response type is capped at its own SSZ size (8 bytes for ping and goodbye, 16 to 25 for metadata, 84 or 92 for status), and an idle inbound exchange is closed after 10 seconds.
* **Consensus clients stop asking the gateway for data columns.** `metadata/3` advertises custody group count 4, and `status/2` sets `earliest_available_slot` to 2^53−1. `status/1` stays an echo. PeerDAS clients that honor the field keep the peer and skip column requests.
* **Ping and metadata both use sequence number 1.** v1.3.4 echoed the requester on ping and advertised sequence number 0. A peer listed in `direct_cl_peers` keeps its address after a disconnect.
* **CL disconnect telemetry.** `mump2p_gateway_cl_peer_disconnected_by_client_total{peer_client}` and `mump2p_gateway_cl_peer_goodbye_total{peer_client,reason}`.

[Full release notes](./versions/v1.3.5/release_notes.md) · [Documentation](./versions/v1.3.5/index.md)

## v1.3.4 (Unsupported)

**v1.3.4 is unsupported.** Docs for this release have been removed. Upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`) or **[v1.3.6](./versions/v1.3.6/release_notes.md)** (`getoptimum/gateway:v1.3.6`).

## v1.3.3 (Unsupported)

**v1.3.3 is unsupported.** Docs for this release have been removed. It contained security vulnerabilities. Partners still on v1.3.3 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.3.2 (Unsupported)

**v1.3.2 is unsupported.** Docs for this release have been removed. It contained security vulnerabilities. Partners still on v1.3.2 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.3.1 (Deprecated)

**v1.3.1 is deprecated.** Docs for this release have been removed. Partners still on v1.3.1 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.3.0 (Deprecated)

**v1.3.0 is deprecated.** Docs for this release have been removed. Partners still on v1.3.0 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.2.0 (Deprecated)

**v1.2.0 is deprecated.** Docs for this release have been removed. Partners still on v1.2.0 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.1.1 (Deprecated)

**v1.1.1 is deprecated.** Docs for this release have been removed. Partners still on v1.1.1 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## v1.0.2 (Deprecated)

**v1.0.2 is deprecated.** Docs for this release have been removed. Partners still on v1.0.2 must upgrade to **[v2.0.0](./versions/v2.0.0/release_notes.md)** (`getoptimum/gateway:v2.0.0`).

## Important: Deprecated Versions

**The following versions are deprecated and no longer supported. Upgrade to v2.0.0 (or v1.3.6). v1.3.2 and v1.3.3 are unsupported because they contained security vulnerabilities.**

| Version     | Status     |
| ----------- | ---------- |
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

Move to the current release. `docker restart` alone keeps the old image, so
recreate the container. On **Hoodi**, also update `gateway_cluster_id` in
`config/app_conf.yml` (or `OPT_GATEWAY_CLUSTER_ID`) from
`optimum_ethereum_hoodi_v0_1` to `optimum_ethereum_hoodi_v0_2`.

```bash
export OPT_API_KEY=ogw_live_xxx
docker pull getoptimum/gateway:v2.0.0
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
  getoptimum/gateway:v2.0.0 \
  -config=/app/config/app_conf.yml
```

If you run with `--network host`, add it to this command, drop the `-p` flags and add `-e OPT_TELEMETRY_ADDR=127.0.0.1`. On Kubernetes, ensure `/dev/shm` is mounted as a `Memory` `emptyDir` volume (enabled by default in Helm chart `0.5.0+`; see [Kubernetes (Helm)](./versions/v2.0.0/05_kubernetes.md#shared-memory)).

## Support

Contact the Optimum team through your provided support channels.
