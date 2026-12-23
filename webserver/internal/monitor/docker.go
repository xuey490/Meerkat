package monitor

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// DockerSnapshot 是 Docker 状态的当前值快照。
type DockerSnapshot struct {
	// Summary Docker 主机级汇总统计。
	Summary DockerSummary `json:"summary"`
	// Containers 各容器的最新资源使用，按名称升序。
	Containers []DockerContainerStat `json:"containers"`
	// CollectedAt 快照生成时间（UTC）。
	CollectedAt time.Time `json:"collectedAt"`
}

// DockerSummary 是 Docker 守护进程级别的汇总计数。
type DockerSummary struct {
	// TotalContainers 容器总数。
	TotalContainers int `json:"totalContainers"`
	// RunningContainers 运行中容器数。
	RunningContainers int `json:"runningContainers"`
	// PausedContainers 暂停容器数。
	PausedContainers int `json:"pausedContainers"`
	// StoppedContainers 停止容器数。
	StoppedContainers int `json:"stoppedContainers"`
	// TotalImages 镜像总数。
	TotalImages int `json:"totalImages"`
	// TotalNetworks 网络总数。
	TotalNetworks int `json:"totalNetworks"`
	// TotalVolumes 卷总数。
	TotalVolumes int `json:"totalVolumes"`
}

// DockerContainerStat 是单个容器的最新资源使用。
type DockerContainerStat struct {
	// ID 容器 ID（来自 docker_container_status 的 container_id 字段）。
	ID string `json:"id"`
	// Name 容器名。
	Name string `json:"name"`
	// Image 镜像名。
	Image string `json:"image"`
	// State 容器状态（来自 docker_container_status 的 container_status 标签）。
	State string `json:"state"`
	// CPUUsage CPU 使用率（百分比）。
	CPUUsage float64 `json:"cpuUsage"`
	// MemUsage 内存使用量（字节）。
	MemUsage float64 `json:"memUsage"`
	// MemLimit 内存限制（字节）。
	MemLimit float64 `json:"memLimit"`
	// MemPercent 内存使用率（百分比）。
	MemPercent float64 `json:"memPercent"`
	// NetRx 网络接收速率（字节/秒）。
	NetRx float64 `json:"netRx"`
	// NetTx 网络发送速率（字节/秒）。
	NetTx float64 `json:"netTx"`
	// BlkioRead 块设备读取速率（字节/秒）。
	BlkioRead float64 `json:"blkioRead"`
	// BlkioWrite 块设备写入速率（字节/秒）。
	BlkioWrite float64 `json:"blkioWrite"`
	// Restarts 重启次数。
	Restarts float64 `json:"restarts"`
}

// dockerMeasurements 是 Docker 快照需要查询的 InfluxDB measurement 列表。
var dockerMeasurements = []string{
	"docker",
	"docker_container_cpu",
	"docker_container_mem",
	"docker_container_net",
	"docker_container_blkio",
	"docker_container_status",
	"docker_disk_usage",
}

// DockerSnapshot 查询指定 Agent 的 Docker 状态快照。
//
// 参数 Parameters:
//   - agentID (string): 服务器 ID。
//
// 返回 Returns:
//   - snapshot (DockerSnapshot): Docker 快照；无 Docker 数据时返回零值结构。
//   - err (error): 资产不存在返回 gorm.ErrRecordNotFound；InfluxDB 不可用返回 ErrInfluxUnavailable。
func (s *Service) DockerSnapshot(agentID string) (DockerSnapshot, error) {
	snapshot, _, err := s.DockerMetricsSnapshot(agentID)
	return snapshot, err
}

