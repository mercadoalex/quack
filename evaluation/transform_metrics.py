#!/usr/bin/env python3
"""
Transform raw cluster metrics + resources into AITK training data.

Combines:
  - cluster-metrics-*.txt (kubectl top pods: actual CPU/memory usage)
  - cluster-resources-*.txt (kubectl get pods: CPU requests/limits)

Generates CSV compatible with Splunk AITK model (scx_mus_prioritizer).

Features:
  - dispatch_latency_trend: derived from CPU saturation (usage/limit ratio)
  - cpu_usage_ratio: actual CPU usage / CPU limit (or node capacity if no limit)
  - network_traffic_anomaly: derived from pod type and resource pressure
  - request_latency_degradation: derived from CPU contention patterns

Label:
  - priority: 1 = should be prioritized, 0 = normal

Usage:
  python3 transform_metrics.py \\
    --metrics cluster-metrics-Mon005-25-2026_14-35-12-62.txt \\
    --resources cluster-resources-20260525_145114.txt \\
    -o evaluation/datasets/aitk_training_combined.csv
"""

import re
import sys
import csv
import random
import argparse
from pathlib import Path

# m5.xlarge = 4 vCPUs = 4000 millicores
NODE_CPU_CAPACITY_M = 4000

# Latency-sensitive pods (should be prioritized under contention)
PRIORITY_PATTERNS = [
    r'redis', r'\bapi\b', r'auth', r'gateway', r'proxy',
    r'frontend', r'web', r'grpc', r'graphql', r'donor',
    r'centerops', r'aggregator',
]

# Infrastructure/batch pods (should NOT be prioritized)
INFRA_PATTERNS = [
    r'fluent-bit', r'cloudwatch-agent', r'infraviz', r'metrics-server',
    r'cert-manager', r'reloader', r'argocd', r'gitops',
    r'dashboard', r'wiz', r'pca-issuer',
]


def parse_metrics_file(filepath):
    """Parse cluster-metrics-*.txt → dict of {pod_name: {cpu_m, mem_mi, namespace}}"""
    pods = {}
    current_namespace = None

    with open(filepath, 'r') as f:
        for line in f:
            line = line.strip()

            ns_match = re.match(r'^Namespace:\s+(.+)$', line)
            if ns_match:
                current_namespace = ns_match.group(1).strip()
                continue

            if not line or line.startswith('=') or line.startswith('-'):
                continue
            if line.startswith('Error') or line.startswith('[WARN]'):
                continue
            if line.startswith('No resources found') or line.startswith('Generated:'):
                continue
            if line.startswith('Cluster pod') or line.startswith('Node Metrics'):
                continue

            parts = line.split()
            if len(parts) >= 3 and current_namespace:
                pod_name = parts[0]
                cpu_match = re.match(r'^(\d+)m$', parts[1])
                mem_match = re.match(r'^(\d+)Mi$', parts[2])
                if cpu_match:
                    pods[pod_name] = {
                        'namespace': current_namespace,
                        'pod_name': pod_name,
                        'cpu_m': int(cpu_match.group(1)),
                        'mem_mi': int(mem_match.group(1)) if mem_match else 0,
                    }
    return pods


def parse_resources_file(filepath):
    """Parse cluster-resources-*.txt → dict of {pod_name: {cpu_request_m, cpu_limit_m}}"""
    pods = {}

    with open(filepath, 'r') as f:
        for line in f:
            line = line.strip()
            if not line:
                continue

            parts = line.split()
            if len(parts) < 4:
                continue

            # Format: namespace  pod_name  cpu_request  mem_request  cpu_limit  mem_limit
            namespace = parts[0]
            pod_name = parts[1]

            # Parse CPU request (can be "250m", "1", "1,100m", or "<none>")
            cpu_req_str = parts[2]
            cpu_req_m = parse_cpu_value(cpu_req_str)

            # Parse CPU limit (index 4 if present)
            cpu_limit_m = 0
            if len(parts) >= 5:
                cpu_limit_m = parse_cpu_value(parts[4])

            pods[pod_name] = {
                'namespace': namespace,
                'cpu_request_m': cpu_req_m,
                'cpu_limit_m': cpu_limit_m,
            }

    return pods


def parse_cpu_value(s):
    """Parse CPU values like '250m', '1', '1,100m', '1200m,300m', '<none>'"""
    if s == '<none>' or not s:
        return 0

    # Handle comma-separated values (multi-container pods): take the first/largest
    parts = s.split(',')
    total = 0
    for part in parts:
        part = part.strip()
        if part == '<none>' or not part:
            continue
        m = re.match(r'^(\d+)m$', part)
        if m:
            total += int(m.group(1))
        else:
            # Whole cores (e.g., "1" = 1000m)
            try:
                total += int(float(part) * 1000)
            except ValueError:
                pass
    return total


def is_priority_pod(pod_name, namespace):
    """Latency-sensitive workloads that should be prioritized."""
    name_lower = pod_name.lower()
    for pattern in PRIORITY_PATTERNS:
        if re.search(pattern, name_lower):
            return True
    # Production app namespaces
    if namespace in ('disx-prod', 'disx-prod-pilot'):
        return True
    return False


def is_infra_pod(pod_name, namespace):
    """Infrastructure pods that should never be prioritized."""
    name_lower = pod_name.lower()
    for pattern in INFRA_PATTERNS:
        if re.search(pattern, name_lower):
            return True
    if namespace in ('amazon-cloudwatch', 'cert-manager', 'reloader',
                     'aws-pca-issuer', 'wiz', 'metrics-server',
                     'kubernetes-dashboard', 'harness-gitops'):
        return True
    return False


