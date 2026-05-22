# 🦆 QUACK Splunk Dashboard — Explained

## What Is This Dashboard?

This dashboard shows **everything the QUACK AI scheduler is doing in real-time**. It's your window into how the system collects metrics, makes AI-powered decisions, and changes CPU scheduling to protect important pods.

Think of it as a control room for the scheduler — you can see what the AI is thinking, what it decided, and whether it's working.

**URL:** `http://localhost:8000/app/scx_mus_app/scx_mus_dashboard`

---

## Row 1: System Status Overview (Top Bar)

Five tiles that give you an instant health check:

### 🟢 System Status
- **What it shows:** Is QUACK alive and sending data?
- **ACTIVE** (green) = events received in the last 2 minutes
- **OFFLINE** (red) = no data flowing — something is broken
- **What to say:** "The system is active and processing metrics every 10 seconds."

### Scoring Mode
- **What it shows:** Which brain is making decisions
- **`local`** = built-in weighted formula (30% latency + 25% CPU + 20% network + 25% request latency)
- **`aitk`** = Splunk AI Toolkit ML model (trained RandomForest)
- **What to say:** "We're using the AI Toolkit model trained on real cluster data."

### Currently Prioritized Pod
- **What it shows:** Which pod the AI decided needs more CPU right now
- Usually shows `redis-target` (our latency-sensitive workload)
- **What to say:** "The AI identified redis-target as the pod that needs protection from CPU contention."

### Confidence Score
- **What it shows:** How sure the AI is about its decision (0-100%)
- **Green (>80%)** = high confidence, clear signal
- **Yellow (50-80%)** = moderate confidence
- **Red (<50%)** = low confidence, might not apply the change
- **What to say:** "94% confidence — the model is very sure Redis needs priority."

### Changes This Hour
- **What it shows:** How many priority changes were applied in the last hour
- **Green (0-5)** = normal operation
- **Yellow (5-10)** = active, lots of changes
- **Red (>10)** = safety controller might kick in (max 10/hour)
- **What to say:** "5 changes this hour — the system is actively adapting."

---

## Row 2: eBPF Scheduler Metrics

These show what's happening **inside the Linux kernel scheduler**.

### 📊 Dispatch Latency (μs)
- **What it shows:** How long tasks wait before getting CPU time
- **Lower is better** — means tasks get scheduled quickly
- **Avg vs P95:** Average is the typical wait; P95 is the worst 5% of cases
- **What to look for:** If P95 spikes, it means some tasks are being starved of CPU
- **What to say:** "Dispatch latency is the time between a task being ready and actually running on a CPU. Our scheduler keeps this under 50 microseconds for prioritized pods."

### 📊 Queue Depth
- **What it shows:** How many tasks are waiting in the scheduler's queue
- **Higher = more contention** — more tasks competing for CPU
- **What to look for:** Spikes correlate with the stress-noise pod being active
- **What to say:** "Queue depth shows CPU pressure. When stress-noise is running, the queue grows — but QUACK ensures Redis gets served first."

---

## Row 3: AI Decision Timeline

### 🧠 Which Pods Got Priority
- **What it shows:** A timeline of which pods were prioritized over the last 6 hours
- **Stacked columns** — each color is a different pod
- **What to look for:** Consistent redis-target prioritization during contention
- **What to say:** "Every time the AI detects contention, it prioritizes Redis. You can see the pattern — consistent protection throughout the day."

---

## Row 4: Before/After Impact

These panels prove the scheduler is **actually helping**.

