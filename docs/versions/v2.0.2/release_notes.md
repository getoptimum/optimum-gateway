# v2.0.2

> **Supported release (Hoodi only).** v2.0.2 stays supported for **Hoodi only** (`optimum_ethereum_hoodi_v0_2`). It added `execution_payload` topic bridging for the Hoodi Glamsterdam (Gloas) hard fork. Hoodi operators should move to **[v2.0.4](../v2.0.4/release_notes.md)** for the fix that stops repeated duplicate deliveries over mump2p. **Mainnet operators should run [v1.3.6](../v1.3.6/release_notes.md)** (`optimum_ethereum_mainnet_v0_1`). **v1.3.5 and earlier are unsupported** (v1.3.2 and v1.3.3 contained security vulnerabilities).

## Highlights

* **Hoodi Glamsterdam (Gloas) hard fork — `execution_payload` topic bridging.** Bridges the Gloas `execution_payload` GossipSub topic between Consensus Layer clients and the mump2p mesh automatically, with no configuration changes required. Envelopes larger than the consensus gossip size budget are skipped safely.
* **Hoodi only (`optimum_ethereum_hoodi_v0_2`).** v2.0.2 (like v2.0.1) is for **Hoodi only** because Glamsterdam is live on Hoodi only. Operators upgrading from v2.0.1 on Hoodi only need to update the image tag to `getoptimum/gateway:v2.0.2`. Operators upgrading from v1.x on Hoodi must also update `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`** (existing Hoodi API keys and enrolled credentials already authorize the new cluster — no new key or re-enrollment is required). Mainnet stays on **v1.3.6** (`optimum_ethereum_mainnet_v0_1`).
* **Execution payload telemetry.** Adds `mump2p_gateway_execution_payload_received_total`, `mump2p_gateway_execution_payload_skipped_total`, and `mump2p_gateway_execution_payload_size_bytes` on `/metrics`. See [Metrics Reference](metrics.md).

All v2.0.1 changes (mump2p v2 protocol, `/dev/shm` requirement on Kubernetes, `--shm-size=1g` on Docker, `allow_non_direct_cl_peers`, and mump2p v2 / SHM metrics), v1.3.6 networking options (`agent_mump2p_announce_ip`, `agent_mump2p_announce_port`, `agent_mump2p_not_dialable`), attestation forwarding cadence, v1.3.5 consensus behaviour (custody group count 4, far-future `earliest_available_slot` on `status/2`, ping sequence 1), `48123` loopback bind, plain-TCP listeners, join-key enrollment, and consumer block stream carry forward unchanged. CL flags do not change.

## Upgrade from an earlier release (Hoodi)

### Docker

1. **If upgrading from v1.x on Hoodi**, update `gateway_cluster_id` in `config/app_conf.yml` (or `OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`**. (Already set if upgrading from v2.0.1.)
2. `docker restart` alone keeps the old image — recreate the container with `getoptimum/gateway:v2.0.2` and `--shm-size=1g`. Keep your own `--network`, volumes, and credential env (for example `OPT_JOIN_KEY`). With `--network host`, `-p` does not apply: add `-e OPT_TELEMETRY_ADDR=127.0.0.1` instead.

```bash
export OPT_API_KEY=ogw_live_xxx   # unchanged if you use API keys
docker pull getoptimum/gateway:v2.0.2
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
  getoptimum/gateway:v2.0.2 \
  -config=/app/config/app_conf.yml
```

### Kubernetes

* **Official Helm chart (`0.5.0+`):** `/dev/shm` is already mounted by default (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`). Update `image.digest` to v2.0.2 (and ensure `gateway.clusterId` is `optimum_ethereum_hoodi_v0_2`), then run `helm upgrade`.
* **Older Helm charts or custom manifests:** upgrade to chart `0.5.0+` or add a `Memory` `emptyDir` mounted at `/dev/shm` (`sizeLimit: 1Gi`) before deploying v2.0.2. See [Shared memory (`/dev/shm`)](05_kubernetes.md#shared-memory).

### Verify

Confirm health, cluster ID, and mesh peers:

```bash
curl -s http://localhost:48123/health | jq '.status, .version, .checks'
curl -s http://localhost:48123/api/v1/self_info | jq '{gateway_cluster_id, chain, mump2p_peers: .mump2p.total_peers}'
```

No firewall or CL peering changes are required. Keep `33212` private to your CL client.

## Version Status

| Version     | Status                       |
| ----------- | ---------------------------- |
| v2.0.4      | **CURRENT (Hoodi only)**     |
| v2.0.2      | supported (Hoodi only) / upgrade recommended |
| v2.0.1      | supported (Hoodi only) / upgrade recommended |
| v1.3.6      | supported (Mainnet only)     |
| v1.3.5      | DEPRECATED / unsupported     |
| v1.3.4      | DEPRECATED / unsupported     |
| v1.3.3      | DEPRECATED / unsupported |
| v1.3.2      | DEPRECATED / unsupported |
| v1.3.1      | DEPRECATED / unsupported |
| v1.3.0      | DEPRECATED / unsupported |
| v1.2.0      | DEPRECATED / unsupported |
| v1.1.1      | DEPRECATED / unsupported |
| v1.0.2      | DEPRECATED / unsupported |
| v0.0.1-rc12 | REMOVED / unsupported    |
| v0.0.1-rc11 | REMOVED / unsupported    |
