# Kubernetes (Helm)

Run the Optimum Gateway on Kubernetes with the official Helm chart. The gateway
sits beside your Ethereum consensus-layer (CL) client and bridges it into the
Optimum network.

**One Helm release = one gateway = one CL client.**

> **Running on bare metal or Docker instead?** See [Quick Start (Docker)](./01_quick_start.md).

## What you need from Optimum

Three things. Only the join key (or a legacy API key) is secret: keep it out of
any file you commit.

| | example |
|---|---|
| join key | `ojk_live_…` |
| cluster ID | `optimum_ethereum_hoodi_v0_2` |
| image digest | `sha256:943f6bd4df92…` |

The join key is one org-wide enrollment key for your whole fleet. You generate
it yourself in the Partner Console, with a cluster scope that includes your
cluster ID: see [Mint a join key](./07_gateway_self_enrollment.md#mint-a-join-key).
With chart 0.5.0 or later, run gateway v2.0.2 (see [Requirements](#requirements)).
**v2.0.2 is for Hoodi only** (Glamsterdam hard fork, adding `execution_payload`
bridging): set `gateway.clusterId` to `optimum_ethereum_hoodi_v0_2`.
**Mainnet operators should run [v1.3.6](../v1.3.6/05_kubernetes.md)**
(`optimum_ethereum_mainnet_v0_1`). v1.3.5 and earlier are unsupported.
Have a per-gateway API key (`ogw_live_…`) instead? See [Legacy API key](#legacy-api-key).
Ask Optimum for a **digest**, not a tag: a tag can be repointed, a digest cannot.

## Requirements

* **Kubernetes 1.25+**, **Helm 3.8+**
* Chart **0.5.0+** with gateway **v2.0.2** (Hoodi only). Chart 0.5.0+ mounts
  the `/dev/shm` `Memory` `emptyDir` required by v2.0.2 (`rlncServer.enabled: true`,
  `rlncServer.shmSizeLimit: 1Gi`) and binds telemetry (`48123`) to node loopback.
  v1.3.5 and earlier are unsupported.
* **Shared memory (`/dev/shm`):** v2.0.2 requires a `Memory` `emptyDir` volume
  mounted at `/dev/shm` (recommended `sizeLimit: 1Gi`). See
  [Shared memory (`/dev/shm`)](#shared-memory) below if you are on an
  older chart or custom Kubernetes manifests.
* For the default `hostNetwork` setup: a node with a **public IP**, inbound
  **TCP 33213** open from the internet, and a namespace permitting
  `hostNetwork` and `hostPort` (under Pod Security Admission, **`privileged`** —
  `baseline` blocks both). If you instead front the gateway with a dedicated TCP
  load balancer (`agent_mump2p_announce_ip`) or run outbound-only
  (`agent_mump2p_not_dialable`), see
  [Networking](#networking-why-hostnetwork-is-required) below
* The CL client able to reach the gateway on **TCP 33212** (usually in-cluster;
  no public firewall hole needed for this)
* A default StorageClass supporting `ReadWriteOnce` (two small volumes hold the
  gateway's identities)
* Outbound HTTPS to `bootstrap.getoptimum.io` and `auth.getoptimum.io`

Resource use: requests `150m` CPU / `2Gi` memory, limit `4Gi` memory.

## Shared memory

Gateway v2.0.2 runs an in-image helper (`rlnc-server`) that exchanges RLNC
coding buffers with the gateway over POSIX shared memory (`/dev/shm`, 20 lanes).
Without a memory-backed volume mounted at `/dev/shm`, the container crash-loops
at startup with:

```text
rlnc-server did not create a shared-memory lane
```

or:

```text
open /dev/shm/go_shm_rlnc_semaphore_mump2p-protocol_lane_0: no such file or directory
```

* **Official Helm chart (`0.5.0+`):** configured by default — leave
  `rlncServer.enabled: true` and `rlncServer.shmSizeLimit: 1Gi` enabled:

  ```yaml
  rlncServer:
    enabled: true
    shmSizeLimit: 1Gi
  ```

* **Older Helm charts or custom Kubernetes manifests:** upgrade to chart `0.5.0+`,
  or add a `Memory` `emptyDir` mounted at `/dev/shm` to your Pod spec (note that
  Kubernetes counts `Memory` `emptyDir` usage against the pod's memory limit, so
  keep the container memory limit at `4Gi` or higher):

  ```yaml
  spec:
    template:
      spec:
        containers:
          - name: optimum-gateway
            volumeMounts:
              - name: rlnc-shm
                mountPath: /dev/shm
        volumes:
          - name: rlnc-shm
            emptyDir:
              medium: Memory
              sizeLimit: 1Gi
  ```

## Networking: why `hostNetwork` is required

The gateway advertises the addresses it detects **in its own network namespace**
unless you set `agent_mump2p_announce_ip` (and `agent_mump2p_announce_port` when
the published port differs), or join outbound-only with
`agent_mump2p_not_dialable: true`. See
[Mesh address](02_configuration.md#mesh-address).

On a normal pod network, without either setting, it detects and advertises the
internal **pod IP**, registers as "reachable," and then silently receives **no
inbound mump2p peers**. A NodePort or LoadBalancer in front does not help until
the gateway is told to announce that external address.

The chart still defaults to `networking.hostNetwork: true` (the K8s equivalent of
Docker host-mode) and one gateway per node via anti-affinity, since it binds host
ports. That remains the default path when you do not set an announce address:
schedule the pod on a node with a public IP and open inbound **33213**.

The chart has no dedicated values for the mesh-address flags yet. Set them through
the existing escape hatches: `gateway.extraConfig` for `agent_mump2p_announce_ip`,
`agent_mump2p_announce_port`, and `agent_mump2p_not_dialable`, or `gateway.extraEnv`
for `OPT_AGENT_MUMP2P_ANNOUNCE_IP`, `OPT_AGENT_MUMP2P_ANNOUNCE_PORT`, and
`OPT_AGENT_MUMP2P_NOT_DIALABLE`:

* **Dedicated TCP LoadBalancer:** publish the mesh port with its own Service per
  gateway (the chart's headless Service also publishes the CL port `33212`, so do
  not switch that one to `LoadBalancer`). Forward only plain TCP to
  `agent_mump2p_port` (`33213`), set `externalTrafficPolicy: Local` so client
  source IPs are preserved (`Cluster` rewrites the source IP and caps inbound mesh
  peers at 8), and set `agent_mump2p_announce_ip` to the Service's external address
  (and `agent_mump2p_announce_port` when the published port differs).
* **Outbound-only:** when pods have no inbound mesh address, set
  `agent_mump2p_not_dialable: true` (do not combine it with the announce flags).
  The gateway dials out to dialable peers and requires outbound TCP egress plus
  outbound HTTPS.

Do not open **48123**: Optimum never connects to it, and with chart 0.5.0 or
later the gateway keeps it on the node's loopback.

## Install

```bash
export CHART=oci://registry-1.docker.io/getoptimum/optimum-gateway
export VER=$(helm show chart $CHART | awk '/^version:/{print $2}')

kubectl create namespace optimum
kubectl label namespace optimum pod-security.kubernetes.io/enforce=privileged

# the join key, out of band (never in your values file or shell history)
read -rs -p 'join key: ' JOIN_KEY && printf '%s' "$JOIN_KEY" | \
  kubectl -n optimum create secret generic optimum-gateway-join-key \
    --from-file=join-key=/dev/stdin; unset JOIN_KEY

helm show values $CHART --version $VER > my-values.yaml
# fill in the four values below

helm install gateway $CHART --version $VER -n optimum -f my-values.yaml
```

## The four values you must set

The chart refuses to install without these, rather than starting a gateway that
does nothing.

```yaml
image:
  digest: sha256:…                  # from Optimum

gateway:
  clusterId: optimum_…              # from Optimum
  directClPeers:
    - /dns4/<cl-service>.<ns>.svc.cluster.local/tcp/<p2p-port>/p2p/<peer-id>
    # CL outside the cluster: /ip4/<cl-host>/tcp/<p2p-port>/p2p/<peer-id>
  # gatewayId: <cluster>-<release>  # set if the release name repeats in your org

joinKey:
  existingSecret: optimum-gateway-join-key
```

`directClPeers` is an **allowlist** by default — the gateway closes any
connection from a peer not on it (unless `allow_non_direct_cl_peers: true` is
set via `gateway.extraConfig` or `OPT_ALLOW_NON_DIRECT_CL_PEERS=true` via
`gateway.extraEnv`). A wrong peer ID or port means it talks to nothing.

Get your client's peer ID:

```bash
curl -s localhost:5052/eth/v1/node/identity | jq -r .data.peer_id   # lighthouse, or nimbus with --rest
curl -s localhost:3500/eth/v1/node/identity | jq -r .data.peer_id   # prysm
curl -s localhost:5051/eth/v1/node/identity | jq -r .data.peer_id   # teku with --rest-api-enabled
curl -s localhost:9596/eth/v1/node/identity | jq -r .data.peer_id   # lodestar
```

Nimbus does not answer on `9596`, and its REST server is off until `--rest`. Teku's REST server is off until `--rest-api-enabled`. A refused curl is the beacon API.

Use the client's **P2P** port in the multiaddr — prysm `13000`, others `9000` —
not the HTTP port you just queried.

> `joinKey.existingSecret` is the one under the top-level `joinKey:` block.
> The legacy `apiKey:` block has its own `existingSecret`; set only one of them.

The enrollment label defaults to the release's full name
(`gateway-optimum-gateway` above, printed in the install notes). Set
`gateway.gatewayId` if that name repeats across your clusters or namespaces, or
matches the console label of a legacy API key still in use: enrolling under
that label revokes that API key or fails with `409`, depending on its type,
network and clusters. See
[Fleet enrollment](#fleet-enrollment-join-key).

## Point your CL client at the gateway

On Helm the order is the reverse of Docker. The chart rejects an empty `gateway.directClPeers`, so the CL peer ID has to exist before install. After the pod is ready, point the CL at the gateway. Flags are in [Connecting your CL client](08_cl_clients.md).

```bash
kubectl -n optimum port-forward deploy/gateway-optimum-gateway 48123:48123
curl -s localhost:48123/api/v1/self_info | jq -r '.peer_id, .libp2p.multiaddrs[]'
```

Build the multiaddr from the address the CL can route, and port `33212`:

```text
/ip4/<gateway-node-public-ip>/tcp/33212/p2p/<gateway-peer-id>
```

A pod address in `libp2p.multiaddrs` is not that address. The peer ID stays across restarts. The IP does not: if the pod moves to another node, update the multiaddr on the CL. Nimbus skips `--direct-peer` when its netkey is `random`. See [Nimbus](08_cl_clients.md#nimbus).

## Check it works

A `Running` pod proves nothing on its own — the gateway can start, register, and
peer with no one.

```bash
kubectl -n optimum port-forward deploy/gateway-optimum-gateway 48123:48123

curl -s localhost:48123/health | jq '{status, cl: .checks.cl_health.status, cl_peers: .checks.cl_peers.value, mump2p: .checks.mump2p_health.status, mump2p_peers: .checks.mump2p_peers.value}'
curl -s localhost:48123/api/v1/self_info | jq '{peer_id, multiaddrs: .libp2p.multiaddrs}'
```

Healthy looks like: `status: "healthy"`, `cl: "ok"`, `cl_peers: 1`, and
`mump2p_peers` in the tens. Expect this **within a couple of minutes** of the pod
going ready. On a `stream_only` deployment `cl` reads `skipped` and `cl_peers`
prints `null` (the check carries no value), while `status` is still `"healthy"`.

`libp2p.multiaddrs` is the CL listener on `33212`. A private or pod address
there does not say whether mesh peers can dial this gateway. Read the mesh
startup log and `mump2p_peers`. On the default `hostNetwork` setup the log line
is `mump2p advertised addresses`. With `agent_mump2p_announce_ip` it is
`using configured mump2p announce address`. With `agent_mump2p_not_dialable` it
is `mump2p outbound-only`. In each case `mump2p_peers` should be at least 1.

For the full meaning of each `/health` and `self_info` field, see
[Telemetry & Monitoring](./03_telemetry.md).

## Upgrade, rollback, uninstall

When Optimum sends a new image digest, put it in `image.digest` in your values
file (gateway v2.0.2 with chart 0.5.0 or later on **Hoodi**; ensure
`gateway.clusterId` is `optimum_ethereum_hoodi_v0_2` and
`rlncServer.enabled: true`), then:

```bash
helm upgrade  gateway $CHART --version $VER -n optimum -f my-values.yaml
helm history  gateway -n optimum
helm rollback gateway <REVISION> -n optimum
helm uninstall gateway -n optimum
```

The deployment strategy is `Recreate`, not `RollingUpdate` — two pods must never
hold the same identity volume. Expect a brief gap on every upgrade.

Uninstall **keeps** the identity volumes (unless `persistence.retainOnDelete` is
false), so reinstalling keeps the same peer IDs and the same enrolled
credential, and your CL client's configured multiaddr still matches. Reinstall
under the same release name and namespace with the volumes kept: new volumes
mean a new enrollment, and the old credential stays live until you revoke it. If
the label is unchanged (an explicit `gateway.gatewayId`, or the same release
full name), the new enrollment fails with `409` until you do. To discard the
volumes:

```bash
kubectl -n optimum delete pvc -l app.kubernetes.io/instance=gateway
```

That is permanent. The gateway returns as a new peer and you must update your CL
client. With a join key it also re-enrolls: revoke the old credential in the
console first, or the new enrollment fails with `409 label_conflict`.

## Fleet enrollment (join key)

With `joinKey`, the chart passes the key as `OPT_JOIN_KEY`. On first boot the
gateway generates its own keypair, enrolls it with Optimum, and writes
`enrollment.json` (plus a transient `enrollment.key` mid-enrollment) to the
mump2p identity volume. Later boots reuse it without spending another join-key
use. Keep the join-key Secret for the gateway's lifetime: the gateway only uses
its enrollment while `OPT_JOIN_KEY` is set, and the pod does not start without
the Secret. Needs chart 0.5.0 or later, and gateway v2.0.2 as in
[Requirements](#requirements). See
[Gateway Self-Enrollment](07_gateway_self_enrollment.md).

* **The identity volume must persist.** The chart refuses `joinKey` with
  `persistence.enabled: false`: on an `emptyDir` each new pod re-enrolls under
  the same label and fails with `409 label_conflict` while the old credential is
  live.
* **`gateway.gatewayId` is the enrollment label.** It defaults to the release
  full name, which stays the same across rollouts, and is read only at first
  enrollment. It must be unique among your org's live credentials, so set it per
  gateway when release names repeat across clusters (for example
  `<cluster>-<release>`). At most 63 letters, digits, `.`, `_` or `-`, starting
  with a letter or digit; quote numeric labels. `dev-gateway` is refused.
* Exactly one of `joinKey` and `apiKey`; the gateway and the chart both refuse
  both. `joinKey` also needs `gateway.auth.enabled` (the default).

### Legacy API key

A per-gateway API key (`ogw_live_…`, see
[Generate your API key](./01_quick_start.md#generate-your-api-key)) still works:
create the Secret with key `api-key` and set `apiKey.existingSecret` instead of
`joinKey`. `gateway.gatewayId` is ignored there; the key carries the identity.

To move an installed gateway to a join key, create the join-key Secret, make
sure `image.digest` is gateway v2.0.2, then swap `apiKey` for `joinKey`
in your values and `helm upgrade` to chart 0.5.0 or later. The gateway keeps its
peer ID but enrolls as a new credential. If the old API key carries the same
label in the console, Optimum either revokes it at enrollment (same type and
network, and clusters that overlap or are unscoped; rolling back to `apiKey`
then fails with `401`) or refuses the enrollment with `409 label_conflict` (set
a different `gateway.gatewayId`). With a different label, revoke the old API key
yourself once the gateway is up.

## Optional

**Send telemetry to Optimum** — lets us help you debug. Authenticated with a
token derived from your credential, so it needs no extra push credentials:

```yaml
gateway:
  remotePush:
    enabled: true
```

**Scrape it yourself.** With chart 0.5.0 or later, telemetry (`/health`,
`/metrics`, `/api/v1/self_info`) binds the node's loopback
(`gateway.telemetryAddr: 127.0.0.1`), so it is not reachable from other hosts
and `kubectl port-forward deploy/...` is the way in. A PodMonitor cannot scrape
loopback: use remote push above, or, if you run the Prometheus Operator, set
`gateway.telemetryAddr: 0.0.0.0` (a single node IP would not bind on other
nodes), firewall `48123` on every node so only Prometheus reaches it, and
enable:

```yaml
podMonitor:
  enabled: true
```

Metrics are on `:48123/metrics`. Keep `gateway.logLevel: info`; `debug` is very
noisy. Propagation (forwarding Optimum messages into the CL network) is managed
by Optimum centrally — you do not need to configure it.

**Consumer block stream** is off by default. Enable it in gateway config if you
need a local WebSocket/gRPC feed of decoded blocks; listeners bind loopback.
See [Consumer Block Stream](06_block_stream.md).

## When it doesn't work

Kubernetes-specific symptoms below. For gateway behaviour that isn't K8s-specific
(CL peering, PeerDAS, identity, log noise), see
[Troubleshooting](./04_troubleshoot.md).

| Symptom | Cause |
|---|---|
| `helm install` fails naming a value | That value is required — the message says which |
| `helm install` says deployed but there are no pods | Pod Security is rejecting them. `kubectl -n optimum describe rs -l app.kubernetes.io/instance=gateway` — if it mentions `violates PodSecurity`, the namespace needs `privileged` |
| `CrashLoopBackOff` with `rlnc-server did not create a shared-memory lane` or `open /dev/shm/go_shm_rlnc_semaphore_…: no such file or directory` | Missing or undersized `/dev/shm` mount. Ensure `rlncServer.enabled: true` and `rlncServer.shmSizeLimit: 1Gi` in chart 0.5.0+, or mount a `Memory` `emptyDir` (`sizeLimit: 1Gi`) at `/dev/shm` in custom manifests (see [Shared memory (`/dev/shm`)](#shared-memory)) |
| `CrashLoopBackOff` immediately (API key) | Usually a rejected API key: `kubectl logs` will show `api key not recognized (401)` |
| Logs show `enroll gateway` and `401` | The join key is unknown, expired, exhausted, or revoked, or the node clock is off. Check its badge under **Enrollment keys** in the console |
| Logs show `409` `label_conflict`, another gateway uses the label | A second live gateway (or a legacy API key Optimum did not revoke at enrollment) has the same `gateway.gatewayId` (or release full name). Give this one a unique `gateway.gatewayId`; do not revoke the other credential |
| Logs show `409` `label_conflict`, this gateway lost its volume | Its own earlier enrollment is still live. Revoke it under **Manage Gateways** → **Gateway** (find it by the label); the pod enrolls on its next restart, spending a join-key use, so the key in the Secret must still be valid |
| Logs show `409` `gateway_key_limit` | Your org is at its live-credential cap. Revoke unused credentials |
| Join-key pod crash-loops with `initial JWT mint failed` and `api key not recognized (401)` | The node clock is off (sync NTP first), or the enrolled credential was revoked. Only once the console shows it revoked: set `replicaCount: 0`, delete `enrollment.json` from the root of the `<release full name>-mump2p-identity` PVC (or your `persistence.mump2p.existingClaim`) with a one-off pod that mounts it, then restore `replicaCount: 1` to re-enroll with the same peer ID. That spends a join-key use, so the key in the Secret must still be valid |
| `cl_peers: 0` | `directClPeers` wrong, **or** your CL client was never pointed at the gateway (see above) |
| `mump2p_peers: 0` after a few minutes | Inbound **33213** is not reachable from the internet (or `agent_mump2p_announce_ip`/`port` does not match the TCP LoadBalancer, or outbound TCP egress is blocked in `agent_mump2p_not_dialable` mode) |
| `mump2p_peers` stays capped around 8 behind a LoadBalancer Service | `externalTrafficPolicy: Cluster` rewrites the client source IP (mesh caps at 8 connections per source IPv4 or IPv6 `/56`). Set `externalTrafficPolicy: Local` |
| `mump2p_peers: 0` after a join-key enrollment, port open | The join key's cluster scope does not include `gateway.clusterId`. The enrolled credential keeps that scope: put a correctly scoped join key in the Secret, revoke the credential, and remove `enrollment.json` as above |
| `libp2p.multiaddrs` shows only private IPs | That field is the CL listener (`33212`), not the mesh address. Mesh reachability is the startup log (`mump2p advertised addresses`, `using configured mump2p announce address`, or `mump2p outbound-only`) and `mump2p_peers` |
| Pod stuck `Pending` | No node with capacity; the chart also keeps one gateway per node |

## Getting help

Send us this — it answers most of the first round of questions:

```bash
helm get values gateway -n optimum      # safe unless you set a .value key
kubectl -n optimum get pods,pvc
kubectl -n optimum logs -l app.kubernetes.io/instance=gateway --tail=100
# with the port-forward from "Check it works" running
curl -s localhost:48123/health
curl -s localhost:48123/api/v1/self_info
```

`helm get values` is safe to share: with `existingSecret` or `externalSecret`
(under `joinKey` or `apiKey`) the key is only ever a reference, never a value in
the release. Do not share it if you set `joinKey.value` or `apiKey.value`. Every
setting is documented inline in `helm show values`.
