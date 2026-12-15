# Optimum Gateway Metrics

When `telemetry_enable: true`, metrics are exposed at `http://localhost:48123/metrics`.

All gateway metrics carry these global labels: `gateway_id`, `gateway_cluster_id`, and `org_id`. Gateways also inherit the metadata labels set on your API key (for example `gateway_label`, and any Region / Consensus Client / Hosting Provider details you selected when generating the key).

> **Metric prefixes:**
>
> * `mump2p_gateway_*` — gateway-level health, peering, message, block, attestation, and auth metrics
> * `mump2p_rlnc_*`, `mump2p_chunks_*`, `mump2p_node_up_info`, `mump2p_config_info`, `mump2p_peers_connected` — mump2p v2 protocol metrics
> * `mump2p_shm_*` — local `rlnc-server` shared-memory lane metrics
> * `mump2p_stream_*` — consumer block-stream metrics (when `stream_enable: true`)
>
> (Earlier releases used the `optp2p_gateway_optimum_gateway_` prefix — update any saved dashboards or queries.)

## Build & Identity

| Metric                                  | Type  | Labels                                      | Description                                                     |
| --------------------------------------- | ----- | ------------------------------------------- | --------------------------------------------------------------- |
| `mump2p_gateway_app_build_info`         | Gauge | version, commit, go, public_ip, paired_with | Build and identity info (value always 1)                        |
| `mump2p_gateway_known_validators_total` | Gauge | —                                           | Number of validator indices synced from the API key / bootstrap |

## Health

| Metric                                | Type  | Description                                                         |
| ------------------------------------- | ----- | ------------------------------------------------------------------- |
| `mump2p_gateway_cl_health_status`     | Gauge | CL health: 1 = healthy (CL path activity in last 30s), 0 = degraded |
| `mump2p_gateway_mump2p_health_status` | Gauge | mump2p health: 1 = healthy (mesh traffic in last 30s), 0 = degraded |
| `mump2p_gateway_propagation_state`    | Gauge | Propagation to CL: 1 = propagating, 0 = disabled (dynamic config)    |

## Peers

| Metric                                               | Type    | Labels              | Description                                           |
| ---------------------------------------------------- | ------- | ------------------- | ----------------------------------------------------- |
| `mump2p_gateway_cl_peers`                            | Gauge   | —                   | CL peers connected to the gateway                     |
| `mump2p_gateway_mump2p_peers`                        | Gauge   | —                   | mump2p peers connected to the gateway                 |
| `mump2p_gateway_cl_peers_per_topic`                  | Gauge   | topic               | CL peers connected per topic                          |
| `mump2p_gateway_mump2p_peers_per_topic`              | Gauge   | topic               | mump2p peers connected per topic                      |
| `mump2p_gateway_cl_mesh_peer`                        | Gauge   | topic, peer_id      | CL peers in the GossipSub mesh per topic (1 per peer) |
| `mump2p_gateway_mump2p_mesh_peer`                    | Gauge   | topic, peer_id      | mump2p peers in the mesh per topic (1 per peer)       |
| `mump2p_gateway_cl_peer_connected_total`             | Counter | —                   | Cumulative CL peer connections established            |
| `mump2p_gateway_cl_peer_disconnected_total`          | Counter | —                   | Cumulative CL peer disconnections                     |
| `mump2p_gateway_cl_peer_disconnected_by_client_total`| Counter | peer_client         | CL peer disconnections by client                      |
| `mump2p_gateway_cl_peer_goodbye_total`               | Counter | peer_client, reason | Goodbye messages received from CL peers               |
| `mump2p_gateway_mump2p_peer_connected_total`         | Counter | —                   | Cumulative mump2p peer connections established        |
| `mump2p_gateway_mump2p_peer_disconnected_total`      | Counter | —                   | Cumulative mump2p peer disconnections                 |
| `mump2p_p2p_active_topics`                           | Gauge   | —                   | Number of active mump2p topics subscribed to          |
| `mump2p_conn_total_connections`                      | Gauge   | direction           | Active mump2p libp2p connections (inbound\|outbound)  |
| `mump2p_bandwidth_total_bytes`                       | Counter | direction           | Total mump2p libp2p traffic in bytes                  |
| `mump2p_bandwidth_traffic_bytes_total`               | Counter | direction, protocol | mump2p libp2p traffic per protocol in bytes           |
| `mump2p_bandwidth_messages_total`                    | Counter | direction, protocol | mump2p libp2p messages per protocol                   |

