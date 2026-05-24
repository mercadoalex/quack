#!/bin/bash
# Generate vmlinux.h from the running kernel's BTF data.
# Run this on a kernel 6.12 node with CONFIG_DEBUG_INFO_BTF=y.
#
# Usage:
#   ./gen-vmlinux.sh              # outputs to ./vmlinux.h
#   ./gen-vmlinux.sh /path/to/out # outputs to specified path

set -euo pipefail

OUTPUT="${1:-$(dirname "$0")/vmlinux.h}"
BTF_FILE="/sys/kernel/btf/vmlinux"

if [ ! -f "$BTF_FILE" ]; then
    echo "ERROR: $BTF_FILE not found."
    echo "Ensure the kernel was built with CONFIG_DEBUG_INFO_BTF=y"
    exit 1
fi

if ! command -v bpftool &> /dev/null; then
    echo "ERROR: bpftool not found. Install with: dnf install -y bpftool"
    exit 1
fi

echo "Generating vmlinux.h from $BTF_FILE..."
bpftool btf dump file "$BTF_FILE" format c > "$OUTPUT"
echo "Done: $OUTPUT ($(wc -l < "$OUTPUT") lines)"

# Verify sched_ext types are present
if grep -q "struct sched_ext_ops" "$OUTPUT"; then
    echo "✓ sched_ext_ops found — kernel has CONFIG_SCHED_CLASS_EXT=y"
else
    echo "⚠ sched_ext_ops NOT found — kernel may not have sched_ext enabled"
    exit 1
fi
