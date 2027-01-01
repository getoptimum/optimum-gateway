# v2.0.4

> **Current release (Hoodi only — Glamsterdam hard fork).** v2.0.4 is the current release for **Hoodi only**. It fixes repeated duplicate deliveries over mump2p, stops forwarding stale `execution_payload` envelopes, and adds `execution_payload` arrival measurements. Because Glamsterdam is live on Hoodi only, v2.0.4 targets **Hoodi (`optimum_ethereum_hoodi_v0_2`) only** — **Mainnet operators should continue running [v1.3.6](../v1.3.6/release_notes.md)** (`optimum_ethereum_mainnet_v0_1`). v2.0.2 and v2.0.1 (Hoodi) stay supported, and **upgrading them to v2.0.4 is recommended**. v1.3.6 (Mainnet) stays supported. **v1.3.5 and earlier are unsupported** (v1.3.2 and v1.3.3 contained security vulnerabilities).

v2.0.4 is the first public release after v2.0.2. These notes cover every change since v2.0.2.

## Highlights

* **Fixed: repeated duplicate deliveries over mump2p.** In v2.0.1 and v2.0.2, mump2p repair activity for an already delivered message could keep running, so the same message was delivered again about every 2 minutes. For beacon blocks this showed up as repeated `stale_data, skipping publish of beacon_block` logs. Repair now stops once there has been no recent repair request, which removes this redundant traffic. Gateways still on v2.0.1 or v2.0.2 can keep causing duplicates in the cluster, so upgrade every Hoodi gateway you run.
* **Fixed: stale `execution_payload` envelopes are no longer forwarded.** The gateway now reads the slot from each Gloas `execution_payload` envelope and skips any envelope more than 3 slots away from the current slot. This is the same limit already applied to beacon blocks, and it applies in both directions (CL → mump2p and mump2p → CL). Each skipped envelope logs `stale_data, skipping publish of execution_payload` with `slot`, `current_slot`, and `diff`.
* **New: `execution_payload` arrival measurements.** The gateway now records, for each slot, when the `execution_payload` envelope first arrived over libp2p and over mump2p, the same way it already measures beacon blocks. Both copies are measured, including the one that arrives second, so the two paths can be compared. Measuring the second libp2p copy runs in the background and does not delay forwarding.
* **Hoodi only (`optimum_ethereum_hoodi_v0_2`).** v2.0.4 (like v2.0.1 and v2.0.2) is for **Hoodi only** because Glamsterdam is live on Hoodi only. Operators upgrading from v2.0.1 or v2.0.2 on Hoodi only need to update the image tag to `getoptimum/gateway:v2.0.4`. Operators upgrading from v1.x on Hoodi must also update `gateway_cluster_id` (`OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`** (existing Hoodi API keys and enrolled credentials already authorize the new cluster — no new key or re-enrollment is required). Mainnet stays on **v1.3.6** (`optimum_ethereum_mainnet_v0_1`).

## Telemetry changes

### New metrics

These metrics are available on `/metrics` when `telemetry_enable` is `true`. Each is recorded at most once per slot.

| Metric | Type | Description |
| --- | --- | --- |
| `mump2p_gateway_execution_payload_arrival_mump2p_ms` | Histogram | Envelope arrival latency via mump2p relative to slot start (ms, buckets from 50 ms to 12 s) |
| `mump2p_gateway_execution_payload_arrival_libp2p_ms` | Histogram | Envelope arrival latency via libp2p relative to slot start (ms, buckets from 50 ms to 12 s) |
| `mump2p_gateway_execution_payload_first_seen_mump2p_total` | Counter | Slots where the envelope arrived first via mump2p |
| `mump2p_gateway_execution_payload_first_seen_libp2p_total` | Counter | Slots where the envelope arrived first via libp2p |

The gateway also reports these per-slot envelope timings to Optimum alongside the existing beacon block timings.

### Changes to existing metrics

* `mump2p_gateway_execution_payload_received_total` and `mump2p_gateway_execution_payload_size_bytes` no longer include stale envelopes.
* `mump2p_gateway_execution_payload_skipped_total` still counts only envelopes over the consensus gossip size budget. Stale envelopes are logged and are not counted here.

### Envelopes that cannot be decoded

If the gateway cannot read the slot from an envelope, it logs `failed to decode execution_payload envelope slot` at `ERROR` level and forwards the envelope as v2.0.2 did. That envelope is left out of the new arrival metrics.

## Unchanged from v2.0.2

There are no new or changed configuration settings. The v2.0.2 Gloas `execution_payload` topic bridging, v2.0.1 changes (mump2p v2 protocol, `/dev/shm` requirement on Kubernetes, `--shm-size=1g` on Docker, `allow_non_direct_cl_peers`, and mump2p v2 / SHM metrics), v1.3.6 networking options (`agent_mump2p_announce_ip`, `agent_mump2p_announce_port`, `agent_mump2p_not_dialable`), attestation forwarding cadence, v1.3.5 consensus behaviour (custody group count 4, far-future `earliest_available_slot` on `status/2`, ping sequence 1), `48123` loopback bind, plain-TCP listeners, join-key enrollment, and consumer block stream carry forward unchanged. CL flags do not change.

## Upgrade from an earlier release (Hoodi)

### Docker

1. **If upgrading from v1.x on Hoodi**, update `gateway_cluster_id` in `config/app_conf.yml` (or `OPT_GATEWAY_CLUSTER_ID`) from `optimum_ethereum_hoodi_v0_1` to **`optimum_ethereum_hoodi_v0_2`**. (Already set if upgrading from v2.0.1 or v2.0.2.)
2. `docker restart` alone keeps the old image — recreate the container with `getoptimum/gateway:v2.0.4` and `--shm-size=1g`. Keep your own `--network`, volumes, and credential env (for example `OPT_JOIN_KEY`). With `--network host`, `-p` does not apply: add `-e OPT_TELEMETRY_ADDR=127.0.0.1` instead.

```bash
export OPT_API_KEY=ogw_live_xxx   # unchanged if you use API keys
docker pull getoptimum/gateway:v2.0.4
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

### Kubernetes

* **Official Helm chart (`0.5.0+`):** `/dev/shm` is already mounted by default (`rlncServer.enabled: true`, `rlncServer.shmSizeLimit: 1Gi`). Update `image.digest` to v2.0.4 (and ensure `gateway.clusterId` is `optimum_ethereum_hoodi_v0_2`), then run `helm upgrade`.
* **Older Helm charts or custom manifests:** upgrade to chart `0.5.0+` or add a `Memory` `emptyDir` mounted at `/dev/shm` (`sizeLimit: 1Gi`) before deploying v2.0.4. See [Shared memory (`/dev/shm`)](05_kubernetes.md#shared-memory).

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
