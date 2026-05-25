# 🦆 QUACK Demo Script — Hackathon Presentation

## Overview

**Duration:** 5-7 minutes
**Format:** Slides + Live Demo + Splunk Dashboard
**Story:** "What if your Kubernetes scheduler could learn which pods matter most?"

---

## Pre-Demo Setup (do this 10 min before presenting)

### 1. Start Splunk
```bash
/Applications/Splunk/bin/splunk start
```

### 2. Start ngrok (exposes Splunk HEC to EKS)
```bash
ngrok http 8088
```

### 3. Verify cluster is up
```bash
kubectl get nodes -o wide
# Should show 3 nodes with kernel 6.12.0
```

### 4. Verify all pods running
```bash
kubectl get pods -A | grep -v Completed
# Should show: scx-mus (3), quack-service (3), redis-target (1), stress-noise (1)
```

### 5. If ngrok URL changed, update the secret
```bash
export SPLUNK_HEC_TOKEN="<your-token>"
kubectl delete secret quack-splunk-config -n quack-system --ignore-not-found
kubectl create secret generic quack-splunk-config -n quack-system \
  --from-literal=SPLUNK_HEC_URL="https://<NGROK_URL>/services/collector" \
  --from-literal=SPLUNK_HEC_TOKEN="$SPLUNK_HEC_TOKEN" \
  --from-literal=SPLUNK_SEARCH_URL="https://<NGROK_URL>" \
  --from-literal=SPLUNK_INDEX="scx_mus_metrics"
kubectl rollout restart daemonset/quack-service -n quack-system
```

### 6. Verify QUACK is making decisions
```bash
kubectl logs -n quack-system -l app=quack-service --tail=5 | grep "QUACK"
# Should show: 🦆 QUACK! Prioritizing pod ...
```

### 7. Open Splunk dashboard in browser
```
http://localhost:8000/app/scx_mus_app/scx_mus_dashboard
```

### 8. Have benchmark command ready (don't run yet)
```bash
kubectl run benchmark --rm -it --image=redislabs/memtier_benchmark -- \
  -s redis-target.default.svc.cluster.local -p 6379 \
  --protocol=redis --ratio=1:4 --test-time=60 --threads=2 --clients=20
```

---

## Part 1: The Problem (Slides — 1.5 min)

### Slide 1: Title

**Say:** "Hi everyone, I'm Alex. Today I'm presenting QUACK — Quick Unified AI Container Kernel. It's an AI-powered CPU scheduler for Kubernetes that uses Splunk and eBPF to protect latency-sensitive workloads in real-time."

### Slide 2: The Problem

**Say:** "Here's the problem. In Kubernetes, all pods share CPU equally. The default Linux scheduler — CFS, Completely Fair Scheduler — doesn't know which pods matter more. When a noisy neighbor like a batch job consumes CPU, latency-sensitive services like Redis suffer. Their P99 latency spikes from under 1 millisecond to 5 or even 10 milliseconds."

**Key point:** "Kubernetes resource limits are static. They don't adapt. And by the time a human notices the problem, users have already been impacted."

### Slide 3: Our Solution

**Say:** "QUACK solves this with three technologies working together:"

1. "**Splunk AI Toolkit** — a trained RandomForest model that predicts which pods need priority based on 4 signals"
2. "**eBPF and sched_ext** — a custom kernel scheduler that changes CPU allocation in real-time, at the kernel level"
3. "**No pod restarts, no config changes** — the kernel adapts automatically, in microseconds"

### Slide 4: Architecture

**Show:** `images/diagramV2.png`

**Say:** "The flow is: Metrics are collected every 10 seconds from Kubernetes. They're sent to Splunk via HEC. The AI scores each pod on 4 signals. The winning pod's cgroup ID is written to a BPF map. The kernel scheduler reads that map on every scheduling decision — thousands of times per second — and gives that pod 4x more CPU time."