// DockerMetricsSnapshot 从 Telegraf 写入 InfluxDB 的 docker* measurement 组装快照。
//
// 参数 Parameters:
//   - agentID (string): 服务器 ID。
//
// 返回 Returns:
//   - snapshot (DockerSnapshot): 窗口内的最新 Docker 指标。
//   - usable (bool): 近 3 分钟内是否有 docker 或 docker_container_status 点；没有则应降级到实时采集。
//   - err (error): 资产不存在或 InfluxDB 不可用。
func (s *Service) DockerMetricsSnapshot(agentID string) (DockerSnapshot, bool, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" || agentID == "undefined" || agentID == "null" {
		return DockerSnapshot{}, false, ErrInvalidAgent
	}
	var agent Agent
	if err := s.db.First(&agent, "id = ?", agentID).Error; err != nil {
		return DockerSnapshot{}, false, err
	}
	if s.influx == nil {
		return DockerSnapshot{}, false, ErrInfluxUnavailable
	}

	series := make(map[string][]MetricPoint, len(dockerMeasurements))
	var (
		mutex    sync.Mutex
		wait     sync.WaitGroup
		failures int
		lastErr  error
	)
	for _, measurement := range dockerMeasurements {
		wait.Add(1)
		go func(name string) {
			defer wait.Done()
			points, err := s.Metrics(MetricQuery{
				Measurement: name,
				AgentID:     agentID,
				Start:       snapshotLookback,
				Limit:       snapshotLimit,
			})
			if err != nil {
				logSnapshotQueryFailure(name, agentID, err)
				mutex.Lock()
				failures++
				lastErr = err
				mutex.Unlock()
				return
			}
			mutex.Lock()
			series[name] = points
			mutex.Unlock()
		}(measurement)
	}
	wait.Wait()
	if failures == len(dockerMeasurements) && lastErr != nil {
		return DockerSnapshot{}, false, lastErr
	}
	usable := len(series["docker"]) > 0 || len(series["docker_container_status"]) > 0
	return buildDockerSnapshot(series), usable, nil
}

// buildDockerSnapshot 把原始数据点换算为 Docker 快照。
func buildDockerSnapshot(series map[string][]MetricPoint) DockerSnapshot {
	collectedAt := latestPointTime(series["docker"], series["docker_container_status"])
	if collectedAt.IsZero() {
		collectedAt = time.Now().UTC()
	}
	return DockerSnapshot{
		Summary:     fillDockerInventory(buildDockerSummary(series["docker"]), series["docker_disk_usage"]),
		Containers:  buildDockerContainerStats(series),
		CollectedAt: collectedAt,
	}
}

// buildDockerSummary 汇总 Docker 守护进程级别的计数。
func buildDockerSummary(points []MetricPoint) DockerSummary {
	var s DockerSummary
	if total, ok := latestValue(points, "n_containers"); ok {
		s.TotalContainers = int(total)
	}
	if running, ok := latestValue(points, "n_containers_running"); ok {
		s.RunningContainers = int(running)
	}
	if paused, ok := latestValue(points, "n_containers_paused"); ok {
		s.PausedContainers = int(paused)
	}
	if stopped, ok := latestValue(points, "n_containers_stopped"); ok {
		s.StoppedContainers = int(stopped)
	}
	if images, ok := latestValue(points, "n_images"); ok {
		s.TotalImages = int(images)
	}
	if networks, ok := latestValue(points, "n_networks"); ok {
		s.TotalNetworks = int(networks)
	}
	if volumes, ok := latestValue(points, "n_volumes"); ok {
		s.TotalVolumes = int(volumes)
	}
	return s
}

// fillDockerInventory 用 docker_disk_usage 补齐 Telegraf 不直接给出的卷数量。
// 网络数量官方插件不上报，保持 0，由上层按需再补。
func fillDockerInventory(summary DockerSummary, diskPoints []MetricPoint) DockerSummary {
	if summary.TotalVolumes > 0 {
		return summary
	}
	seen := make(map[string]bool)
	for _, point := range diskPoints {
		name := tagValue(point, "volume_name")
		if name != "" {
			seen[name] = true
		}
	}
	summary.TotalVolumes = len(seen)
	return summary
}

