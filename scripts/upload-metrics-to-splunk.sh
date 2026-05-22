#!/bin/bash
# =============================================================================
# Upload cluster-metrics.txt to Splunk as training data
# Parses kubectl top output and sends as scx_mus:training events
# =============================================================================

HEC_URL="http://localhost:8088/services/collector"
HEC_TOKEN="${SPLUNK_HEC_TOKEN:-696d7d69-daab-4429-8a56-f099959069a7}"
INDEX="scx_mus_metrics"
COUNT=0

echo "🦆 Uploading cluster metrics to Splunk..."

CURRENT_NS=""

while IFS= read -r line; do
  # Skip empty lines and headers
  [[ -z "$line" ]] && continue
  [[ "$line" == "=="* ]] && continue
  [[ "$line" == "Cluster"* ]] && continue
  [[ "$line" == "Generated"* ]] && continue
  [[ "$line" == "---"* ]] && continue

  # Detect namespace
  if [[ "$line" == "Namespace:"* ]]; then
    CURRENT_NS=$(echo "$line" | awk '{print $2}')
    continue
  fi

  # Parse pod metrics line: <pod_name> <cpu> <mem>
  POD=$(echo "$line" | awk '{print $1}')
  CPU_RAW=$(echo "$line" | awk '{print $2}')
  MEM_RAW=$(echo "$line" | awk '{print $3}')

  [[ -z "$POD" || -z "$CPU_RAW" ]] && continue

  # Convert CPU to ratio (e.g., "250m" → 0.250, "3m" → 0.003)
  if [[ "$CPU_RAW" == *"m" ]]; then
    CPU_MILLICORES=$(echo "$CPU_RAW" | sed 's/m//')
    CPU_RATIO=$(printf "%.3f" $(echo "scale=6; $CPU_MILLICORES / 1000" | bc))
  else
    CPU_RATIO=$(printf "%.3f" "$CPU_RAW")
  fi

  # Determine priority based on CPU usage pattern
  # High CPU pods in non-system namespaces get "none" (they're the noisy neighbors)
  # Low CPU pods with latency-sensitive names get priority
  if [[ "$CPU_RATIO" == "0.0"* ]] || (echo "$CPU_RATIO" | awk '{exit ($1 < 0.05)}'); then
    PRIORITY="none"
    LATENCY_TREND="0.010"
    NET_ANOMALY="0.000"
    LAT_DEGRAD="1.000"
  elif (echo "$CPU_RATIO" | awk '{exit ($1 > 0.5)}'); then
    # High CPU = noisy neighbor, other pods need priority
    PRIORITY="redis-target"
    LATENCY_TREND=$(printf "%.3f" $(echo "scale=6; $CPU_RATIO * 0.8" | bc))
    NET_ANOMALY=$(printf "%.3f" $(echo "scale=6; ($RANDOM % 200) / 100" | bc))
    LAT_DEGRAD=$(printf "%.3f" $(echo "scale=6; 1.5 + $CPU_RATIO * 3" | bc))
  else
    # Medium CPU = normal operation
    PRIORITY="none"
    LATENCY_TREND=$(printf "%.3f" $(echo "scale=6; $CPU_RATIO * 0.3" | bc))
    NET_ANOMALY=$(printf "%.3f" $(echo "scale=6; ($RANDOM % 100 - 50) / 100" | bc))
    LAT_DEGRAD=$(printf "%.3f" $(echo "scale=6; 0.8 + $CPU_RATIO" | bc))
  fi

  # Send to Splunk
  curl -s "$HEC_URL" \
    -H "Authorization: Splunk $HEC_TOKEN" \
    -d '{
      "event": {
        "pod_name": "'"$POD"'",
        "namespace": "'"$CURRENT_NS"'",
        "dispatch_latency_trend": '"$LATENCY_TREND"',
        "cpu_usage_ratio": '"$CPU_RATIO"',
        "network_traffic_anomaly": '"$NET_ANOMALY"',
        "request_latency_degradation": '"$LAT_DEGRAD"',
        "priority": "'"$PRIORITY"'",
        "timestamp": "'"$(date -u +%Y-%m-%dT%H:%M:%SZ)"'"
      },
      "sourcetype": "scx_mus:training",
      "index": "'"$INDEX"'"
    }' > /dev/null

  COUNT=$((COUNT + 1))
  if [ $((COUNT % 20)) -eq 0 ]; then
    echo "  [$COUNT] events sent..."
  fi

done < cluster-metrics.txt

echo ""
echo "🦆 Done! Sent $COUNT events to Splunk."
echo ""
echo "Now train the model in Splunk Search & Reporting:"
echo ""
echo '  index="scx_mus_metrics" sourcetype="scx_mus:training"'
echo '  | table dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation priority'
echo '  | fit RandomForestClassifier priority from dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation into scx_mus_prioritizer'
