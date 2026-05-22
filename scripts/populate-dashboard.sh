#!/bin/bash
# =============================================================================
# Populate QUACK Splunk Dashboard with realistic demo data
# Sends pod metrics, scheduler metrics, and AI decisions for all services
# =============================================================================

HEC_URL="http://localhost:8088/services/collector"
HEC_TOKEN="${SPLUNK_HEC_TOKEN:-696d7d69-daab-4429-8a56-f099959069a7}"
INDEX="scx_mus_metrics"
ROUNDS="${1:-30}"

echo "🦆 Populating dashboard with $ROUNDS rounds of data..."

for i in $(seq 1 $ROUNDS); do
  # Pod metrics for all 3 services
  for pod in redis-target nginx-api grpc-service; do
    CPU=$((20 + RANDOM % 70))
    LAT=$(echo "scale=2; $((RANDOM % 300)) / 100" | bc)
    NET=$((10000 + RANDOM % 90000))
    curl -s "$HEC_URL" \
      -H "Authorization: Splunk $HEC_TOKEN" \
      -d '{"event":{"pod_name":"'$pod'","cpu_usage_pct":'$CPU',"net_bytes_in":'$NET',"net_bytes_out":'$((NET/2))',"latency_p95_ms":'$LAT',"timestamp":"'$(date -u +%Y-%m-%dT%H:%M:%SZ)'"},"sourcetype":"scx_mus:pod_metrics","index":"'$INDEX'"}' > /dev/null
  done

  # Scheduler metrics (dispatch latency, vruntime, queue depth)
  curl -s "$HEC_URL" \
    -H "Authorization: Splunk $HEC_TOKEN" \
    -d '{"event":{"dispatch_latency_us":{"1234":'$((30 + RANDOM % 50))',"5678":'$((80 + RANDOM % 100))'},"vruntime_dist":{"1234":'$((500000 + RANDOM % 500000))',"5678":'$((2000000 + RANDOM % 2000000))'},"queue_depth":'$((2 + RANDOM % 5))',"timestamp":"'$(date -u +%Y-%m-%dT%H:%M:%SZ)'"},"sourcetype":"scx_mus:scheduler","index":"'$INDEX'"}' > /dev/null

  # AI decisions (rotating between services)
  PODS=("redis-target" "nginx-api" "grpc-service")
  POD=${PODS[$((i % 3))]}
  curl -s "$HEC_URL" \
    -H "Authorization: Splunk $HEC_TOKEN" \
    -d '{"event":{"selected_pods":[{"pod_name":"'$POD'","cgroup_id":'$((RANDOM))',"score":0.'$((80 + RANDOM % 19))'}],"confidence_score":0.'$((85 + RANDOM % 14))',"reasoning":"AITK model detects '$POD' latency degrading - shifting priority","scoring_mode":"aitk","model_version":"1.0","applied":true,"signals":{"latency_score":0.'$((30 + RANDOM % 60))',"cpu_score":0.'$((20 + RANDOM % 70))',"network_score":0.'$((10 + RANDOM % 50))',"request_lat_score":0.'$((25 + RANDOM % 65))'},"timestamp":"'$(date -u +%Y-%m-%dT%H:%M:%SZ)'"},"sourcetype":"scx_mus:decision","index":"'$INDEX'"}' > /dev/null

  sleep 2
  [ $((i % 10)) -eq 0 ] && echo "  [$i/$ROUNDS] rounds sent..."
done

echo ""
echo "🦆 Done! $ROUNDS rounds of data sent to Splunk."
echo "   Refresh the dashboard: http://localhost:8000/app/scx_mus_app/scx_mus_dashboard"