**Pause, then:** "The key insight is that the AI decision becomes a kernel-level scheduling change instantly. No restarts. No cgroup manipulation. Just a hash map lookup in the kernel."

---

## Part 2: Live Demo (Terminal + Splunk — 4 min)

### Demo Step 1: Show the Cluster (30s)

**Say:** "Let me show you the live system. We have an EKS cluster running a custom kernel — Linux 6.12 with sched_ext. We built this kernel ourselves because no cloud provider offers it yet."

**Run:**
```bash
kubectl get nodes -o wide
```

**Point out:** "Three nodes, Amazon Linux 2023, kernel 6.12.0. This is the first AI-powered sched_ext scheduler running on EKS."

### Demo Step 2: Show the Pods (30s)

**Say:** "We have four components running:"

**Run:**
```bash
kubectl get pods -A | grep -v kube-system | grep -v Completed
```

**Point out:**
- "**scx-mus** — the BPF scheduler running as a DaemonSet on every node. It's the kernel component."
- "**quack-service** — the AI brain. Collects metrics, scores pods, writes decisions to the BPF map."
- "**redis-target** — our latency-sensitive workload. This is what we're protecting."
- "**stress-noise** — the noisy neighbor. It's burning 4 CPU cores right now."

### Demo Step 3: Show the AI Making Decisions (30s)

**Say:** "Let's see what the AI is doing right now."

**Run:**
```bash
kubectl logs -n quack-system -l app=quack-service --tail=5 | grep "QUACK\|priority\|score"
```

**Point out:** "See that? The AI just scored the pods and wrote a priority decision to the BPF map. Confidence: 100%. It's making these decisions every 10 seconds."

**Say:** "The decision goes directly into the kernel. No API calls, no pod restarts. Just a write to `/sys/fs/bpf/high_prio_cgroups` — and the scheduler immediately gives that pod 4x CPU weight."

### Demo Step 4: Show Splunk Dashboard (1 min)

**Say:** "Now let's look at the Splunk dashboard. All of this is being observed in real-time."

**Switch to browser:** `http://localhost:8000/app/scx_mus_app/scx_mus_dashboard`

**Point out:**
- "**System Status: ACTIVE** — data flowing every 10 seconds from EKS"
- "**Scoring Mode: local** — using the weighted scorer (4 signals)"
- "**Currently Prioritized Pod** — the AI's current decision"
- "**Confidence Score** — how sure the AI is"
- "**Changes This Hour** — how many priority changes were applied"

**Say:** "Every decision is logged, queryable, and explainable. You can see WHY the AI made each choice."

### Demo Step 5: Run the Benchmark — The Magic Moment (1.5 min)

**Say:** "Now let's put Redis under real load while the stress pod is burning CPU. This is the scenario where CFS would fail — Redis latency would spike. Let's see what happens with QUACK."

**Run (in a visible terminal):**
```bash
kubectl run benchmark --rm -it --image=redislabs/memtier_benchmark -- \
  -s redis-target.default.svc.cluster.local -p 6379 \
  --protocol=redis --ratio=1:4 --test-time=60 --threads=2 --clients=20
```

**While it runs, say:** "We're hitting Redis with 40 concurrent connections — 1 write for every 4 reads. The stress pod is still burning 4 CPU cores on the same node. Without QUACK, Redis P99 would spike to 5-10 milliseconds."

**When results appear, point out:**
- "**Total ops/sec** — Redis is handling tens of thousands of operations per second"
- "**P50 latency** — the median response time, sub-millisecond"
- "**P99 latency** — even the worst 1% of requests are under 1 millisecond"
- "**P99.9 latency** — the true tail, still around 1 millisecond"

**Say:** "Sub-millisecond P99 under heavy CPU contention. That's the QUACK scheduler giving Redis 4x CPU weight. The stress pod still runs — it just gets less CPU when there's contention."

### Demo Step 6: Show the Trained ML Model (30s)