// buildDockerContainerStats 汇总各容器的最新资源使用。
func buildDockerContainerStats(series map[string][]MetricPoint) []DockerContainerStat {
	cpuPoints := series["docker_container_cpu"]
	memPoints := series["docker_container_mem"]
	netPoints := series["docker_container_net"]
	blkioPoints := series["docker_container_blkio"]
	statusPoints := series["docker_container_status"]

	// 收集所有出现过的容器名称。
	names := containerNames(cpuPoints, memPoints, netPoints, blkioPoints, statusPoints)

	stats := make([]DockerContainerStat, 0, len(names))
	for _, name := range names {
		stat := DockerContainerStat{Name: name}

		// CPU：优先 cpu-total，避免 per-cpu 序列把使用率算偏。
		cpuScoped := filterTag(cpuPoints, "container_name", name)
		cpuTotal := filterTag(cpuScoped, "cpu", "cpu-total")
		if len(cpuTotal) == 0 {
			cpuTotal = cpuScoped
		}
		if v, ok := latestValue(cpuTotal, "usage_percent"); ok {
			stat.CPUUsage = clampPercent(v)
		}

		// Memory
		memScoped := filterTag(memPoints, "container_name", name)
		if v, ok := latestValue(memScoped, "usage"); ok {
			stat.MemUsage = v
		}
		if v, ok := latestValue(memScoped, "limit"); ok && v > 0 {
			stat.MemLimit = v
		}
		if v, ok := latestValue(memScoped, "usage_percent"); ok {
			stat.MemPercent = clampPercent(v)
		} else if stat.MemLimit > 0 {
			stat.MemPercent = clampPercent(stat.MemUsage / stat.MemLimit * 100)
		}

		// Network 速率（字节/秒）
		netScoped := filterTag(netPoints, "container_name", name)
		rxRates := rateByTag(netScoped, "rx_bytes", "network")
		txRates := rateByTag(netScoped, "tx_bytes", "network")
		for _, v := range rxRates {
			stat.NetRx += v
		}
		for _, v := range txRates {
			stat.NetTx += v
		}

		// BlkIO 速率（字节/秒）
		blkioScoped := filterTag(blkioPoints, "container_name", name)
		readRates := rateByTag(blkioScoped, "io_service_bytes_recursive_read", "device")
		writeRates := rateByTag(blkioScoped, "io_service_bytes_recursive_write", "device")
		for _, v := range readRates {
			stat.BlkioRead += v
		}
		for _, v := range writeRates {
			stat.BlkioWrite += v
		}

		// Status
		statusScoped := filterTag(statusPoints, "container_name", name)
		if v, ok := latestValue(statusScoped, "restart_count"); ok {
			stat.Restarts = v
		} else if v, ok := latestValue(statusScoped, "restarts"); ok {
			stat.Restarts = v
		}
		stat.ID = latestString(statusScoped, "container_id")
		if stat.ID == "" {
			stat.ID = latestString(cpuScoped, "container_id")
		}
		// 状态取最新点的 container_status 标签
		if len(statusScoped) > 0 {
			latest := statusScoped[0]
			for _, p := range statusScoped {
				if p.Time.After(latest.Time) {
					latest = p
				}
			}
			if s, ok := latest.Tags["container_status"].(string); ok && s != "" {
				stat.State = s
			}
		}
		if stat.State == "" {
			stat.State = firstContainerStatus(cpuScoped, memScoped)
		}
		// 镜像名取 mem 或 cpu 点的 container_image 标签
		stat.Image = firstContainerImage(statusScoped, cpuScoped, memScoped)

		stats = append(stats, stat)
	}

	sort.Slice(stats, func(i, j int) bool {
		return stats[i].Name < stats[j].Name
	})
	return stats
}

// containerNames 从多组数据点中提取所有容器名称（去重、升序）。
func containerNames(pointGroups ...[]MetricPoint) []string {
	seen := make(map[string]bool)
	for _, points := range pointGroups {
		for _, p := range points {
			name := tagValue(p, "container_name")
			if name != "" {
				seen[name] = true
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// firstContainerImage 从数据点中读取 container_image 标签的首个非空值。
func firstContainerImage(pointGroups ...[]MetricPoint) string {
	for _, points := range pointGroups {
		for _, p := range points {
			img := tagValue(p, "container_image")
			if img == "" {
				continue
			}
			version := tagValue(p, "container_version")
			if version != "" && version != "unknown" && !strings.Contains(img, ":") {
				return img + ":" + version
			}
			return img
		}
	}
	return ""
}

// firstContainerStatus 从数据点标签读取 container_status。
func firstContainerStatus(pointGroups ...[]MetricPoint) string {
	for _, points := range pointGroups {
		for _, p := range points {
			if status := tagValue(p, "container_status"); status != "" {
				return status
			}
		}
	}
	return ""
}

// latestString 取指定字段最新的字符串值。container_id 是字符串字段，不能走 latestValue。
func latestString(points []MetricPoint, field string) string {
	var latestAt time.Time
	value := ""
	for _, point := range points {
		if point.Field != field || point.Value == nil {
			continue
		}
		text := strings.TrimSpace(fmt.Sprint(point.Value))
		if text == "" {
			continue
		}
		if value == "" || point.Time.After(latestAt) {
			latestAt = point.Time
			value = text
		}
	}
	return value
}

// latestPointTime 取多组数据点里最晚的时间，作为快照采集时间。
func latestPointTime(pointGroups ...[]MetricPoint) time.Time {
	var latest time.Time
	for _, points := range pointGroups {
		for _, point := range points {
			if point.Time.After(latest) {
				latest = point.Time
			}
		}
	}
	return latest
}
