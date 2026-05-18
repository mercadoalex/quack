# 🦆 sched_ext Landscape & Why QUACK Uses an Unfair Scheduler

## What is sched_ext?

sched_ext is a Linux kernel framework (merged in kernel 6.12, late 2024) that lets you write custom CPU schedulers as eBPF programs that load/unload at runtime — without recompiling the kernel. If your scheduler crashes or you unload it, the kernel falls back to CFS automatically.

## Other sched_ext Schedulers

The official [sched-ext/scx](https://github.com/sched-ext/scx) repo includes several production-ready schedulers:

| Scheduler | Language | What it does |
|---|---|---|
| **scx_rusty** | Rust | Multi-domain scheduler with load balancing across NUMA nodes. Optimizes cache locality. |
| **scx_bpfland** | Rust/BPF | General-purpose scheduler that classifies tasks as interactive or batch, prioritizing interactive ones. Good for desktops. |
| **scx_lavd** | Rust | "Latency-Aware Virtual Deadline" — designed for gaming/low-latency workloads. Used by Valve for Steam Deck. |
| **scx_rustland** | Rust | Moves scheduling decisions entirely to userspace for maximum flexibility (at some overhead cost). |
| **scx_simple** | C | Minimal example scheduler — good for learning. |
| **scx_central** | C | All scheduling decisions on one CPU — reduces lock contention for specific workloads. |
| **SCX_MUS** | C | **Ours** — weighted virtual time with cgroup-based priority for container workloads. |

## Fair vs. Unfair: Why "Mostly Unfair" Wins Here

### CFS (Completely Fair Scheduler) — the default

- Gives every process proportional CPU time based on its weight
- Optimized for *fairness* — no process starves
- Great for general-purpose servers where all workloads matter equally

### The problem with fairness in Kubernetes

- When a Redis pod serving user requests shares a node with a stress-ng pod doing batch work, CFS gives them roughly equal CPU time
- Redis latency spikes because it has to *wait its turn*
- Kubernetes `cpu.shares` helps, but it's coarse-grained and takes effect slowly

### Why "Mostly Unfair" (SCX_MUS) is better for this use case

1. **Intentional unfairness** — The prioritized container accumulates vruntime 4x slower, so it gets scheduled 4x more often. This is *deliberately unfair* to the noisy neighbors.

2. **Instant effect** — CFS weight changes propagate over scheduling periods. SCX_MUS applies the new weight on the *very next scheduling decision*.

3. **Dynamic** — With QUACK, the unfairness is AI-driven. It's not statically configured — it shifts based on real-time metrics. When Redis doesn't need priority anymore, it goes back to normal.

4. **Surgical** — It only boosts one container at a time. Everything else stays fair. It's "mostly unfair" — unfair to exactly the right process at exactly the right time.

### The tradeoff

Noisy neighbors get less CPU when a container is prioritized. But that's the point — you're explicitly saying "this workload matters more right now." The AI makes that call instead of a human.

## What sched-ext/scx Provides (and What QUACK Needs)

### What the sched-ext/scx repo offers

| Component | What it is | Do we need it? |
|---|---|---|
| Pre-built schedulers (scx_rusty, scx_lavd, etc.) | Ready-to-use schedulers | **No** — we have SCX_MUS |
| `scx_utils` | Rust helper libraries for building schedulers | **No** — SCX_MUS is written in C |
| `scx_loader` | Daemon that loads/switches schedulers at runtime | **No** — we have our own `runner.c` |
| Header files (`vmlinux.h`, `scx_common.bpf.h`) | BPF headers for compilation | **Only at compile time** (comes with kernel headers) |
| Example schedulers (`scx_simple`, etc.) | Learning reference | **No** — useful as reference only |

### What QUACK actually needs on the target machine

```
✅ Linux kernel 6.12+ with CONFIG_SCHED_CLASS_EXT=y
✅ libbpf (apt install libbpf-dev)
✅ clang/llvm (for BPF compilation)
✅ Our scheduler/bpf/main.bpf.c (already in this repo)
✅ Our scheduler/bpf/runner.c (already in this repo)
```

### Bottom line

The `scheduler/` directory in QUACK is **self-contained**. You don't need to clone or install anything from sched-ext/scx. The only external dependencies are the kernel with sched_ext support and libbpf for compilation.

## How QUACK Extends the sched_ext Ecosystem

Most sched_ext schedulers are **static** — you configure them once and they run with fixed policies. QUACK is unique because:

1. **AI-driven** — The scheduling policy changes dynamically based on Splunk metrics
2. **Observability-integrated** — Decisions are logged, queryable, and explainable
3. **Container-aware** — Operates at the cgroup level, not just per-process
4. **Closed-loop** — Observe → Decide → Act → Observe (no human in the loop)

This makes QUACK the first sched_ext scheduler that's part of an intelligent observability pipeline rather than a standalone kernel component.