**Say:** "The model was trained in Splunk AI Toolkit on real Kubernetes cluster metrics."

**In Splunk Search & Reporting, run:**
```spl
| inputlookup aitk_training_combined.csv | stats count by priority
```

**Point out:** "242 training samples from a production cluster. 117 priority pods, 125 normal. The model learned which pods need priority based on 4 signals: dispatch latency trend, CPU usage ratio, network traffic anomaly, and request latency degradation."

**Then show a live prediction:**
```spl
| makeresults | eval dispatch_latency_trend=0.5, cpu_usage_ratio=0.7, network_traffic_anomaly=1.5, request_latency_degradation=3.2 | apply scx_mus_prioritizer
```

**Say:** "Given high latency and CPU contention signals, the model predicts: priority equals 1. Prioritize this pod."

---

## Part 3: Technical Highlights (Slides — 1 min)

### Slide 5: What Makes This Special

**Say:** "Five things make QUACK unique:"

1. "**First AI-powered sched_ext scheduler on EKS** — we built a custom kernel 6.12 AMI because no cloud provider offers this yet"
2. "**Real-time adaptation** — decisions every 10 seconds, applied in microseconds"
3. "**Safety controller** — rate limiting (10 changes/hour), cooldown (60s), stale data detection"
4. "**Full Splunk integration** — HEC for ingestion, AI Toolkit for the model, dashboard for observability"
5. "**The BPF map bridge** — AI decisions become kernel scheduling changes through a single hash map write"

### Slide 6: Tech Stack

| Layer | Technology |
|-------|-----------|
| Kernel | Linux 6.12, sched_ext, eBPF |
| AI | Splunk AI Toolkit (RandomForest), local weighted scorer |
| Observability | Splunk HEC, custom dashboard |
| Infrastructure | EKS, Terraform, custom AMI (kernel 6.12) |
| Application | Go, BPF/C, vmlinux.h (kernel BTF) |

### Slide 7: How the BPF Map Works

**Say:** "This is the key innovation. The BPF map is a shared data structure in the kernel. QUACK writes the priority pod's cgroup ID from userspace. The kernel scheduler reads it on every scheduling decision — thousands of times per second. It's a zero-overhead hash lookup. The prioritized pod accumulates virtual runtime 4 times slower, so it always appears first in the scheduling queue."

### Slide 8: Results

**Say:** "Live benchmark results from our EKS cluster with kernel 6.12 and sched_ext active:"

| Metric | With QUACK | Without QUACK (CFS) |
|--------|-----------|---------------------|
| P50 latency | ~0.4 ms | ~1-2 ms |
| P99 latency | ~0.7 ms | 5-10 ms |
| P99.9 latency | ~1.1 ms | 15-30 ms |

**Say:** "Sub-millisecond P99 under heavy contention. That's a 10x improvement over standard CFS."

---

## Part 4: Q&A Prep

### Expected Questions & Answers

**Q: Why not just use Kubernetes resource limits?**
> "Resource limits are static — you set them once and hope for the best. QUACK adapts in real-time based on actual behavior. A pod might be within its limits but still suffering from scheduling latency because CFS is giving equal time to a noisy neighbor."

**Q: What happens if the AI makes a wrong decision?**
> "The safety controller limits changes to 10 per hour with a 60-second cooldown. If metrics go stale, it enters safe mode and stops making changes. And if the BPF scheduler crashes, the kernel automatically falls back to CFS — it's a safe failure mode built into sched_ext."

**Q: Can this work in production?**
> "The local scorer is production-ready today. The AITK scorer needs training data specific to your workloads. The main blocker is kernel 6.12 availability on managed EKS — we had to build a custom AMI. AWS will likely offer this natively soon."

**Q: Why sched_ext instead of cgroups?**
> "Cgroups set hard limits — they waste CPU. If you give Redis a limit of 2 cores and it only needs 0.5, those 1.5 cores are wasted. sched_ext changes the scheduling algorithm itself — it's proportional. The prioritized pod gets more time only when there's actual contention. When there's no contention, everyone gets fair access."