`peer_client` is the first segment of the peer's agent string, lowercased: `lighthouse`, `prysm`, `teku`, `nimbus`, `lodestar`, `grandine`, `erigon`, or `hermes`. Any other identified agent is `other`. A peer with no agent string is `unknown`. `reason` is the goodbye code as a decimal number. A code the gateway does not recognize is `other`. The CL connect, disconnect, and goodbye counters count peers the allowlist kept. A peer the allowlist rejects is closed and is not counted.

## Messages

| Metric                                                     | Type      | Labels                    | Description                                                              |
| ---------------------------------------------------------- | --------- | ------------------------- | ------------------------------------------------------------------------ |
| `mump2p_gateway_libp2p_messages_from_upstream_total`       | Counter   | —                         | libp2p beacon blocks received from CL peers                              |
| `mump2p_gateway_mump2p_messages_from_upstream_total`       | Counter   | —                         | mump2p messages received from upstream peers                             |
| `mump2p_gateway_mump2p_messages_from_origin_total`         | Counter   | —                         | mump2p messages received from origin gateways                            |
| `mump2p_gateway_mump2p_published_messages_per_topic_total` | Counter   | topic                     | Messages published to mump2p per topic                                   |
| `mump2p_gateway_libp2p_gossipsub_rpc_messages_total`       | Counter   | topic, peer_id, direction | CL libp2p GossipSub RPC messages (direction: recv\|send)                 |
| `mump2p_gateway_bad_messages_to_cl_total`                  | Counter   | direction                 | Bad/undeliverable messages (direction: cl\|mum)                          |
| `mump2p_gateway_beacon_block_size_bytes`                   | Histogram | —                         | Size of received beacon block messages in bytes                          |
| `mump2p_gateway_execution_payload_received_total`          | Counter   | direction                 | First accepted Gloas `execution_payload` envelopes per side (`cl`\|`mump2p`) |
| `mump2p_gateway_execution_payload_skipped_total`           | Counter   | direction                 | `execution_payload` envelopes not published because they exceed the consensus budget (`cl`\|`mump2p`) |
| `mump2p_gateway_execution_payload_size_bytes`              | Histogram | —                         | Size of received `execution_payload` envelopes in bytes (64 B – 16 MiB)  |
| `mump2p_gateway_processing_time_nanoseconds`               | Histogram | process                   | Per-message processing duration (process: cl_processing\|opt_processing) |
| `mump2p_gateway_rlnc_execution_duration_seconds`           | Histogram | function                  | Execution duration of RLNC coding operations (`OPERATION_TYPE_*`)        |

## Block Arrival & First-Seen

| Metric                                                 | Type      | Labels | Description                                                                                 |
| ------------------------------------------------------ | --------- | ------ | ------------------------------------------------------------------------------------------- |
| `mump2p_gateway_block_arrival_mump2p_ms`               | Histogram | —      | Block arrival latency via mump2p relative to slot start (ms)                                |
| `mump2p_gateway_block_arrival_libp2p_ms`               | Histogram | —      | Block arrival latency via libp2p relative to slot start (ms)                                |
| `mump2p_gateway_blocks_first_seen_mump2p_total`        | Counter   | —      | Blocks where mump2p delivered strictly before libp2p                                        |
| `mump2p_gateway_blocks_first_seen_libp2p_total`        | Counter   | —      | Blocks where libp2p delivered before or equal to mump2p                                     |
| `mump2p_gateway_last_block_received_timestamp`         | Gauge     | —      | Unix timestamp of the last beacon block received from any source                            |
| `mump2p_bootstrap_block_latency_export_total`          | Counter   | result | Block-latency telemetry export outcomes to the bootstrap service                            |
| `mump2p_bootstrap_block_latency_export_transient_total`| Counter   | code   | Retryable block-latency export failures by HTTP status (`0` = transport failure)            |

## Attestations

| Metric                                              | Type      | Labels | Description                                                                           |
| --------------------------------------------------- | --------- | ------ | ------------------------------------------------------------------------------------- |
| `mump2p_gateway_attestation_evaluated_total`        | Counter   | —      | Attestations evaluated by the router (forwarded + dropped)                            |
| `mump2p_gateway_attestation_forwarded_mump2p_total` | Counter   | —      | Attestations forwarded to mump2p after the router filter                              |
| `mump2p_gateway_attestation_forwarded_cl_total`     | Counter   | —      | Attestations forwarded to CL after the router filter                                  |
| `mump2p_gateway_attestation_dropped_total`          | Counter   | reason | Attestations dropped by the router, by reason                                         |
| `mump2p_gateway_attestation_subnet_messages_total`  | Counter   | subnet | Attestation messages received from CL per subnet index                                |
| `mump2p_gateway_attestation_inclusion_delay_slots`  | Histogram | —      | Slot distance between attestation `data.slot` and the wall-clock slot at receive time |
| `mump2p_gateway_attestation_propagation_latency_ms` | Histogram | —      | End-to-end latency from sender gateway emit to receiver gateway decode (ms)           |

