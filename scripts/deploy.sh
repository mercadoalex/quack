#!/bin/bash
# =============================================================================
# QUACK EKS Deployment Script
# Automates steps 1-7: configure kubectl, deploy workloads, run benchmarks
# =============================================================================
set -e

# Configuration
AWS_PROFILE="${AWS_PROFILE:-experiment}"
AWS_REGION="${AWS_REGION:-us-east-2}"
CLUSTER_NAME="${CLUSTER_NAME:-quack-eks}"
SPLUNK_HEC_URL="${SPLUNK_HEC_URL:-}"
SPLUNK_HEC_TOKEN="${SPLUNK_HEC_TOKEN:-}"
SPLUNK_SEARCH_URL="${SPLUNK_SEARCH_URL:-}"
BENCHMARK_RUNS="${BENCHMARK_RUNS:-10}"

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m'

log() { echo -e "${GREEN}[QUACK]${NC} $1"; }
warn() { echo -e "${YELLOW}[WARN]${NC} $1"; }
error() { echo -e "${RED}[ERROR]${NC} $1"; exit 1; }

# =============================================================================
# Step 1: Configure kubectl
# =============================================================================
step1_configure_kubectl() {
    log "Step 1: Configuring kubectl for EKS cluster..."
    aws eks update-kubeconfig \
        --region "$AWS_REGION" \
        --name "$CLUSTER_NAME" \
        --profile "$AWS_PROFILE"

    log "Waiting for nodes to be ready..."
    kubectl wait --for=condition=Ready nodes --all --timeout=300s

    log "Cluster nodes:"
    kubectl get nodes -o wide
}

# =============================================================================
# Step 2: Expose local Splunk via ngrok (instructions only)
# =============================================================================
step2_check_splunk() {
    log "Step 2: Checking Splunk connectivity..."

    if [ -z "$SPLUNK_HEC_URL" ]; then
        warn "SPLUNK_HEC_URL not set."
        echo ""
        echo "  If Splunk is running locally, start ngrok in another terminal:"
        echo "    ngrok http 8088"
        echo ""
        echo "  Then re-run this script with:"
        echo "    SPLUNK_HEC_URL=https://<ngrok-url>/services/collector \\"
        echo "    SPLUNK_HEC_TOKEN=<your-token> \\"
        echo "    SPLUNK_SEARCH_URL=https://<ngrok-url> \\"
        echo "    ./scripts/deploy.sh"
        echo ""
        error "Set SPLUNK_HEC_URL, SPLUNK_HEC_TOKEN, and SPLUNK_SEARCH_URL to continue."
    fi

    if [ -z "$SPLUNK_HEC_TOKEN" ]; then
        error "SPLUNK_HEC_TOKEN is required."
    fi

    if [ -z "$SPLUNK_SEARCH_URL" ]; then
        error "SPLUNK_SEARCH_URL is required."
    fi

    log "Splunk HEC URL: $SPLUNK_HEC_URL"
    log "Splunk connectivity configured."
}

# =============================================================================
# Step 3: Create namespace and secrets
# =============================================================================
step3_create_secrets() {
    log "Step 3: Creating namespace and Splunk secrets..."

    kubectl create namespace quack-system --dry-run=client -o yaml | kubectl apply -f -

    kubectl create secret generic quack-splunk-config \
        --namespace quack-system \
        --from-literal=SPLUNK_HEC_URL="$SPLUNK_HEC_URL" \
        --from-literal=SPLUNK_HEC_TOKEN="$SPLUNK_HEC_TOKEN" \
        --from-literal=SPLUNK_SEARCH_URL="$SPLUNK_SEARCH_URL" \
        --from-literal=SPLUNK_INDEX="scx_mus_metrics" \
        --dry-run=client -o yaml | kubectl apply -f -

    log "Secrets created in quack-system namespace."
}

# =============================================================================
# Step 4: Deploy workloads
# =============================================================================
step4_deploy_workloads() {
    log "Step 4: Deploying workloads..."

    # Deploy QUACK service (skip secret creation since we did it in step 3)
    kubectl apply -f manifests/quack-service.yaml

    # Deploy scheduler
    kubectl apply -f manifests/scheduler-daemonset.yaml

    # Deploy Redis benchmark target
    kubectl apply -f manifests/redis.yaml

    log "Workloads deployed. Waiting for pods to be ready..."
    kubectl wait --for=condition=Ready pods -l app=quack-service -n quack-system --timeout=120s 2>/dev/null || \
        warn "QUACK service pods not ready yet (may need scheduler-capable nodes)"

    kubectl wait --for=condition=Ready pods -l app=redis-target --timeout=120s 2>/dev/null || \
        warn "Redis pods not ready yet"

    log "Current pod status:"
    kubectl get pods -A
}

