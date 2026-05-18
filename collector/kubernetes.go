package collector

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/patos-ufscar/ai-splunk-scheduler-priority/models"
	"k8s.io/client-go/kubernetes"
)

// PodMetricsReader defines the interface for reading pod metrics from Kubernetes.
type PodMetricsReader interface {
	Read(namespace string) ([]models.PodMetricsSnapshot, error)
}

// k8sPodMetricsReader reads pod metrics from the Kubernetes metrics-server API.
type k8sPodMetricsReader struct {
	clientset kubernetes.Interface
}

// NewK8sPodMetricsReader creates a new PodMetricsReader that queries the Kubernetes metrics API.
func NewK8sPodMetricsReader(clientset kubernetes.Interface) PodMetricsReader {
	return &k8sPodMetricsReader{
		clientset: clientset,
	}
}

// podMetricsResponse represents the response from the metrics-server API.
type podMetricsResponse struct {
	Items []podMetricsItem `json:"items"`
}

// podMetricsItem represents a single pod's metrics from the metrics-server.
type podMetricsItem struct {
	Metadata podMetadata      `json:"metadata"`
	Containers []containerMetrics `json:"containers"`
}

type podMetadata struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	UID       string `json:"uid"`
}

type containerMetrics struct {
	Name  string           `json:"name"`
	Usage resourceUsage    `json:"usage"`
}

type resourceUsage struct {
	CPU    string `json:"cpu"`
	Memory string `json:"memory"`
}

// Read queries the metrics-server API for pod metrics in the given namespace.
// Returns a slice of PodMetricsSnapshot with current timestamp.
// On API failure, returns an empty slice and logs the error.
func (r *k8sPodMetricsReader) Read(namespace string) ([]models.PodMetricsSnapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Query the metrics-server API via the Kubernetes API server
	data, err := r.clientset.Discovery().RESTClient().
		Get().
		AbsPath(fmt.Sprintf("/apis/metrics.k8s.io/v1beta1/namespaces/%s/pods", namespace)).
		DoRaw(ctx)
	if err != nil {
		log.Printf("failed to query metrics-server for namespace %s: %v", namespace, err)
		return []models.PodMetricsSnapshot{}, nil
	}

	var metricsResp podMetricsResponse
	if err := json.Unmarshal(data, &metricsResp); err != nil {
		log.Printf("failed to parse metrics-server response: %v", err)
		return []models.PodMetricsSnapshot{}, nil
	}

	now := time.Now()
	snapshots := make([]models.PodMetricsSnapshot, 0, len(metricsResp.Items))

	for _, item := range metricsResp.Items {
		cpuUsagePct := calculateCPUPercentage(item.Containers)
		cgroupID := podUIDToCgroupID(item.Metadata.UID)

		snapshot := models.PodMetricsSnapshot{
			Timestamp:    now,
			PodName:      item.Metadata.Name,
			Namespace:    item.Metadata.Namespace,
			CgroupID:     cgroupID,
			CPUUsagePct:  cpuUsagePct,
			NetBytesIn:   0, // Would come from prometheus/custom metrics in production
			NetBytesOut:  0, // Would come from prometheus/custom metrics in production
			LatencyP50ms: 0, // Would come from prometheus/custom metrics in production
			LatencyP95ms: 0, // Would come from prometheus/custom metrics in production
			LatencyP99ms: 0, // Would come from prometheus/custom metrics in production
		}
		snapshots = append(snapshots, snapshot)
	}

	return snapshots, nil
}

// calculateCPUPercentage sums CPU usage across all containers in a pod.
// CPU values from metrics-server are in nanocores (e.g., "250m" = 250 millicores = 25%).
func calculateCPUPercentage(containers []containerMetrics) float64 {
	var totalMillicores float64
	for _, c := range containers {
		totalMillicores += parseCPUMillicores(c.Usage.CPU)
	}
	// Convert millicores to percentage (1000m = 100%)
	return totalMillicores / 10.0
}

// parseCPUMillicores parses a Kubernetes CPU quantity string into millicores.
// Supports formats like "250m" (millicores) and "1" (cores).
func parseCPUMillicores(cpu string) float64 {
	if cpu == "" {
		return 0
	}

	if cpu[len(cpu)-1] == 'm' {
		// Already in millicores
		var val float64
		fmt.Sscanf(cpu[:len(cpu)-1], "%f", &val)
		return val
	}

	if cpu[len(cpu)-1] == 'n' {
		// Nanocores
		var val float64
		fmt.Sscanf(cpu[:len(cpu)-1], "%f", &val)
		return val / 1_000_000.0
	}

	// Assume whole cores
	var val float64
	fmt.Sscanf(cpu, "%f", &val)
	return val * 1000
}

// podUIDToCgroupID generates a cgroup ID placeholder from a pod UID.
// For the hackathon, we use a hash of the pod UID as the cgroup ID.
func podUIDToCgroupID(uid string) uint64 {
	if uid == "" {
		return 0
	}
	// Simple FNV-like hash of the UID string
	var hash uint64
	for i := 0; i < len(uid); i++ {
		hash ^= uint64(uid[i])
		hash *= 1099511628211
	}
	// Ensure we use big-endian byte order for consistency
	buf := make([]byte, 8)
	binary.BigEndian.PutUint64(buf, hash)
	return binary.BigEndian.Uint64(buf)
}
