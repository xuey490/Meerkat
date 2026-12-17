package resourcealert

import (
	"context"
	"sort"
	"time"
)

// CenterAgentID 是「中心侧业务事实」类指标使用的虚拟主机标识。
//
// 计划任务失败、备份失败是**中心平台自身**的事实，不属于任何一台被监控主机。
// 但告警模型是「按主机 + 指标去重」的，若把同一个计数复制给每台主机，
// 一次失败就会产生 N 条告警（N = 主机数）。用一个显式的虚拟主机承接，
// 既保持模型统一，又让告警列表如实显示「这是中心侧的问题」。
const CenterAgentID = "center"

// CenterHostname 是虚拟主机的展示名。
const CenterHostname = "中心服务器"

// SourceRequest 是一次指标取值请求。
type SourceRequest struct {
	// MetricKey 指标标识。
	MetricKey string
	// AgentIDs 待取值的主机集合。
	AgentIDs []string
	// Window 取值窗口（判定期 + 余量）。
	Window time.Duration
	// Step 采样粒度（与评估周期一致）。
	Step time.Duration
	// Snapshots 主机快照（agent / business 来源需要，influx 来源忽略）。
	Snapshots map[string]AgentSnapshot
	// Now 当前时间（快照类来源用它给单点打时间戳）。
	Now time.Time
}

// ValueSource 是一类指标的数据来源。
//
// 引入这层抽象的原因：改造前 `resourcealert` 只会查 InfluxDB（`metricQueries` 硬绑），
// 而新增的 9 条指标里，温度/运行时长在 `agents` 表、事件计数在心跳载荷、
// 计划任务失败在 `sa_job_log`——它们都没有时序序列，也都不该被塞进 InfluxDB
// （AGENT.md §2.1 / R11：运维事实只落 PG）。
type ValueSource interface {
	// Name 返回数据源标识（influx / agent / business）。
	Name() string
	// Fetch 返回各主机（磁盘为各挂载点）在窗口内的采样序列。
	//
	// 约定：**取不到数据的指标必须缺席，而不是补 0**。缺席表示「未知」，
	// 上层据此保持上一次状态；补 0 会让告警误判为「已恢复」。
	Fetch(ctx context.Context, spec MetricSpec, req SourceRequest) ([]MetricWindow, error)
}

// influxSource 从 InfluxDB 查询时序指标（Telegraf 采集的那 14 条）。
type influxSource struct {
	// querier 时序窗口查询器。
	querier *Querier
}

// Name 返回数据源标识。
//
// 返回 Returns:
//   - name (string): 数据源标识。
func (s *influxSource) Name() string { return SourceInflux }

// Fetch 查询时序窗口。
//
// 参数 Parameters:
//   - ctx (context.Context): 上下文。
//   - spec (MetricSpec): 指标定义。
//   - req (SourceRequest): 取值请求。
//
// 返回 Returns:
//   - windows ([]MetricWindow): 各主机（及各挂载点）的序列。
//   - err (error): 查询失败时返回 ErrTimeSeriesUnavailable 包装。
func (s *influxSource) Fetch(ctx context.Context, spec MetricSpec, req SourceRequest) ([]MetricWindow, error) {
	if s.querier == nil {
		return nil, ErrTimeSeriesUnavailable
	}
	return s.querier.QueryWindow(ctx, QuerySpec{
		MetricKey: spec.Key,
		AgentIDs:  req.AgentIDs,
		Window:    req.Window,
		Step:      req.Step,
	})
}

// agentSource 从主机快照（agents 表）读取运维事实。
//
// 覆盖两类指标：
//   - 快照值：CPU 温度（hardware_temperature_c）、系统运行时长（system_uptime_seconds）；
//   - 事件计数：OOM / 文件系统错误 / 硬件错误 / 只读挂载 / NTP 偏移 / Docker 状态，
//     由 Agent 侧采集后随心跳上报，落在 event_metrics_json。
type agentSource struct {
	// store 持久化入口（当前实现只读快照，保留以便后续补历史表）。
	store *Store
}

// Name 返回数据源标识。
//
// 返回 Returns:
//   - name (string): 数据源标识。
func (s *agentSource) Name() string { return SourceAgent }

// agentSnapshotValue 从快照里取出某指标的当前值。
//
// 参数 Parameters:
//   - spec (MetricSpec): 指标定义。
//   - snapshot (AgentSnapshot): 主机快照。
//
// 返回 Returns:
//   - value (float64): 指标值。
//   - ok (bool): 是否取到值；false 表示「未知」，调用方必须跳过该主机。
func agentSnapshotValue(spec MetricSpec, snapshot AgentSnapshot) (float64, bool) {
	switch spec.Key {
	case MetricCPUTemp:
		// 0 表示传感器读不到（gopsutil 在无传感器的主机上返回 0），不是「0 度」。
		if snapshot.HardwareTemperatureC <= 0 {
			return 0, false
		}
		return snapshot.HardwareTemperatureC, true
	case MetricUptime:
		if snapshot.SystemUptimeSeconds == 0 {
			return 0, false
		}
		return float64(snapshot.SystemUptimeSeconds), true
	case MetricNTPOffset:
		return eventMetricValue(snapshot, "ntp_offset_seconds")
	case MetricReadonlyFS:
		return eventMetricValue(snapshot, "readonly_fs_count")
	case MetricFSErrorCount:
		return eventMetricValue(snapshot, "fs_error_count")
	case MetricOOMCount:
		return eventMetricValue(snapshot, "oom_count")
	case MetricHWErrorCount:
		return eventMetricValue(snapshot, "hw_error_count")
	case MetricDockerDown:
		return eventMetricValue(snapshot, "docker_down")
	case MetricContainerCrash:
		return eventMetricValue(snapshot, "container_crash")
	default:
		return 0, false
	}
}