### Attestation Packing

| Metric                                             | Type      | Description                                                        |
| -------------------------------------------------- | --------- | ------------------------------------------------------------------ |
| `mump2p_gateway_attestation_pack_total`            | Counter   | Attestation messages successfully packed                           |
| `mump2p_gateway_attestation_pack_errors_total`     | Counter   | Attestation messages that failed packing                           |
| `mump2p_gateway_attestation_pack_items`            | Histogram | Attestation items per packed blob                                  |
| `mump2p_gateway_attestation_pack_size_bytes`       | Histogram | Size of emitted packed attestation blobs (bytes)                   |
| `mump2p_gateway_attestation_pack_latency_ms`       | Histogram | Time to encode and emit one attestation pack cycle (ms)            |
| `mump2p_gateway_attestation_pack_unique_data_keys` | Histogram | Unique AttestationData hashes per pack cycle (dedup effectiveness) |

## Aggregation

| Metric                                                | Type      | Labels    | Description                                       |
| ----------------------------------------------------- | --------- | --------- | ------------------------------------------------- |
| `mump2p_gateway_aggregation_messages_total`           | Counter   | direction | Messages seen by the aggregation topic            |
| `mump2p_gateway_aggregation_message_size_bytes`       | Histogram | direction | Message sizes across aggregation (in/out/expand)  |
| `mump2p_gateway_aggregation_included_total`           | Counter   | —         | Messages included in emitted aggregated protobufs |
| `mump2p_gateway_aggregation_included_per_topic_total` | Counter   | topic     | Messages included in emitted protobufs per topic  |

## Authentication (API key / join key / JWT)

| Metric                                              | Type    | Labels | Description                                                                                                                                                              |
| --------------------------------------------------- | ------- | ------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `mump2p_gateway_auth_enrollment_total`              | Counter | result | Join-key enrollment at startup (result: `success` = new enroll persisted, `reused` = loaded existing credential). Repeated `success` across restarts means the credential directory is not persisting |
| `mump2p_gateway_auth_token_mint_total`              | Counter | result | JWT mint outcomes (result: success, unknown_key, revoked, suspended, forbidden, bad_status, network_error, empty_token, verify_failed, assertion_failed)                 |
| `mump2p_gateway_auth_token_expires_at_seconds`      | Gauge   | —      | Unix timestamp at which the current JWT expires (0 if never minted)                                                                                                      |
| `mump2p_gateway_p2p_handshake_cluster_claim_total`  | Counter | result | Cluster-binding check outcome at the mump2p handshake (`authorized`\|`rejected`)                                                                                         |

## mump2p v2 Protocol & RLNC

In addition to the gateway's global labels, these mump2p v2 protocol metrics carry protocol identity labels: `node_id`, `local_peer_id`, `protocol_version` (`v2`), and `cluster_id`.

### Protocol Identity & Configuration

| Metric                  | Type  | Labels                                                                 | Description                                                                        |
| ----------------------- | ----- | ---------------------------------------------------------------------- | ---------------------------------------------------------------------------------- |
| `mump2p_node_up_info`   | Gauge | *(identity labels)*                                                    | Always 1; exposes mump2p node identity and `protocol_version` as labels            |
| `mump2p_config_info`    | Gauge | `k`, `max_shard_size`, `redundancy_fraction`, `mesh_d`, `mesh_dlo`, `mesh_dhi`, `heartbeat_ms`, `shm_lanes`, `relay_credit_multiplier`, `disable_recoding`, ... | Always 1; exposes active mump2p runtime mesh, coding, and SHM knobs as labels |
| `mump2p_peers_connected`| Gauge | —                                                                      | Connected peers observed by the mump2p protocol layer                              |

### RLNC Decoding, Symbols & Partial-Message Control

