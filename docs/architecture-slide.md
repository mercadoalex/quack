# 🦆 QUACK — Quick Unified AI Container Kernel scheduler

```mermaid
flowchart LR
    subgraph KERNEL["🐧 Linux Kernel"]
        SCHED["eBPF Scheduler\n(sched_ext)"]
        MAP["Priority Map"]
    end

    subgraph SPLUNK["☁️ Splunk Platform"]
        HEC["Metrics Index"]
        AITK["AI Toolkit\n(Model Training)"]
        MCP["MCP Server\n(Natural Language)"]
    end

    subgraph SERVICE["⚡ AI Priority Service"]
        COLLECT["Metrics\nCollector"]
        ENGINE["AI Decision\nEngine"]
        UPDATE["Priority\nUpdater"]
    end

    SCHED -->|"① Observe\n(latency, vruntime)"| COLLECT
    COLLECT -->|"② Store"| HEC
    HEC -->|"③ Train"| AITK
    AITK -->|"④ Score"| ENGINE
    ENGINE -->|"⑤ Decide"| UPDATE
    UPDATE -->|"⑥ Act\n(< 1 second)"| MAP
    MAP -->|"Prioritize"| SCHED

    MCP -.->|"'Why redis?'"| ENGINE

    style KERNEL fill:#1a1a2e,color:#fff
    style SPLUNK fill:#65a637,color:#fff
    style SERVICE fill:#2196F3,color:#fff
```

**One sentence:** QUACK watches container metrics via Splunk, trains a model with AITK, decides who needs priority, and changes the Linux kernel scheduler — all in under 1 second, no restarts. 🦆
