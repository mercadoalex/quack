# Quack security

## The REST API

| Route | Access |
|---|---|
| `GET /health` | Open. Returns `ok`. Checks nothing external, so a Splunk outage never makes Kubernetes restart the agent. This is the path the DaemonSet probes use |
| `GET /decisions` | Needs a bearer token. Returns the last 10 scheduling decisions (pod names, cgroup ids, reasoning) |

Before, `/health` did not exist (the probes got 404) and `/decisions` was open to anyone who could reach the node.

`/decisions` is **closed by default**. With no credentials configured it answers `503` and the scheduler keeps running.

### Configure

```bash
TOKEN=$(python3 -c 'import secrets; print(secrets.token_hex(32))')
cat > tokens.json <<JSON
[{"id": "dashboard", "sha256": "$(printf %s "$TOKEN" | sha256sum | cut -d' ' -f1)"}]
JSON
# macOS: use `shasum -a 256` instead of `sha256sum`
kubectl -n quack-system create secret generic quack-api-tokens --from-file=tokens.json=./tokens.json
kubectl -n quack-system port-forward svc/quack-api 8080:8080 &
curl -H "Authorization: Bearer $TOKEN" http://127.0.0.1:8080/decisions
```

| Variable | Meaning |
|---|---|
| `API_TOKENS_FILE` | JSON file `[{"id", "sha256"}]`. Only the SHA-256 is stored |
| `API_TOKENS` | The same JSON inline |
| `API_AUTH=disabled` | Turns authentication off. The service **refuses to start** unless `API_LISTEN_ADDR` is a loopback address such as `127.0.0.1:8080` |
| `API_LISTEN_ADDR` | Default `:8080`. The default profile has no host network, so this is a pod port reached through the `quack-api` Service |

Failed attempts are logged without the token. The server sets read, write and idle timeouts and limits header size.

## The MCP server (`:8081`)

Authentication uses a Splunk session token (`Authorization: Splunk <token>`), checked against Splunk's REST API. `MCP_AUTH_REQUIRED`
defaults to `true`. Setting it to `false` is now accepted **only on a loopback address**. The service refuses to start otherwise.

## Privileges

Status labels: 🟢 verified here (static render and schema checks, `go test`), 🟡 reasoned from the code or kernel documentation but not run,
⚪ unknown or untested. **Nothing in this section about loading sched_ext has been run.** The development sandbox has no kernel 6.12.

### Default profile

The default manifests (`manifests/quack-service.yaml`, `manifests/scheduler-daemonset.yaml`, `k8s/scx-mus-daemonset.yaml`) no longer use
`privileged`, `hostPID` or `hostNetwork`.

| Setting | quack-service | scx-scheduler and scx-mus loaders | Status |
|---|---|---|---|
| `privileged`, `hostPID`, `hostNetwork` | not set | not set | 🟢 enforced by `scripts/check-manifests.sh` and `go test ./deploy/` |
| `capabilities` | drop `ALL`, add none | drop `ALL`, add `BPF`, `PERFMON`, `SYS_RESOURCE` | 🟢 present in the manifests. The loader list is 🟡 |
| `allowPrivilegeEscalation` | `false` | `false` | 🟢 |
| `seccompProfile` | `RuntimeDefault` | `RuntimeDefault` | 🟢 set. Whether it lets the loader call `bpf()` is ⚪ |
| `readOnlyRootFilesystem` | `true`, `emptyDir` on `/tmp` | `true`, `emptyDir` on `/tmp` | 🟢 set. Whether the loader works with it is ⚪ |
| User | `65532`, `runAsNonRoot` | root (`runAsUser: 0`) | 🟡 bpffs is root-owned |
| Service account token | mounted (client-go needs it) | not mounted | 🟢 |

The `quack-system` namespace carries `pod-security.kubernetes.io/enforce: privileged`, because hostPath volumes are rejected by the
baseline and restricted Pod Security profiles. The workloads still use the settings above.

### Opt-in privileged overlay

If the default profile fails on your node, apply the old profile explicitly. The overlays reference files outside their directory, so
kustomize needs `--load-restrictor=LoadRestrictionsNone`:

```bash
# quack-service + scx-scheduler (manifests/)
kubectl kustomize --load-restrictor=LoadRestrictionsNone deploy/privileged | kubectl apply -f -
# scx-mus loader (k8s/scx-mus-daemonset.yaml). Alternative to scx-scheduler, do not run both
kubectl kustomize --load-restrictor=LoadRestrictionsNone deploy/privileged-scx-mus | kubectl apply -f -
```

The overlays are separate because both loader manifests declare the `quack-system` namespace and kustomize rejects the duplicate.
🟢 Both overlays render and contain `privileged: true`, `hostPID: true` and `hostNetwork: true`. Users of
[docs/build-deploy-guide.md](build-deploy-guide.md) must use an overlay if the default profile fails.

### Required privileges per component

