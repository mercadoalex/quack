#!/usr/bin/env bash
# Static checks for the privilege policy of the default manifests (see docs/security.md).
# Needs kubectl for the overlay check; kubeconform is optional locally (CI installs it).
set -euo pipefail

cd "$(dirname "$0")/.."

DEFAULTS=(manifests/quack-service.yaml manifests/scheduler-daemonset.yaml k8s/scx-mus-daemonset.yaml)
OVERLAYS=(deploy/privileged deploy/privileged-scx-mus)
fail=0

err() { echo "FAIL: $*" >&2; fail=1; }
warn() { echo "WARN: $*" >&2; }

for f in "${DEFAULTS[@]}"; do
  for key in 'privileged: true' 'hostPID: true' 'hostNetwork: true'; do
    if grep -nE "^[[:space:]]*${key}[[:space:]]*(#.*)?$" "$f" >/dev/null; then
      err "$f contains '${key}'"
    fi
  done
  grep -qE 'drop: \["ALL"\]' "$f" || err "$f does not drop ALL capabilities"
  grep -qE 'allowPrivilegeEscalation: false' "$f" || err "$f lacks allowPrivilegeEscalation: false"
  grep -qE 'seccompProfile:' "$f" || err "$f lacks seccompProfile"

  # Image policy is WARN only: pinning by digest needs a build pipeline that publishes digests.
  while read -r image; do
    case "$image" in
      *@sha256:*) ;;
      *:latest) warn "$f: image '$image' uses :latest and is not pinned by digest" ;;
      *) warn "$f: image '$image' is not pinned by digest" ;;
    esac
  done < <(grep -E '^[[:space:]]*image:' "$f" | sed -E 's/^[[:space:]]*image:[[:space:]]*//; s/[[:space:]]*#.*$//')
done

# The opt-in overlays must still render and must restore the privileged profile.
rendered=()
if command -v kubectl >/dev/null 2>&1; then
  for o in "${OVERLAYS[@]}"; do
    out="$(mktemp --suffix=.yaml)"
    rendered+=("$out")
    if ! kubectl kustomize --load-restrictor=LoadRestrictionsNone "$o" >"$out"; then
      err "$o does not render"
      continue
    fi
    grep -q 'privileged: true' "$out" || err "$o rendered without 'privileged: true'"
    grep -q 'hostPID: true' "$out" || err "$o rendered without 'hostPID: true'"
  done
else
  err "kubectl not found, cannot render the overlays"
fi

if command -v kubeconform >/dev/null 2>&1; then
  kubeconform -strict -summary -ignore-missing-schemas "${DEFAULTS[@]}" "${rendered[@]}" || fail=1
else
  warn "kubeconform not installed, skipping schema validation"
fi

rm -f "${rendered[@]}"

if [ "$fail" -ne 0 ]; then
  echo "check-manifests: FAILED" >&2
  exit 1
fi
echo "check-manifests: OK"
