package monitor

import (
	"testing"
	"time"
)

func TestBuildDockerSnapshotFromTelegrafPoints(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	series := map[string][]MetricPoint{
		"docker": {
			{Time: now, Field: "n_containers", Value: 2.0},
			{Time: now, Field: "n_containers_running", Value: 1.0},
			{Time: now, Field: "n_containers_stopped", Value: 1.0},
			{Time: now, Field: "n_images", Value: 3.0},
		},
		"docker_container_cpu": {
			{Time: now, Field: "usage_percent", Value: 90.0, Tags: map[string]any{"container_name": "web", "cpu": "cpu0"}},
			{Time: now, Field: "usage_percent", Value: 12.5, Tags: map[string]any{"container_name": "web", "cpu": "cpu-total", "container_image": "nginx", "container_version": "latest"}},
		},
		"docker_container_mem": {
			{Time: now, Field: "usage", Value: 1048576.0, Tags: map[string]any{"container_name": "web"}},
			{Time: now, Field: "usage_percent", Value: 1.5, Tags: map[string]any{"container_name": "web"}},
		},
		"docker_container_status": {
			{Time: now, Field: "container_id", Value: "abc123", Tags: map[string]any{"container_name": "web", "container_status": "running", "container_image": "nginx", "container_version": "latest"}},
			{Time: now, Field: "restart_count", Value: 2.0, Tags: map[string]any{"container_name": "web", "container_status": "running"}},
			{Time: now, Field: "container_id", Value: "def456", Tags: map[string]any{"container_name": "job", "container_status": "exited"}},
		},
		"docker_disk_usage": {
			{Time: now, Field: "size", Value: 10.0, Tags: map[string]any{"volume_name": "grafana-data"}},
			{Time: now, Field: "size", Value: 20.0, Tags: map[string]any{"volume_name": "mysql-data"}},
			{Time: now, Field: "size", Value: 20.0, Tags: map[string]any{"volume_name": "mysql-data"}},
		},
	}

	snap := buildDockerSnapshot(series)
	if snap.Summary.TotalContainers != 2 || snap.Summary.RunningContainers != 1 || snap.Summary.TotalImages != 3 {
		t.Fatalf("summary = %+v", snap.Summary)
	}
	if snap.Summary.TotalVolumes != 2 {
		t.Fatalf("volumes = %d, want 2", snap.Summary.TotalVolumes)
	}
	if len(snap.Containers) != 2 {
		t.Fatalf("containers = %d, want 2", len(snap.Containers))
	}
	web := snap.Containers[1]
	if web.Name != "web" || web.ID != "abc123" || web.State != "running" || web.Image != "nginx:latest" {
		t.Fatalf("web = %+v", web)
	}
	if web.CPUUsage != 12.5 || web.MemPercent != 1.5 || web.Restarts != 2 {
		t.Fatalf("web metrics = %+v", web)
	}
}