| Component | Needs | Why | Status |
|---|---|---|---|
| quack-service | No capabilities, no host namespaces | `main.go`, the collector and `updater/updater.go` make no `bpf()` call (the updater only logs the write), read no `/proc`, use client-go `InClusterConfig` and serve `:8080` and `:8081`. `quack-api` is a ClusterIP Service | 🟡 reasoned from the code, not run on a cluster |
| quack-service, later | `BPF` (and likely `PERFMON`), read-write bpffs | The future BPF map write at `/sys/fs/bpf/high_prio_cgroups`. The `/sys/fs/bpf` mount is kept for that | ⚪ unknown, the code does not exist yet |
| scx-mus loader | `BPF`, `PERFMON` | `scheduler/bpf/runner.c` loads struct_ops (sched_ext) and pins a map at `/sys/fs/bpf/high_prio_cgroups`. struct_ops is a tracing-class program | 🟡 hypothesis |
| scx-mus loader | `SYS_RESOURCE` | Only for the memlock rlimit on kernels older than 5.11 | 🟡 probably unnecessary on 6.12 |
| scx-mus loader | `SYS_ADMIN`, `DAC_OVERRIDE` | Possibly needed. Not requested in the default profile | ⚪ |
| scx-mus loader | root user | bpffs is root-owned | 🟡 |
| scx-mus loader | `hostPID`, `hostNetwork` | Not obviously needed | ⚪ |
| scx-mus loader | seccomp `RuntimeDefault` allows `bpf()` and `perf_event_open` | Depends on the container runtime version | ⚪ |

### Checklist for a kernel 6.12 node

Run this on a node with sched_ext and record the result in this section.

1. Apply the default profile (no overlay).
2. Check the loader pod is `Running`: `kubectl get pods -n quack-system -o wide`.
3. `cat /sys/kernel/sched_ext/state` should say `enabled`, and `cat /sys/kernel/sched_ext/root/ops` should name the scheduler.
4. Look for `EPERM` in the pod logs and in `dmesg`.
5. `bpftool prog` shows the struct_ops program, and `bpftool map show pinned /sys/fs/bpf/high_prio_cgroups` shows the pinned map.
6. If it fails, add capabilities one at a time and retest. Try `SYS_ADMIN`, then `DAC_OVERRIDE`.
7. Try `seccompProfile: Unconfined` on the loader.
8. Only then use the privileged overlay.
9. Confirm quack-service works without `hostNetwork` and the `/health` probe passes (`kubectl get pods`, `kubectl describe pod`).
10. Write down which step made it work, the kernel version, the container runtime and its version.

Result so far: ⚪ not run.

## Images

The manifests keep `:latest` and `imagePullPolicy: Always`, and carry a fixed ECR account id. Each image line has a comment about pinning by
digest. `scripts/check-manifests.sh` only **warns** about `:latest` and undigested images, since pinning needs a build pipeline that
publishes digests. No digest is invented in the repository. Once the pipeline exists, use `image@sha256:<digest>` and make the check fail.

The CI job `manifests` runs the check script with `kubectl` and `kubeconform` pinned by version and sha256.

## Outbound events (egress)

The neutral event emitter in `neutral/` is **off by default**. With `TITANOPS_EVENTS_MODE` unset or `disabled` there is no new
network egress. The modes are:

- `dryrun`: writes CloudEvents JSON lines to stderr or to `TITANOPS_EVENTS_FILE`. No network.
- `http`: posts to `TITANOPS_EVENTS_URL` (https, or http on loopback only) with `Authorization: Bearer` read from
  `TITANOPS_EVENTS_TOKEN_FILE` at send time. No token, no request. No redirects, no proxy, 5 s timeout, the token is never in
  logs or errors. Add the receiver to your egress allow list when you enable it.

Delivery limits: events wait in a queue of 64 and the oldest is not retried. `Close` waits at most 5 s for the queue, then
cancels the send in flight and drops the rest, so shutdown stays inside a normal termination grace period. The emitter runs
`events.Check` again at send time with the real clock, so an event that waited longer than the default max age (1 h) during an
outage is refused locally as `time_skew` and counted as failed. That is intended: stale events are not replayed.

All events carry `trust_level=unauthenticated` and pass `events.Check` (including the secret screen) before they leave. The
receiver and the channel authentication (F3.8) do not exist yet, so status is 🟡 built, not run end to end.

### Mutation checks for the neutral emitter

Each guard was removed temporarily and at least one test failed (edits reverted afterwards):

| Removed guard | Failing test |
| --- | --- |
| mapper skips `events.Check` | TestFinalizeRefusesSecretLikeKeys, TestSecretInFreeTextDropsEvent, TestSubjectSanitation |
| sanitizer disabled | TestSanitizerStripsControlCharacters, TestSecretInFreeTextDropsEvent |
| truncation removed | TestFinalizeClampsEvidenceLimits, TestTruncationAtUTF8Boundary |
| mapper allows trust internal | TestFinalizeRefusesNonUnauthenticatedTrust |
| emitter allows trust internal or skips `events.Check` | TestEmittersRefuseInvalidAndInternal |
| send without token | TestHTTPNoTokenNoRequest |
| redirects followed | TestHTTPRedirectNotFollowed |
| http allowed for non-loopback | TestURLPolicy |
| pod name not validated | TestSubjectSanitation |
| unknown mode falls back to Nop | TestUnknownModeFailsClosed |
| engine never calls publisher | TestEnginePublishesEachOutcome |
| drain deadline removed in `Close` | TestCloseIsBoundedByDrainDeadline |

## Not covered yet

- **Privileges.** The minimum set for the sched_ext loader is a hypothesis, see [Privileges](#privileges).
- **Images** are not pinned by digest, see [Images](#images).
- **MCP validation calls Splunk on every request**, with no cache, so a stream of bad tokens becomes a stream of Splunk calls.
- **TLS.** The API and MCP listen on plain HTTP.
- **Neutral events** are unauthenticated and no receiver exists yet, see [Outbound events](#outbound-events-egress).
- **BPF map writes.** `updater.go` still logs the write instead of calling `bpf()`. Decisions do not reach the scheduler yet.
- **Tests.** Before this change the repository had none. The API, configuration helper and MCP authentication now have tests. The decision
  engine, collector and updater do not.
