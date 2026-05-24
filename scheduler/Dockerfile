# =============================================================================
# sched_ext Scheduler (scx_mus) - Dockerfile
# Builds the BPF scheduler for kernel 6.12 mainline sched_ext API.
# Uses vmlinux.h from kernel BTF — no dependency on external scx repo.
# =============================================================================

# Build stage: compile BPF program and userspace runner on AL2023
FROM amazonlinux:2023 AS builder

# Install build dependencies
RUN dnf install -y \
    clang \
    llvm \
    gcc \
    make \
    elfutils-libelf-devel \
    zlib-devel \
    libbpf-devel \
    bpftool \
    kernel-headers \
    kernel-devel \
    git \
    && dnf clean all

WORKDIR /app
COPY bpf/ ./bpf/

# Generate vmlinux.h from the kernel BTF.
# On the build host this uses the build host's BTF; at runtime the BPF
# program uses CO-RE (Compile Once, Run Everywhere) to relocate against
# the target kernel's BTF. For cross-compilation we ship a pre-generated
# vmlinux.h if /sys/kernel/btf/vmlinux is not available.
RUN if [ -f /sys/kernel/btf/vmlinux ]; then \
        bpftool btf dump file /sys/kernel/btf/vmlinux format c > bpf/vmlinux.h; \
    elif [ -f bpf/vmlinux.h ]; then \
        echo "Using pre-generated vmlinux.h"; \
    else \
        echo "ERROR: No BTF source available. Provide bpf/vmlinux.h or build on a BTF-enabled kernel." && exit 1; \
    fi

# Compile the BPF program
# Uses vmlinux.h + libbpf headers only — no external scx headers needed.
RUN clang -O2 -g -target bpf \
    -D__TARGET_ARCH_x86 \
    -I./bpf \
    -I/usr/include \
    -I/usr/include/bpf \
    -c bpf/main.bpf.c \
    -o bpf/scx_mus.bpf.o

# Compile the userspace runner
RUN gcc -O2 -o scx_mus bpf/runner.c -lbpf -lelf -lz

# =============================================================================
# Runtime stage: minimal AL2023 image with just the binaries
FROM amazonlinux:2023

RUN dnf install -y \
    libbpf \
    elfutils-libelf \
    zlib \
    bpftool \
    && dnf clean all

# Copy compiled binaries
COPY --from=builder /app/scx_mus /usr/local/bin/scx_mus
COPY --from=builder /app/bpf/scx_mus.bpf.o /usr/local/lib/bpf/scx_mus.bpf.o

# The runner expects the BPF object in the current directory
WORKDIR /usr/local/lib/bpf

ENTRYPOINT ["/usr/local/bin/scx_mus"]