# =============================================================================
# Step 5: Verify deployment
# =============================================================================
step5_verify() {
    log "Step 5: Verifying deployment..."

    echo ""
    log "--- Pods ---"
    kubectl get pods -A

    echo ""
    log "--- Services ---"
    kubectl get svc -A

    echo ""
    log "--- Nodes ---"
    kubectl get nodes -o wide

    # Check QUACK service logs
    echo ""
    log "--- QUACK Service Logs (last 10 lines) ---"
    kubectl logs -n quack-system -l app=quack-service --tail=10 2>/dev/null || \
        warn "No QUACK service logs yet"
}

# =============================================================================
# Step 6: Deploy stress-noise (for benchmark comparison)
# =============================================================================
step6_deploy_stress() {
    log "Step 6: Deploying stress-noise workload for benchmark..."
    kubectl apply -f manifests/stress-noise.yaml

    kubectl wait --for=condition=Ready pods -l app=stress-noise --timeout=120s 2>/dev/null || \
        warn "Stress-noise pod not ready yet"

    log "Stress-noise deployed. CPU contention active."
}

# =============================================================================
# Step 7: Run benchmarks
# =============================================================================
step7_benchmark() {
    log "Step 7: Running Redis benchmarks..."

    # Get node IP for NodePort access
    NODE_IP=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="ExternalIP")].address}')
    if [ -z "$NODE_IP" ]; then
        NODE_IP=$(kubectl get nodes -o jsonpath='{.items[0].status.addresses[?(@.type=="InternalIP")].address}')
        warn "No external IP found, using internal IP: $NODE_IP"
        warn "Make sure your security group allows access from your IP to NodePort 30001"
    fi

    log "Target: $NODE_IP:30001"

    if ! command -v memtier_benchmark &> /dev/null; then
        warn "memtier_benchmark not installed. Install it with:"
        echo "  brew install memtier_benchmark"
        echo ""
        echo "  Or run manually:"
        echo "  memtier_benchmark -s $NODE_IP -p 30001 --protocol=redis --ratio=1:4 --data-size=128 --test-time=30 --threads=2 --clients=20"
        return
    fi

    log "Running $BENCHMARK_RUNS benchmark iterations..."
    for i in $(seq 1 "$BENCHMARK_RUNS"); do
        echo "--- Run $i/$BENCHMARK_RUNS ---"
        memtier_benchmark \
            -s "$NODE_IP" \
            -p 30001 \
            --protocol=redis \
            --ratio=1:4 \
            --data-size=128 \
            --test-time=30 \
            --threads=2 \
            --clients=20 \
            --hide-histogram 2>/dev/null | grep -E "Totals|Latency"
        echo ""
    done

    log "Benchmark complete!"
}

# =============================================================================
# Main
# =============================================================================
main() {
    echo "============================================="
    echo "  🦆 QUACK EKS Deployment"
    echo "============================================="
    echo ""

    step1_configure_kubectl
    step2_check_splunk
    step3_create_secrets
    step4_deploy_workloads
    step5_verify
    step6_deploy_stress
    step7_benchmark

    echo ""
    log "============================================="
    log "  🦆 Deployment complete!"
    log "============================================="
    echo ""
    log "Useful commands:"
    echo "  kubectl get pods -A"
    echo "  kubectl logs -n quack-system -l app=quack-service -f"
    echo "  kubectl delete -f manifests/stress-noise.yaml  # remove stress for baseline"
}

# Allow running individual steps
if [ "$1" == "--step" ]; then
    case "$2" in
        1) step1_configure_kubectl ;;
        2) step2_check_splunk ;;
        3) step3_create_secrets ;;
        4) step4_deploy_workloads ;;
        5) step5_verify ;;
        6) step6_deploy_stress ;;
        7) step7_benchmark ;;
        *) error "Unknown step: $2. Use 1-7." ;;
    esac
else
    main
fi
