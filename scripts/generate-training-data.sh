#!/bin/bash
# =============================================================================
# Generate synthetic training data for the scx_mus_prioritizer model
# Simulates pod metrics + correct priority decisions for model training
# =============================================================================

HEC_URL="http://localhost:8088/services/collector"
HEC_TOKEN="${SPLUNK_HEC_TOKEN:-696d7d69-daab-4429-8a56-f099959069a7}"
INDEX="scx_mus_metrics"
SAMPLES=200

echo "🦆 Generating $SAMPLES training samples for scx_mus_prioritizer..."

for i in $(seq 1 $SAMPLES); do
  # Simulate different scenarios
  SCENARIO=$((RANDOM % 4))

  case $SCENARIO in
    0)
      # High contention: Redis needs priority (correct decision = prioritize redis)
      REDIS_CPU=$(echo "scale=1; 30 + $RANDOM % 40" | bc)
      REDIS_LAT=$(echo "scale=2; 0.5 + $RANDOM % 300 / 100" | bc)
      REDIS_NET=$((20000 + RANDOM % 80000))
      STRESS_CPU=$(echo "scale=1; 80 + $RANDOM % 20" | bc)
      PRIORITY="redis-target"
      CONFIDENCE=$(echo "scale=2; 0.85 + $RANDOM % 15 / 100" | bc)
      LATENCY_TREND=$(echo "scale=3; 0.1 + $RANDOM % 500 / 1000" | bc)
      ;;
    1)
      # Low contention: No priority needed
      REDIS_CPU=$(echo "scale=1; 5 + $RANDOM % 15" | bc)
      REDIS_LAT=$(echo "scale=2; 0.1 + $RANDOM % 30 / 100" | bc)
      REDIS_NET=$((5000 + RANDOM % 20000))
      STRESS_CPU=$(echo "scale=1; 10 + $RANDOM % 30" | bc)
      PRIORITY="none"
      CONFIDENCE=$(echo "scale=2; 0.3 + $RANDOM % 30 / 100" | bc)
      LATENCY_TREND=$(echo "scale=3; -0.05 + $RANDOM % 100 / 1000" | bc)
      ;;
    2)
      # Spike: Redis latency degrading rapidly
      REDIS_CPU=$(echo "scale=1; 50 + $RANDOM % 30" | bc)
      REDIS_LAT=$(echo "scale=2; 2.0 + $RANDOM % 800 / 100" | bc)
      REDIS_NET=$((40000 + RANDOM % 60000))
      STRESS_CPU=$(echo "scale=1; 90 + $RANDOM % 10" | bc)
      PRIORITY="redis-target"
      CONFIDENCE=$(echo "scale=2; 0.90 + $RANDOM % 10 / 100" | bc)
      LATENCY_TREND=$(echo "scale=3; 0.5 + $RANDOM % 500 / 1000" | bc)
      ;;
    3)
      # Network anomaly on Redis
      REDIS_CPU=$(echo "scale=1; 20 + $RANDOM % 30" | bc)
      REDIS_LAT=$(echo "scale=2; 1.0 + $RANDOM % 200 / 100" | bc)
      REDIS_NET=$((100000 + RANDOM % 200000))
      STRESS_CPU=$(echo "scale=1; 70 + $RANDOM % 25" | bc)
      PRIORITY="redis-target"
      CONFIDENCE=$(echo "scale=2; 0.75 + $RANDOM % 20 / 100" | bc)
      LATENCY_TREND=$(echo "scale=3; 0.2 + $RANDOM % 300 / 1000" | bc)
      ;;
  esac

  # Calculate features as the model would see them
  CPU_RATIO=$(echo "scale=3; $REDIS_CPU / 100" | bc)
  NET_ANOMALY=$(echo "scale=3; ($REDIS_NET - 50000) / 30000" | bc)
  LAT_DEGRADATION=$(echo "scale=3; $REDIS_LAT / 0.5" | bc)

  # Send training event (pod metrics + decision together)
  curl -s "$HEC_URL" \
    -H "Authorization: Splunk $HEC_TOKEN" \
    -d '{
      "event": {
        "pod_name": "redis-target",
        "dispatch_latency_trend": '$LATENCY_TREND',
        "cpu_usage_ratio": '$CPU_RATIO',
        "network_traffic_anomaly": '$NET_ANOMALY',
        "request_latency_degradation": '$LAT_DEGRADATION',
        "priority": "'$PRIORITY'",
        "confidence": '$CONFIDENCE',
        "timestamp": "'$(date -u +%Y-%m-%dT%H:%M:%SZ)'"
      },
      "sourcetype": "scx_mus:training",
      "index": "'$INDEX'"
    }' > /dev/null

  # Progress
  if [ $((i % 20)) -eq 0 ]; then
    echo "  [$i/$SAMPLES] samples sent..."
  fi
done

echo ""
echo "🦆 Training data generated! Now train the model in Splunk:"
echo ""
echo "  In Splunk Search & Reporting, run:"
echo ""
echo '  index="scx_mus_metrics" sourcetype="scx_mus:training"'
echo '  | table dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation priority'
echo '  | fit RandomForestClassifier priority from dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation into scx_mus_prioritizer'
echo ""
echo "  Then verify with:"
echo '  | summary scx_mus_prioritizer'