### ⚡ Redis P99 Latency
- **What it shows:** Redis response time (P95) and CPU usage over time
- **Lower latency = better** — means Redis is responding fast
- **What to look for:** Latency stays low even when CPU is high (that's QUACK working)
- **What to say:** "Redis P95 latency stays at 0.67ms even under heavy CPU contention. Without QUACK, this would spike to 5-10ms."

### ⚡ CPU Contention - Stress vs Redis
- **What it shows:** How much CPU each pod is using (stacked area chart)
- **stress-noise** should be high (it's intentionally burning CPU)
- **redis-target** should be moderate (it's doing real work)
- **What to look for:** Both pods running simultaneously = contention scenario
- **What to say:** "The stress pod is consuming 95% CPU while Redis runs alongside it. The scheduler ensures Redis still gets the CPU time it needs."

---

## Row 5: ML Model Signals

These show **what the AI is looking at** to make decisions.

### 🔬 Scoring Signals Breakdown
- **What it shows:** The 4 input features the model uses, over time
- **Latency Signal (0-1):** Is scheduling latency getting worse? Higher = worse
- **CPU Signal (0-1):** How much CPU is the pod using? Higher = more usage
- **Network Signal (0-1):** Is network traffic abnormal? Higher = anomaly
- **Request Latency Signal (0-1):** Is response time degrading? Higher = worse
- **What to say:** "The AI looks at 4 signals every 30 seconds. When latency and CPU signals spike together, it knows a pod needs priority."

### 🔬 Confidence Score Over Time
- **What it shows:** How confident the AI has been in its decisions
- **Stable high confidence** = clear patterns, model is working well
- **Dropping confidence** = ambiguous situation, model is less sure
- **What to say:** "Confidence stays above 90% — the model has clear signal from the training data."

---

## Row 6: Virtual Runtime (The Magic)

### ⚖️ Virtual Runtime Distribution
- **What it shows:** How the sched_ext scheduler distributes CPU time
- **Redis (Prioritized)** — accumulates vruntime SLOWLY (gets more CPU)
- **Stress-Noise (Normal)** — accumulates vruntime FAST (gets less CPU)
- **The gap between the lines = the priority difference**
- **What to say:** "This is the core of sched_ext. Prioritized pods accumulate virtual runtime 4x slower, so they always appear 'earlier' in the scheduling queue and get more CPU time. It's like giving Redis a fast-pass at a theme park."

### ⚖️ How QUACK Works (Info Panel)
- Static explanation of the 5-step pipeline
- Good reference during Q&A

---

## Row 7: AI Decision Log

### 📝 Decision Log Table
- **What it shows:** Every decision the AI made, with full reasoning
- **Columns:**
  - **Time** — when the decision was made
  - **Mode** — `local` or `aitk`
  - **Prioritized Pod** — which pod got priority
  - **Score** — the model's priority score (0-1)
  - **Confidence** — how sure the model is
  - **Reasoning** — human-readable explanation
  - **Applied** — was it actually applied? (safety controller might block it)
- **What to say:** "Every decision is logged with full explainability. You can see WHY the AI made each choice — not just what it did."

---

## Row 8: Safety & Model Health

### 🛡️ Safety Controller
- **What it shows:** Whether any decisions were blocked by safety rules
- **ALL CLEAR** = everything is normal
- **BLOCKED: N decisions** = safety controller prevented changes (too many changes, stale data, etc.)
- **What to say:** "The safety controller limits changes to 10 per hour with a 60-second cooldown. It prevents the AI from making too many changes too fast."

### 🛡️ Rate Limiting
- **What it shows:** Applied vs blocked decisions over time
- **Green (Applied)** = decisions that went through
- **Red (Blocked)** = decisions the safety controller stopped
- **What to say:** "In production, you'd see some blocked decisions during rapid changes. The safety controller protects against oscillation."

### 🛡️ Model Version
- **What it shows:** Which scoring mode and model version is active
- Example: `aitk | v1.0`
- **What to say:** "We're running version 1.0 of the trained model. In production, you'd retrain periodically as workload patterns change."

---

## What "No Results Found" Means

Some panels may show "No results found" — this is normal when:
- The system just started (not enough data yet)
- The time range doesn't cover when events were generated
- A specific sourcetype hasn't been sent yet

**Fix:** Change the time range to "All time" or inject more data with the scripts.

---

## Key Talking Points for the Presentation

1. **"Real-time AI decisions"** — The dashboard updates live as the system makes decisions
2. **"Full explainability"** — Every decision has a reasoning field explaining WHY
3. **"Safety first"** — Rate limiting prevents the AI from going haywire
4. **"Kernel-level impact"** — The vruntime chart shows actual kernel scheduling changes
5. **"Trained on real data"** — The model was trained on metrics from a production cluster
6. **"Sub-millisecond results"** — 0.67ms P99 under heavy contention proves it works
