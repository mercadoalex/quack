# Privileged overlays (opt-in)

The default manifests run with least privilege (no `privileged`, no `hostPID`, no `hostNetwork`, capabilities dropped).
Whether the sched_ext loader works with that profile has not been tested on kernel 6.12. If it fails, use an overlay.

```bash
# quack-service + scx-scheduler (manifests/)
kubectl kustomize --load-restrictor=LoadRestrictionsNone deploy/privileged | kubectl apply -f -

# scx-mus loader (k8s/scx-mus-daemonset.yaml). Alternative to scx-scheduler, do not run both
kubectl kustomize --load-restrictor=LoadRestrictionsNone deploy/privileged-scx-mus | kubectl apply -f -
```

`--load-restrictor=LoadRestrictionsNone` is required because the overlays reference files outside their directory.

`quack-service` never needed these privileges (it makes no `bpf()` call today). The overlay restores them only to reproduce the
previous behaviour. See [docs/security.md](../../docs/security.md).