| Metric                                               | Type      | Labels                            | Description                                                                                  |
| ---------------------------------------------------- | --------- | --------------------------------- | -------------------------------------------------------------------------------------------- |
| `mump2p_chunks_published_total`                      | Counter   | topic                             | RLNC chunks produced by successful local message encodings                                   |
| `mump2p_rlnc_messages_decoded_total`                 | Counter   | topic                             | Logical messages decoded and delivered by RLNC                                               |
| `mump2p_rlnc_symbols_helpful_total`                  | Counter   | topic                             | RLNC symbols classified as helpful/new                                                       |
| `mump2p_rlnc_symbols_redundant_total`                | Counter   | topic                             | RLNC symbols classified as redundant                                                         |
| `mump2p_rlnc_symbols_inconsistent_total`             | Counter   | topic                             | RLNC symbols classified as inconsistent                                                      |
| `mump2p_rlnc_symbols_unnecessary_total`              | Counter   | topic                             | RLNC symbols received after the message was already decoded                                  |
| `mump2p_rlnc_symbols_received_from_peer_total`       | Counter   | topic, peer_id, origin, validity  | Symbols received per upstream peer by sender mode (`eager`\|`repair`\|`credit_relay`) and validity (`helpful`\|`redundant`\|`inconsistent`\|`unnecessary`) |
| `mump2p_rlnc_symbols_generated_total`                | Counter   | topic, kind, purpose              | Locally generated symbols (`kind`: `source`\|`recoded`, `purpose`: `eager`\|`relay`\|`repair`) |
| `mump2p_rlnc_symbols_selected_total`                 | Counter   | topic, kind, purpose              | Generated symbols that passed per-peer innovation checks and were scheduled for send         |
| `mump2p_rlnc_recode_seconds`                         | Histogram | topic, purpose, outcome           | Duration of one engine recode batch, including lock and SHM admission waits                  |
| `mump2p_rlnc_relay_credits_total`                    | Counter   | topic, outcome                    | Relay credit ledger transitions (`assigned`\|`withdrawn`\|`refunded`, etc.)                  |
| `mump2p_rlnc_partial_stage_latency_seconds`          | Histogram | topic, stage                      | Local latency breakdown across partial-message RLNC stages                                   |
| `mump2p_rlnc_partial_control_total`                  | Counter   | topic, kind, outcome              | Basis-advertisement and targeted-repair control transitions                                  |
| `mump2p_rlnc_partial_rejected_total`                 | Counter   | topic, reason                     | Partial-message RPCs dropped before processing (e.g. incompatible protocol version)          |
| `mump2p_rlnc_partial_control_queue_depth`            | Gauge     | —                                 | Current number of queued RLNC control publications                                           |
| `mump2p_rlnc_partial_control_queue_capacity`         | Gauge     | —                                 | Configured capacity of the RLNC control publication queue                                    |
| `mump2p_rlnc_partial_recode_queue_depth`             | Gauge     | —                                 | Current number of queued RLNC recodes (relay and repair combined)                            |
| `mump2p_rlnc_partial_groups_active`                  | Gauge     | —                                 | Partial-message groups currently retained by this node                                       |
| `mump2p_rlnc_partial_rpcs_after_delivery_total`      | Counter   | topic                             | Inbound partial RPCs ignored because their group was already delivered                       |
| `mump2p_rlnc_partial_bytes_after_delivery_total`     | Counter   | topic, component                  | Payload bytes in post-delivery partial RPCs (`component`: `symbols`\|`metadata`)             |
| `mump2p_mump2p_shards_total`                         | Counter   | —                                 | Total helpful RLNC shards observed by the gateway tracer                                     |
| `mump2p_mump2p_shards_duplicate_total`               | Counter   | —                                 | Duplicate/redundant RLNC shards observed by the gateway tracer                               |
| `mump2p_mump2p_shards_unnecessary_total`             | Counter   | —                                 | Unnecessary RLNC shards observed by the gateway tracer                                       |
| `mump2p_mump2p_shards_unhelpful_total`               | Counter   | —                                 | Inconsistent/unhelpful RLNC shards observed by the gateway tracer                            |

## RLNC Shared Memory (`mump2p_shm_*`)

v2.0.2 delegates RLNC coding to the in-image `rlnc-server` over POSIX shared memory (`/dev/shm`, 20 lanes). Lane saturation or `/dev/shm` contention surfaces in these series first:

| Metric                             | Type      | Labels             | Description                                                                                            |
| ---------------------------------- | --------- | ------------------ | ------------------------------------------------------------------------------------------------------ |
| `mump2p_shm_lanes_in_use`          | Gauge     | —                  | Shared-memory lanes currently held by an RLNC operation (divide by `mump2p_shm_lanes_capacity` for utilization) |
| `mump2p_shm_lanes_capacity`        | Gauge     | —                  | Configured RLNC shared-memory lanes on this node (`20` by default)                                     |
| `mump2p_shm_admission_wait_seconds`| Histogram | operation          | Time an RLNC operation waited for a free SHM lane before work began                                    |
| `mump2p_shm_op_seconds`            | Histogram | operation, outcome | End-to-end duration of one SHM RLNC operation, admission wait included                                 |
| `mump2p_shm_op_phase_seconds`      | Histogram | operation, phase   | Duration of each phase of an admitted SHM operation, excluding admission wait                          |
| `mump2p_shm_op_failures_total`     | Counter   | operation, phase   | Failed SHM RLNC operations by the phase they failed in                                                 |

## Consumer Block Stream

These series appear when `stream_enable: true`. They use the `mump2p_stream_` prefix (not `mump2p_gateway_`). See [Consumer Block Stream](06_block_stream.md) for enablement, tokens, and connecting.

| Metric                                            | Type    | Description                                                                                   |
| ------------------------------------------------- | ------- | --------------------------------------------------------------------------------------------- |
| `mump2p_stream_connections`                       | Gauge   | Currently open consumer connections                                                           |
| `mump2p_stream_events_sent_total`                 | Counter | Events written to consumers                                                                   |
| `mump2p_stream_events_dropped_total`              | Counter | Events dropped on buffer overflow (lag)                                                       |
| `mump2p_stream_auth_failures_total`               | Counter | Tokens rejected, at connect or on an in-band refresh                                          |
| `mump2p_stream_heartbeats_sent_total`             | Counter | Liveness frames written to a consumer connection                                              |
| `mump2p_stream_reauth_failures_total`             | Counter | Re-verifications that failed; the only signal in `observe` mode                               |
| `mump2p_stream_oldest_connection_started_seconds` | Gauge   | Unix start time of the longest-running connection, `0` when none. Query as `time() - <this>`  |

## mump2p Trace (debug)

These are populated only when the corresponding trace flags are enabled (`OPT_TRACE_MESH`, `OPT_TRACE_RPC`, `OPT_TRACE_SHARD`). All labels are bounded — per-peer and per-message identifiers are deliberately not used.

| Metric                                              | Type    | Labels        | Description                                                            |
| --------------------------------------------------- | ------- | ------------- | ---------------------------------------------------------------------- |
| `mump2p_gateway_mump2p_trace_messages_total`        | Counter | event, topic  | Message-lifecycle events (publish\|deliver\|duplicate\|reject)         |
| `mump2p_gateway_mump2p_trace_message_rejects_total` | Counter | topic, reason | Rejected messages by validation reason                                 |
| `mump2p_gateway_mump2p_trace_shards_total`          | Counter | kind          | RLNC shard events (new\|duplicate\|unhelpful\|unnecessary)             |
| `mump2p_gateway_mump2p_trace_shard_bytes_total`     | Counter | kind          | RLNC shard coefficient bytes by kind                                   |
| `mump2p_gateway_mump2p_trace_rpc_total`             | Counter | direction     | RPC events (recv\|send\|drop)                                          |
| `mump2p_gateway_mump2p_trace_rpc_bytes_total`       | Counter | direction     | RPC bytes moved (recv\|send)                                           |
| `mump2p_gateway_mump2p_trace_mesh_total`            | Counter | event, topic  | Mesh-topology churn (add_peer\|remove_peer\|join\|leave\|graft\|prune) |

## Process Metrics

Standard Go and process metrics (`go_*`, `process_*`) are exposed for resource monitoring.

## Quick Checks

```sh
curl -s http://localhost:48123/metrics | grep mump2p_gateway
```

With a CL connected: `mump2p_gateway_cl_peers` ≥ 1, `mump2p_gateway_mump2p_peers` ≥ 1, and `/health` reports `subscribed_topics` = 66 on Hoodi Glamsterdam (1 `beacon_block` + 1 `execution_payload` + 64 attestation subnets; 65 pre-Glamsterdam).

Check mump2p v2 protocol and shared-memory lane health:

```sh
curl -s http://localhost:48123/metrics | grep -E '^(mump2p_node_up_info|mump2p_rlnc_messages_decoded_total|mump2p_shm_lanes_)'
```

With the consumer stream enabled (`stream_enable: true`):

```sh
curl -s http://localhost:48123/metrics | grep mump2p_stream_
```