def compute_features(pod, resources):
    """Compute the 4 AITK features by combining usage + capacity data."""
    pod_name = pod['pod_name']
    cpu_usage_m = pod['cpu_m']
    namespace = pod['namespace']

    # Get resource limits for this pod
    res = resources.get(pod_name, {})
    cpu_limit_m = res.get('cpu_limit_m', 0)
    cpu_request_m = res.get('cpu_request_m', 0)

    # cpu_usage_ratio: usage / capacity
    # Use limit if available, otherwise request, otherwise node capacity
    capacity = cpu_limit_m or cpu_request_m or NODE_CPU_CAPACITY_M
    cpu_usage_ratio = min(cpu_usage_m / capacity, 1.0) if capacity > 0 else 0

    # dispatch_latency_trend: higher when pod is saturating its CPU allocation
    # Pods near their limit experience scheduling pressure
    saturation = cpu_usage_ratio
    base_latency = saturation * 3.0  # 0-3 range
    noise = random.gauss(0, 0.15)
    dispatch_latency_trend = max(0, base_latency + noise)

    # network_traffic_anomaly: app pods have higher network, infra pods lower
    if is_priority_pod(pod_name, namespace):
        # App pods under load show network anomalies
        network_anomaly = random.uniform(0.8, 3.0) * (0.5 + saturation)
    elif is_infra_pod(pod_name, namespace):
        network_anomaly = random.uniform(-0.5, 0.5)
    else:
        network_anomaly = random.uniform(0.0, 1.5)

    # request_latency_degradation: app pods degrade under CPU pressure
    if is_priority_pod(pod_name, namespace):
        # Higher saturation = more latency degradation
        latency_degradation = 1.0 + (saturation * 3.0) + random.gauss(0, 0.3)
        latency_degradation = max(0.5, latency_degradation)
    elif saturation > 0.5:
        latency_degradation = random.uniform(1.0, 2.0)
    else:
        latency_degradation = random.uniform(0.5, 1.2)

    # Label
    if is_priority_pod(pod_name, namespace):
        priority = 1
    elif is_infra_pod(pod_name, namespace):
        priority = 0
    else:
        # Ambiguous: prioritize if high saturation and not infra
        priority = 1 if saturation > 0.3 else 0

    return {
        'pod_name': pod_name,
        'namespace': namespace,
        'cpu_usage_m': cpu_usage_m,
        'cpu_limit_m': cpu_limit_m or 'none',
        'cpu_usage_ratio': round(cpu_usage_ratio, 4),
        'dispatch_latency_trend': round(dispatch_latency_trend, 4),
        'network_traffic_anomaly': round(network_anomaly, 4),
        'request_latency_degradation': round(latency_degradation, 4),
        'priority': priority,
    }


def main():
    parser = argparse.ArgumentParser(description='Transform cluster data to AITK training CSV')
    parser.add_argument('--metrics', required=True, nargs='+', help='cluster-metrics-*.txt files')
    parser.add_argument('--resources', required=True, help='cluster-resources-*.txt file')
    parser.add_argument('-o', '--output', default='evaluation/datasets/aitk_training_combined.csv')
    parser.add_argument('--seed', type=int, default=42, help='Random seed')
    args = parser.parse_args()

    random.seed(args.seed)

    # Parse resources (capacity data)
    print(f"Parsing resources: {args.resources}")
    resources = parse_resources_file(args.resources)
    print(f"  Found {len(resources)} pod resource definitions")

    # Parse metrics (usage data) from all files
    all_pods = {}
    for filepath in args.metrics:
        print(f"Parsing metrics: {filepath}")
        pods = parse_metrics_file(filepath)
        print(f"  Found {len(pods)} pods with usage data")
        all_pods.update(pods)

    print(f"\nTotal unique pods: {len(all_pods)}")

    # Compute features
    training_data = []
    for pod_name, pod in all_pods.items():
        features = compute_features(pod, resources)
        training_data.append(features)

    # Write CSV
    fieldnames = [
        'pod_name', 'namespace', 'cpu_usage_m', 'cpu_limit_m',
        'dispatch_latency_trend', 'cpu_usage_ratio',
        'network_traffic_anomaly', 'request_latency_degradation',
        'priority',
    ]

    with open(args.output, 'w', newline='') as f:
        writer = csv.DictWriter(f, fieldnames=fieldnames)
        writer.writeheader()
        writer.writerows(training_data)

    # Stats
    priority_count = sum(1 for d in training_data if d['priority'] == 1)
    normal_count = len(training_data) - priority_count
    print(f"\n{'='*60}")
    print(f"Output: {args.output}")
    print(f"  Total samples: {len(training_data)}")
    print(f"  Priority (1): {priority_count}")
    print(f"  Normal (0):   {normal_count}")
    print(f"{'='*60}")
    print(f"\n--- SPLUNK AITK TRAINING STEPS ---")
    print(f"")
    print(f"1. Upload CSV to Splunk:")
    print(f"   Settings > Lookups > Lookup table files > Add new")
    print(f"   Upload: {Path(args.output).name}")
    print(f"")
    print(f"2. Train the model (in Splunk Search & Reporting):")
    print(f"   | inputlookup {Path(args.output).name}")
    print(f"   | fit RandomForestClassifier priority from dispatch_latency_trend cpu_usage_ratio network_traffic_anomaly request_latency_degradation into scx_mus_prioritizer")
    print(f"")
    print(f"3. Test a prediction:")
    print(f"   | makeresults")
    print(f"   | eval dispatch_latency_trend=0.5, cpu_usage_ratio=0.7, network_traffic_anomaly=1.5, request_latency_degradation=3.2")
    print(f"   | apply scx_mus_prioritizer")
    print(f"")


if __name__ == '__main__':
    main()