// eventMetricValue 从事件计数映射里取值；键缺席即「未知」。
//
// 参数 Parameters:
//   - snapshot (AgentSnapshot): 主机快照。
//   - key (string): 事件指标键。
//
// 返回 Returns:
//   - value (float64): 数值。
//   - ok (bool): 键是否存在。
func eventMetricValue(snapshot AgentSnapshot, key string) (float64, bool) {
	metrics := snapshot.EventMetrics()
	value, ok := metrics[key]
	return value, ok
}

// Fetch 从快照生成单点序列。
//
// 快照只有「当前值」，没有历史序列，因此每个主机只产出一个点。
// 这带来一个必须写明的语义退化：`ForSeconds`（判定期）与 `BreachRatio`（占比）
// 对这类指标退化为「当前值是否越线」，因为序列长度为 1 时占比只能是 0 或 1。
// 对温度、运行时长、事件计数这三类指标而言这个退化是可接受的——
// 它们本身就是「现在是多少」而不是「持续多久」。
//
// 参数 Parameters:
//   - ctx (context.Context): 上下文（未使用，保持接口一致）。
//   - spec (MetricSpec): 指标定义。
//   - req (SourceRequest): 取值请求。
//
// 返回 Returns:
//   - windows ([]MetricWindow): 每台取到值的主机一条单点序列。
//   - err (error): 当前实现不返回错误。
func (s *agentSource) Fetch(_ context.Context, spec MetricSpec, req SourceRequest) ([]MetricWindow, error) {
	at := req.Now
	if at.IsZero() {
		at = time.Now()
	}
	windows := make([]MetricWindow, 0, len(req.AgentIDs))
	for _, agentID := range req.AgentIDs {
		snapshot, ok := req.Snapshots[agentID]
		if !ok {
			continue
		}
		value, ok := agentSnapshotValue(spec, snapshot)
		if !ok {
			// 取不到就缺席：让状态机保持上一次状态，绝不补 0。
			continue
		}
		windows = append(windows, MetricWindow{
			AgentID: agentID,
			Points:  []WindowPoint{{At: at, Value: value}},
		})
	}
	sort.Slice(windows, func(i, j int) bool { return windows[i].AgentID < windows[j].AgentID })
	return windows, nil
}

// businessSource 从中心业务表读取事实（计划任务失败、备份失败）。
type businessSource struct {
	// store 持久化入口。
	store *Store
}

// Name 返回数据源标识。
//
// 返回 Returns:
//   - name (string): 数据源标识。
func (s *businessSource) Name() string { return SourceBusiness }

// businessWindow 返回某业务指标使用的统计窗口。
//
// 计划任务失败看 1 小时（一小时内的失败都值得看），备份失败看 24 小时
// （备份通常是每天一次，用 1 小时窗口会让「昨天失败了」永远看不到）。
//
// 参数 Parameters:
//   - metricKey (string): 指标标识。
//
// 返回 Returns:
//   - window (time.Duration): 统计窗口。
func businessWindow(metricKey string) time.Duration {
	if metricKey == MetricBackupFail {
		return 24 * time.Hour
	}
	return time.Hour
}

// Fetch 统计窗口内的失败条数，产出单点序列。
//
// 业务事实是全局的，因此只为虚拟主机 `center` 产出序列。
//
// 参数 Parameters:
//   - ctx (context.Context): 上下文（未使用）。
//   - spec (MetricSpec): 指标定义。
//   - req (SourceRequest): 取值请求。
//
// 返回 Returns:
//   - windows ([]MetricWindow): 虚拟主机的一条单点序列。
//   - err (error): 查询失败时返回非 nil（调用方按「未知」跳过本轮）。
func (s *businessSource) Fetch(_ context.Context, spec MetricSpec, req SourceRequest) ([]MetricWindow, error) {
	if s.store == nil {
		return nil, nil
	}
	at := req.Now
	if at.IsZero() {
		at = time.Now()
	}
	backupOnly := spec.Key == MetricBackupFail
	count, err := s.store.JobFailCount(at.Add(-businessWindow(spec.Key)), backupOnly)
	if err != nil {
		return nil, err
	}
	return []MetricWindow{{
		AgentID: CenterAgentID,
		Points:  []WindowPoint{{At: at, Value: float64(count)}},
	}}, nil
}

// newValueSources 构建数据源注册表。
//
// 参数 Parameters:
//   - store (*Store): 持久化入口。
//   - querier (*Querier): 时序查询器。
//
// 返回 Returns:
//   - sources (map[string]ValueSource): 数据源标识到实现的映射。
func newValueSources(store *Store, querier *Querier) map[string]ValueSource {
	return map[string]ValueSource{
		SourceInflux:   &influxSource{querier: querier},
		SourceAgent:    &agentSource{store: store},
		SourceBusiness: &businessSource{store: store},
	}
}

// centerSnapshot 构造中心侧虚拟主机的快照。
//
// 返回 Returns:
//   - snapshot (AgentSnapshot): 虚拟主机快照。
func centerSnapshot() AgentSnapshot {
	return AgentSnapshot{AgentID: CenterAgentID, Hostname: CenterHostname}
}
