# v2.0.1

> **Supported release (Hoodi only).** v2.0.1 stays supported for **Hoodi only** (`optimum_ethereum_hoodi_v0_2`). **On Hoodi, this was a hard release** because the Hoodi cluster ID changed from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`** — update both the image and `gateway_cluster_id` together. Hoodi operators should move to **[v2.0.4](../v2.0.4/release_notes.md)** for Glamsterdam support and the fix that stops repeated duplicate deliveries over mump2p. **Mainnet operators should run [v1.3.6](../v1.3.6/release_notes.md).** **v1.3.5 and earlier are unsupported** (v1.3.2 and v1.3.3 contained security vulnerabilities).

## Highlights

* **mump2p v2 protocol.** Upgrades the mesh protocol to mump2p v2 for improved stability and reliability.
* **Hard release for the Hoodi cluster (`optimum_ethereum_hoodi_v0_2`).** Because v2.0.1 uses the mump2p v2 protocol, Hoodi moves to a new cluster ID: **`optimum_ethereum_hoodi_v0_2`** (replacing `optimum_ethereum_hoodi_v0_1`). Hoodi operators must update both the image (`getoptimum/gateway:v2.0.1`) and `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) to `optimum_ethereum_hoodi_v0_2`. Existing Hoodi API keys (`ogw_`) and enrolled credentials (`ojk_`) already authorize the new cluster — no new key or re-enrollment is required. The Mainnet cluster ID (`optimum_ethereum_mainnet_v0_1`) is unchanged.
* **Shared memory (`/dev/shm`) requirement on Kubernetes.** The v2.0.1 image runs an in-image helper over POSIX shared memory (`/dev/shm`). On **Kubernetes**, pods must mount a `Memory` `emptyDir` volume at `/dev/shm` (recommended `sizeLimit: 1Gi`) — without it the container crash-loops with `rlnc-server did not create a shared-memory lane` (`open /dev/shm/go_shm_rlnc_semaphore_mump2p-protocol_lane_0: no such file or directory`). The official Helm chart (`0.5.0+`) configures this automatically (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`); operators on older charts or custom manifests must add the `/dev/shm` mount before upgrading. See [Shared memory (`/dev/shm`)](05_kubernetes.md#shared-memory). On **Docker**, passing `--shm-size=1g` is recommended so shared memory is not constrained by Docker's 64 MB default.
* **Optional `allow_non_direct_cl_peers` flag (`OPT_ALLOW_NON_DIRECT_CL_PEERS`, default `false`).** Keeps `direct_cl_peers` auto-reconnect while disabling its connect-time peer-ID allowlist so other CL peers can connect. Firewall port `33212` to your CL clients whenever filtering is disabled. See [Direct CL Peers](02_configuration.md#direct-cl-peers).
* **Expanded mump2p v2 metrics.** Adds mump2p v2 protocol (`mump2p_rlnc_*`, `mump2p_chunks_published_total`, `mump2p_config_info`, `mump2p_node_up_info`, `mump2p_peers_connected`) and shared-memory (`mump2p_shm_*`) Prometheus metrics on `/metrics`. All existing Partner Dashboard queries continue to work. See [Metrics Reference](metrics.md).

The v1.3.6 networking options (`agent_mump2p_announce_ip`, `agent_mump2p_announce_port`, `agent_mump2p_not_dialable`), attestation forwarding cadence, v1.3.5 consensus behaviour (custody group count 4, far-future `earliest_available_slot` on `status/2`, ping sequence 1), `48123` loopback bind, plain-TCP listeners, join-key enrollment, and consumer block stream carry forward unchanged. CL flags do not change.

## Upgrade from an earlier release

### Docker

1. **On Hoodi**, update `gateway_cluster_id` in `config/app_conf.yml` (or `OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`**. (Mainnet cluster ID is unchanged.)
2. `docker restart` alone keeps the old image — recreate the container with `getoptimum/gateway:v2.0.1` and `--shm-size=1g`. Keep your own `--network`, volumes, and credential env (for example `OPT_JOIN_KEY`). With `--network host`, `-p` does not apply: add `-e OPT_TELEMETRY_ADDR=127.0.0.1` instead.

```bash
export OPT_API_KEY=ogw_live_xxx   # unchanged if you use API keys
docker pull getoptimum/gateway:v2.0.1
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
  getoptimum/gateway:v2.0.1 \
  -config=/app/config/app_conf.yml
```

### Kubernetes

* **Official Helm chart (`0.5.0+`):** `/dev/shm` is already mounted by default (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`). Update `image.digest` to v2.0.1 (and on Hoodi, update `gateway.clusterId` to `optimum_ethereum_hoodi_v0_2`), then run `helm upgrade`.
* **Older Helm charts or custom manifests:** upgrade to chart `0.5.0+` or add a `Memory` `emptyDir` mounted at `/dev/shm` (`sizeLimit: 1Gi`) before deploying v2.0.1. See [Shared memory (`/dev/shm`)](05_kubernetes.md#shared-memory).

### Verify

Confirm health, cluster ID, and mesh peers:

```bash
curl -s http://localhost:48123/health | jq '.status, .version, .checks'
curl -s http://localhost:48123/api/v1/self_info | jq '{gateway_cluster_id, chain, mump2p_peers: .mump2p.total_peers}'
```

No firewall or CL peering changes are required. Keep `33212` private to your CL client.

## Version Status

| Version     | Status                              |
| ----------- | ----------------------------------- |
| v2.0.4      | **CURRENT (Hoodi only)**            |
| v2.0.2      | supported (Hoodi only) / upgrade recommended |
| v2.0.1      | supported (Hoodi only) / upgrade recommended |
| v1.3.6      | **supported (Mainnet only)**        |
| v1.3.5      | DEPRECATED / unsupported            |
| v1.3.4      | DEPRECATED / unsupported            |
| v1.3.3      | DEPRECATED / unsupported |
| v1.3.2      | DEPRECATED / unsupported |
| v1.3.1      | DEPRECATED / unsupported |
| v1.3.0      | DEPRECATED / unsupported |
| v1.2.0      | DEPRECATED / unsupported |
| v1.1.1      | DEPRECATED / unsupported |
| v1.0.2      | DEPRECATED / unsupported |
| v0.0.1-rc12 | REMOVED / unsupported    |
| v0.0.1-rc11 | REMOVED / unsupported    |