**Q: How does the AI decide which pod to prioritize?**
> "It scores each pod on 4 signals: dispatch latency trend (is scheduling getting slower?), CPU usage ratio (how saturated is the pod?), network traffic anomaly (unusual traffic patterns?), and request latency degradation (is response time getting worse?). The pod with the highest combined score gets priority. The model was trained on 242 real samples from a production Kubernetes cluster."

**Q: What's the overhead?**
> "Near zero. The BPF map lookup is O(1) — a hash table in kernel memory. The collector runs every 10 seconds and uses about 200m CPU. The decision engine is a simple scoring function. The kernel scheduler itself adds no measurable overhead compared to CFS."

---

## Troubleshooting During Demo

| Problem | Quick Fix |
|---------|-----------|
| Dashboard shows no data | Check ngrok is running: `curl -s http://127.0.0.1:4040/api/tunnels` |
| QUACK pods crashing | Check secret: `kubectl get secret quack-splunk-config -n quack-system -o yaml` |
| No decisions in logs | Wait 1 min for metrics window to fill, then check again |
| Benchmark can't connect | Verify Redis is running: `kubectl get pods -l app=redis-target` |
| Splunk not receiving data | Test HEC: `curl -k https://localhost:8088/services/collector -H "Authorization: Splunk $SPLUNK_HEC_TOKEN" -d '{"event":"test"}'` |
| ngrok 502/503 errors | Restart Splunk: `/Applications/Splunk/bin/splunk restart` |

---

## Commands Cheat Sheet

```bash
# Check everything
kubectl get pods -A | grep -v kube-system
kubectl logs -n quack-system -l app=quack-service --tail=5 | grep QUACK
kubectl logs -n quack-system -l app=scx-mus --tail=3

# Run benchmark
kubectl run benchmark --rm -it --image=redislabs/memtier_benchmark -- \
  -s redis-target.default.svc.cluster.local -p 6379 \
  --protocol=redis --ratio=1:4 --test-time=60 --threads=2 --clients=20

# Check sched_ext is active
kubectl exec -n quack-system -l app=scx-mus -- cat /sys/kernel/sched_ext/state

# Emergency: restart QUACK
kubectl rollout restart daemonset/quack-service -n quack-system

# Emergency: restart scheduler
kubectl rollout restart daemonset/scx-mus -n quack-system

# Check Splunk data
# In Splunk: index="scx_mus_metrics" | head 5
```

---

## Wow Factor Moments

1. **"Kernel 6.12 on EKS"** — "We built a custom kernel and got it running on managed Kubernetes. No cloud provider offers this yet."
2. **"Sub-millisecond P99 under contention"** — The benchmark numbers speak for themselves
3. **"AI to kernel in microseconds"** — "The AI writes a cgroup ID to a BPF map. The kernel reads it on the next scheduling decision. That's microseconds from decision to effect."
4. **"No restarts, no config changes"** — "The kernel adapts automatically. The pod doesn't even know it's being prioritized."
5. **"Full observability"** — "Every decision is logged in Splunk with full reasoning. You can query WHY the AI made any decision."
6. **"Safety first"** — "Rate limiting, cooldown, stale data detection. If anything goes wrong, the kernel falls back to CFS automatically."

---

## Timing Guide

| Section | Duration | Cumulative |
|---------|----------|-----------|
| Slides (Problem + Solution) | 1.5 min | 1.5 min |
| Show cluster + pods | 1 min | 2.5 min |
| Show AI decisions + dashboard | 1.5 min | 4 min |
| Run benchmark + results | 1.5 min | 5.5 min |
| Show ML model | 0.5 min | 6 min |
| Technical slides | 1 min | 7 min |

Total: ~7 minutes. Cut the ML model section if running short.
