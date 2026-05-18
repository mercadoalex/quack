# 🦆 QUACK — The Wow Factor

**QUACK: Quick Unified AI Container Kernel scheduler**

## Why QUACK Wins

No one else at the hackathon will have a system that goes from Splunk dashboard → AI decision → Linux kernel scheduler change in under a second. That's a genuinely novel demo. When a judge sees a Redis pod's latency drop in real-time because QUACK decided to boost its kernel priority — that lands.

## Hackathon Checklist

- ✅ **Innovative** — Kernel-level actuation from Splunk AI (no one else does this)
- ✅ **Leverages Splunk AI capabilities** — AITK model training, MCP Server, OBI
- ✅ **Solves a real-world observability challenge** — Automatic container prioritization
- ✅ **Has a visual demo** — Splunk dashboard + AI Assistant natural language queries
- ✅ **Technically deep** — eBPF, sched_ext, Go, Splunk REST API

## The "Money Shot" Moments

These are the moments judges will remember:

1. **Live latency drop** — Show Redis p95 latency dropping from 50ms to 12ms the instant the AI boosts its priority
2. **AI Assistant query** — Ask "Why was redis-master prioritized?" and get a natural language answer through Splunk MCP
3. **Dashboard in action** — The confidence score climbing, signals aligning, and the priority change appearing in the timeline
4. **Before/After** — Side-by-side: manual TUI selection vs. AI-driven automatic decision in milliseconds

## What Makes or Breaks the Demo

### Must-haves for demo day

1. **Get the SCX_MUS scheduler running on a VM** — Without the actual eBPF scheduler loaded, the BPF map writes are just logs. A live demo with real latency improvement is 10x more impressive than slides.

2. **Pre-load Splunk with data** — If you can't run the full stack live, pre-populate Splunk with realistic metrics so the dashboard looks alive and the AITK model has training data.

3. **Prepare the AI Assistant interaction** — Script the "Why was redis-master prioritized?" query so it works flawlessly during the demo.

### Nice-to-haves

- A 2-minute video showing the before/after (CFS vs SCX_MUS with AI)
- A one-slide architecture diagram that shows the closed loop visually (judges need to "get it" in 5 seconds)
- Benchmark numbers: ops/sec improvement, latency reduction percentages

## The Narrative Arc

Tell this story:

> "We started with a hackathon project where a human had to manually pick which container to prioritize via a terminal UI. Now, QUACK watches the metrics through Splunk, trains a model on the data, decides which container needs help, and changes the Linux kernel scheduler priority — all in under a second, without restarting anything. The operator just asks 'Why?' through Splunk AI Assistant and gets a plain English answer."

That's the arc: **manual → automatic → intelligent → explainable**.

And the name? QUACK — because we're PATOS 🦆 and our scheduler is *quick*, *unified*, *AI-powered*, and works at the *container kernel* level.

## Risk Mitigation

### Biggest risk: Live demo fails

The eBPF scheduler requires a specific kernel build (sched_ext support). If you can't demo it live:

- **Record a video** of it working on a prepared VM
- **Show the Splunk dashboard** with pre-loaded data (this always works)
- **Demo the MCP/AI Assistant** interaction (doesn't need the kernel module)
- **Show the code** — the architecture and design are impressive even without live kernel

### Fallback demo plan

1. Show architecture slide (5 seconds to understand)
2. Play recorded video of live latency improvement (30 seconds)
3. Live demo of Splunk dashboard with real data (1 minute)
4. Live demo of AI Assistant query via MCP (30 seconds)
5. Show AITK model training saved search running (30 seconds)

## Competitive Advantage

| What others will build | What we built |
|---|---|
| Dashboards that alert | A system that **acts** |
| AI that explains | AI that **decides and executes** |
| Kubernetes-level scaling | **Kernel-level** priority changes |
| Seconds-to-minutes response | **Sub-second** response |
| Requires pod restarts | **Zero disruption** |

## Key Talking Points for Judges

- "QUACK is the first system to close the loop from Splunk metrics to kernel scheduler changes"
- "We don't just detect the problem — QUACK fixes it at the lowest possible level"
- "The AI model is trained IN Splunk using AITK, queried via MCP, and acts via eBPF"
- "No pod restarts, no rescheduling, no Kubernetes control plane involvement"
- "Operators can ask 'Why?' in plain English through Splunk AI Assistant"
- "Why QUACK? Because PATOS 🦆 make noise when something's wrong — and then they fix it"
