# v1.3.7 (unreleased)

> **Upcoming release, not yet published.** This page is a draft. The current release is [v1.3.6](../v1.3.6/release_notes.md).

## Highlights

* **Internal apps can push blocks over gRPC.** Set `stream_publish_enable: true` (`OPT_STREAM_PUBLISH_ENABLE`); it is off by default and WebSocket stays read-only. The token needs the `stream:publish` grant for the gateway's chain. See [Push blocks](06_block_stream.md#push-blocks-grpc-only).
* **BREAKING: `stream_reauth_mode` (`OPT_STREAM_REAUTH_MODE`) is removed.** Any failed re-auth or token refresh now ends the stream (gRPC `Unauthenticated`, WebSocket `1008`). An old config that still sets it loads and the key is ignored. Make sure consumers refresh their token in-band.
* **Self-echoes no longer feed `mump2p_health`.** A gateway's echo of its own mump2p publish no longer keeps `mump2p_health` green. A gateway with no traffic from other peers now reports `mump2p_health` as not ok.

## Upgrade from an earlier release

`docker restart` alone keeps the old image. Recreate the container. The command below is the quick-start layout; keep your own `--network`, volumes and credential env (for example `OPT_JOIN_KEY`), and change only the image tag. With `--network host`, `-p` does not apply: add `-e OPT_TELEMETRY_ADDR=127.0.0.1` instead.

```bash
export OPT_API_KEY=ogw_live_xxx   # unchanged if you use API keys
docker pull getoptimum/gateway:v1.3.7
docker rm -f optimum-gateway
docker run --name optimum-gateway --rm \
  -p 33212:33212/tcp \
  -p 33213:33213/tcp \
  -p 127.0.0.1:48123:48123/tcp \
  -e OPT_API_KEY=$OPT_API_KEY \
  -v $(pwd)/config:/app/config \
  -v $(pwd)/data/libp2p:/tmp/libp2p \
  -v $(pwd)/data/mump2p:/tmp/mump2p \
  getoptimum/gateway:v1.3.7 \
  -config=/app/config/app_conf.yml
```

Confirm health and mesh:

```bash
curl -s http://localhost:48123/health | jq '.status, .checks'
curl -s http://localhost:48123/api/v1/self_info | jq '.mump2p.total_peers, .chain'
```

No firewall or CL peering changes are required.

## Version Status

| Version     | Status                              |
| ----------- | ----------------------------------- |
| v1.3.7      | UNRELEASED (draft)                  |
| v1.3.6      | **CURRENT**                         |
| v1.3.5      | supported                           |
| v1.3.4      | supported / upgrade recommended     |
| v1.3.3      | DEPRECATED / unsupported            |
| v1.3.2      | DEPRECATED / unsupported            |
| v1.3.1      | DEPRECATED / unsupported            |
| v1.3.0      | DEPRECATED / unsupported            |
| v1.2.0      | DEPRECATED / unsupported            |
| v1.1.1      | DEPRECATED / unsupported            |
| v1.0.2      | DEPRECATED / unsupported            |
| v0.0.1-rc12 | REMOVED / unsupported               |
| v0.0.1-rc11 | REMOVED / unsupported               |
