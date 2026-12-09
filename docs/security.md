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
curl -H "Authorization: Bearer $TOKEN" http://<node>:8080/decisions
```

| Variable | Meaning |
|---|---|
| `API_TOKENS_FILE` | JSON file `[{"id", "sha256"}]`. Only the SHA-256 is stored |
| `API_TOKENS` | The same JSON inline |
| `API_AUTH=disabled` | Turns authentication off. The service **refuses to start** unless `API_LISTEN_ADDR` is a loopback address such as `127.0.0.1:8080` |
| `API_LISTEN_ADDR` | Default `:8080`. The DaemonSet uses the host network, so this is a port on the node |

Failed attempts are logged without the token. The server sets read, write and idle timeouts and limits header size.

## The MCP server (`:8081`)

Authentication uses a Splunk session token (`Authorization: Splunk <token>`), checked against Splunk's REST API. `MCP_AUTH_REQUIRED`
defaults to `true`. Setting it to `false` is now accepted **only on a loopback address**. The service refuses to start otherwise.

## Not covered yet

- **Privileges.** The DaemonSet runs `privileged: true` with `hostPID` and `hostNetwork`. Whether sched_ext needs all of that has not
  been tested. It needs a node with kernel 6.12 to find the smallest set of capabilities.
- **Images** use `:latest` with `imagePullPolicy: Always`, and the manifests carry a fixed ECR account id. Pinning by digest needs a build
  pipeline that publishes digests.
- **MCP validation calls Splunk on every request**, with no cache, so a stream of bad tokens becomes a stream of Splunk calls.
- **TLS.** The API and MCP listen on plain HTTP.
- **BPF map writes.** `updater.go` still logs the write instead of calling `bpf()`. Decisions do not reach the scheduler yet.
- **Tests.** Before this change the repository had none. The API, configuration helper and MCP authentication now have tests. The decision
  engine, collector and updater do not.
- `error.txt` (a console log from an AWS instance) is committed in the repository root.
