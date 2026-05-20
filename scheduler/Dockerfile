# =============================================================================
# sched_ext Scheduler (scx_mus) - Dockerfile
# Builds the BPF scheduler for Amazon Linux 2023 (kernel 6.1.x)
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

# Get sched_ext headers (scx/common.bpf.h)
# These are from the sched_ext/scx project
RUN git clone --depth 1 https://github.com/sched-ext/scx.git /opt/scx

WORKDIR /app
COPY bpf/ ./bpf/

# Compile the BPF program
# -I includes: kernel headers, libbpf headers, and scx headers
RUN clang -O2 -g -target bpf \
    -D__TARGET_ARCH_x86 \
    -I/opt/scx/scheds/include \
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
