package remote

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Docker 管理走目标机实时命令：Linux 优先 Agent 控制通道（hostctl /bin/sh），
// 通道不可用或 Windows 主机再降级 SSH。不写 InfluxDB，属于运维事实而不是时序指标。

const (
	dockerListTimeout = 25 * time.Second
	dockerOpTimeout   = 45 * time.Second
	dockerPullTimeout = 10 * time.Minute
	dockerLogMaxTail  = 2000
)

var (
	// ErrDockerUnavailable 表示目标机没有可用的 Docker 守护进程。
	ErrDockerUnavailable = errors.New("目标机没有可用的 Docker 守护进程（未安装或未启动 Docker）")

	dockerNamePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]*$`)
	dockerIDPattern    = regexp.MustCompile(`^[A-Fa-f0-9]{12,64}$`)
	dockerImagePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)
	dockerCIDRPattern  = regexp.MustCompile(`^[0-9A-Fa-f:.]+/[0-9]{1,3}$`)
	dockerIPPattern    = regexp.MustCompile(`^[0-9A-Fa-f:.]+$`)
	dockerSizePattern  = regexp.MustCompile(`(?i)^\s*([0-9]*\.?[0-9]+)\s*([kmgt]i?b|b)\s*$`)
)

// DockerSnapshot 是 Docker 状态页使用的当前快照（Agent / SSH 实时采集）。
type DockerSnapshot struct {
	Available   bool                  `json:"available"`
	Source      string                `json:"source"`
	Error       string                `json:"error,omitempty"`
	Summary     DockerSummary         `json:"summary"`
	Containers  []DockerContainerStat `json:"containers"`
	CollectedAt time.Time             `json:"collectedAt"`
}

// DockerSummary 是守护进程级计数。
type DockerSummary struct {
	TotalContainers   int `json:"totalContainers"`
	RunningContainers int `json:"runningContainers"`
	PausedContainers  int `json:"pausedContainers"`
	StoppedContainers int `json:"stoppedContainers"`
	TotalImages       int `json:"totalImages"`
	TotalNetworks     int `json:"totalNetworks"`
	TotalVolumes      int `json:"totalVolumes"`
}

// DockerContainerStat 是单个容器的最新状态与资源占用。
type DockerContainerStat struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Image      string  `json:"image"`
	State      string  `json:"state"`
	Status     string  `json:"status"`
	Ports      string  `json:"ports"`
	CPUUsage   float64 `json:"cpuUsage"`
	MemUsage   float64 `json:"memUsage"`
	MemLimit   float64 `json:"memLimit"`
	MemPercent float64 `json:"memPercent"`
	NetRx      float64 `json:"netRx"`
	NetTx      float64 `json:"netTx"`
	BlkioRead  float64 `json:"blkioRead"`
	BlkioWrite float64 `json:"blkioWrite"`
	Restarts   float64 `json:"restarts"`
}

// DockerImage 是镜像列表的一行。
type DockerImage struct {
	ID         string `json:"id"`
	Repository string `json:"repository"`
	Tag        string `json:"tag"`
	Size       string `json:"size"`
	Created    string `json:"created"`
}

// DockerVolume 是存储卷列表的一行。
type DockerVolume struct {
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Mountpoint string `json:"mountpoint"`
	Size       string `json:"size"`
}

// DockerNetwork 是网络列表的一行。
type DockerNetwork struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Driver     string `json:"driver"`
	Subnet     string `json:"subnet"`
	Gateway    string `json:"gateway"`
	Containers int    `json:"containers"`
}

// DockerInspect 是容器详情。
type DockerInspect struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Image         string            `json:"image"`
	State         string            `json:"state"`
	Status        string            `json:"status"`
	Created       string            `json:"created"`
	StartedAt     string            `json:"startedAt"`
	Command       string            `json:"command"`
	RestartPolicy string            `json:"restartPolicy"`
	Env           []string          `json:"env"`
	Labels        map[string]string `json:"labels"`
	Ports         []string          `json:"ports"`
	Mounts        []DockerMount     `json:"mounts"`
	Networks      []DockerEndpoint  `json:"networks"`
}

// DockerMount 是容器挂载。
type DockerMount struct {
	Type        string `json:"type"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Destination string `json:"destination"`
	Mode        string `json:"mode"`
}

// DockerEndpoint 是容器接入的一张网络。
type DockerEndpoint struct {
	Name      string `json:"name"`
	IPAddress string `json:"ipAddress"`
	Gateway   string `json:"gateway"`
}

// DockerSnapshot 采集目标机 Docker 状态快照。Docker 不可用时返回 available=false，不报成全 0。
func (s *Service) DockerSnapshot(agentID string) (DockerSnapshot, error) {
	agentID = strings.TrimSpace(agentID)
	if agentID == "" {
		return DockerSnapshot{}, errors.New("主机标识不能为空")
	}
	snap := DockerSnapshot{
		Containers:  []DockerContainerStat{},
		CollectedAt: time.Now().UTC(),
	}
	infoOut, source, err := s.dockerRunWithSource(agentID, "docker info --format '{{json .}}'", dockerListTimeout)
	snap.Source = source
	if err != nil {
		if isDockerUnavailable(err) {
			snap.Available = false
			snap.Error = ErrDockerUnavailable.Error()
			return snap, nil
		}
		return DockerSnapshot{}, err
	}
	var info dockerInfoJSON
	if err := json.Unmarshal([]byte(firstJSONLine(infoOut)), &info); err != nil {
		return DockerSnapshot{}, fmt.Errorf("解析 docker info 失败: %w", err)
	}
	snap.Available = true
	snap.Summary = DockerSummary{
		TotalContainers:   info.Containers,
		RunningContainers: info.ContainersRunning,
		PausedContainers:  info.ContainersPaused,
		StoppedContainers: info.ContainersStopped,
		TotalImages:       info.Images,
	}

	psOut, err := s.dockerRun(agentID, "docker ps -a --format '{{json .}}'", dockerListTimeout)
	if err != nil {
		return DockerSnapshot{}, err
	}
	containers := parseDockerPS(psOut)

	statsOut, statsErr := s.dockerRun(agentID, "docker stats --no-stream --format '{{json .}}'", dockerListTimeout)
	if statsErr == nil {
		applyDockerStats(containers, statsOut)
	}

	if images, imgErr := s.dockerRun(agentID, "docker images -q", dockerListTimeout); imgErr == nil {
		snap.Summary.TotalImages = countNonEmptyLines(images)
	}
	if nets, netErr := s.dockerRun(agentID, "docker network ls -q", dockerListTimeout); netErr == nil {
		snap.Summary.TotalNetworks = countNonEmptyLines(nets)
	}
	if vols, volErr := s.dockerRun(agentID, "docker volume ls -q", dockerListTimeout); volErr == nil {
		snap.Summary.TotalVolumes = countNonEmptyLines(vols)
	}
	if snap.Summary.TotalContainers == 0 {
		snap.Summary.TotalContainers = len(containers)
	}
	snap.Containers = containers
	return snap, nil
}

// DockerImages 列出目标机镜像。
func (s *Service) DockerImages(agentID string) ([]DockerImage, error) {
	out, err := s.dockerRun(agentID, "docker images --format '{{json .}}'", dockerListTimeout)
	if err != nil {
		return nil, err
	}
	return parseDockerImages(out), nil
}

// DockerVolumes 列出目标机存储卷。
func (s *Service) DockerVolumes(agentID string) ([]DockerVolume, error) {
	out, err := s.dockerRun(agentID, "docker volume ls --format '{{json .}}'", dockerListTimeout)
	if err != nil {
		return nil, err
	}
	list := parseDockerVolumes(out)
	if len(list) == 0 {
		return list, nil
	}
	names := make([]string, 0, len(list))
	for _, item := range list {
		if dockerNamePattern.MatchString(item.Name) {
			names = append(names, item.Name)
		}
	}
	if len(names) == 0 {
		return list, nil
	}
	inspectOut, inspectErr := s.dockerRun(agentID, "docker volume inspect "+strings.Join(names, " "), dockerListTimeout)
	if inspectErr != nil {
		return list, nil
	}
	applyVolumeInspect(list, inspectOut)
	return list, nil
}

// DockerNetworks 列出目标机网络。
func (s *Service) DockerNetworks(agentID string) ([]DockerNetwork, error) {
	out, err := s.dockerRun(agentID, "docker network ls --format '{{json .}}'", dockerListTimeout)
	if err != nil {
		return nil, err
	}
	list := parseDockerNetworks(out)
	if len(list) == 0 {
		return list, nil
	}
	ids := make([]string, 0, len(list))
	for _, item := range list {
		if dockerIDPattern.MatchString(item.ID) || dockerNamePattern.MatchString(item.ID) {
			ids = append(ids, item.ID)
		}
	}
	if len(ids) == 0 {
		return list, nil
	}
	inspectOut, inspectErr := s.dockerRun(agentID, "docker network inspect "+strings.Join(ids, " "), dockerListTimeout)
	if inspectErr != nil {
		return list, nil
	}
	applyNetworkInspect(list, inspectOut)
	return list, nil
}

// DockerLogs 读取容器最近日志。
func (s *Service) DockerLogs(agentID, id string, tail int) (string, error) {
	if err := validateDockerRef(id); err != nil {
		return "", err
	}
	if tail <= 0 {
		tail = 200
	}
	if tail > dockerLogMaxTail {
		tail = dockerLogMaxTail
	}
	return s.dockerRun(agentID, fmt.Sprintf("docker logs --tail %d %s", tail, id), dockerListTimeout)
}

// DockerInspect 读取容器详情。
func (s *Service) DockerInspect(agentID, id string) (*DockerInspect, error) {
	if err := validateDockerRef(id); err != nil {
		return nil, err
	}
	out, err := s.dockerRun(agentID, "docker inspect "+id, dockerListTimeout)
	if err != nil {
		return nil, err
	}
	return parseDockerInspect(out)
}

// DockerStart 启动容器。
func (s *Service) DockerStart(agentID, id string) error {
	return s.dockerMutate(agentID, id, "docker start ")
}

// DockerStop 停止容器。
func (s *Service) DockerStop(agentID, id string) error {
	return s.dockerMutate(agentID, id, "docker stop ")
}

// DockerRestart 重启容器。
func (s *Service) DockerRestart(agentID, id string) error {
	return s.dockerMutate(agentID, id, "docker restart ")
}

// DockerRemoveContainer 强制删除容器。
func (s *Service) DockerRemoveContainer(agentID, id string) error {
	return s.dockerMutate(agentID, id, "docker rm -f ")
}

// DockerRemoveImage 强制删除镜像。
func (s *Service) DockerRemoveImage(agentID, id string) error {
	if err := validateDockerImageRef(id); err != nil {
		return err
	}
	_, err := s.dockerRun(agentID, "docker rmi -f "+id, dockerOpTimeout)
	return err
}

// DockerPullImage 拉取镜像。
func (s *Service) DockerPullImage(agentID, ref string) error {
	if err := validateDockerImageRef(ref); err != nil {
		return err
	}
	_, err := s.dockerRun(agentID, "docker pull "+ref, dockerPullTimeout)
	return err
}

// DockerCreateVolume 创建存储卷。
func (s *Service) DockerCreateVolume(agentID, name, driver string) error {
	if !dockerNamePattern.MatchString(name) {
		return errors.New("存储卷名称无效")
	}
	cmd := "docker volume create --name " + name
	if driver != "" {
		if !dockerNamePattern.MatchString(driver) {
			return errors.New("存储卷驱动无效")
		}
		cmd += " --driver " + driver
	}
	_, err := s.dockerRun(agentID, cmd, dockerOpTimeout)
	return err
}

// DockerRemoveVolume 删除存储卷。
func (s *Service) DockerRemoveVolume(agentID, name string) error {
	if !dockerNamePattern.MatchString(name) {
		return errors.New("存储卷名称无效")
	}
	_, err := s.dockerRun(agentID, "docker volume rm "+name, dockerOpTimeout)
	return err
}

// DockerCreateNetwork 创建网络。
func (s *Service) DockerCreateNetwork(agentID, name, driver, subnet, gateway string) error {
	if !dockerNamePattern.MatchString(name) {
		return errors.New("网络名称无效")
	}
	cmd := "docker network create"
	if driver != "" {
		if !dockerNamePattern.MatchString(driver) {
			return errors.New("网络驱动无效")
		}
		cmd += " --driver " + driver
	}
	if subnet != "" {
		if !dockerCIDRPattern.MatchString(subnet) {
			return errors.New("子网格式无效")
		}
		cmd += " --subnet " + subnet
	}
	if gateway != "" {
		if !dockerIPPattern.MatchString(gateway) {
			return errors.New("网关格式无效")
		}
		cmd += " --gateway " + gateway
	}
	cmd += " " + name
	_, err := s.dockerRun(agentID, cmd, dockerOpTimeout)
	return err
}

// DockerRemoveNetwork 删除网络。
func (s *Service) DockerRemoveNetwork(agentID, id string) error {
	if err := validateDockerRef(id); err != nil {
		return err
	}
	_, err := s.dockerRun(agentID, "docker network rm "+id, dockerOpTimeout)
	return err
}

func (s *Service) dockerMutate(agentID, id, prefix string) error {
	if err := validateDockerRef(id); err != nil {
		return err
	}
	_, err := s.dockerRun(agentID, prefix+id, dockerOpTimeout)
	return err
}

// dockerRun 在目标机执行一条已校验的 docker 命令。
//
// Linux：优先 Agent 控制通道；通道失败且配置了 SSH 时再降级。
// Windows：hostctl 仅 Linux 可用，因此走 SSH + PowerShell。
func (s *Service) dockerRun(agentID, posixCmd string, timeout time.Duration) (string, error) {
	output, _, err := s.dockerRunWithSource(agentID, posixCmd, timeout)
	return output, err
}

// dockerRunWithSource 执行 Docker 命令，并返回实际走通的通道：agent 或 ssh。
func (s *Service) dockerRunWithSource(agentID, posixCmd string, timeout time.Duration) (string, string, error) {
	osType, err := s.agentOS(agentID)
	if err != nil {
		return "", "", err
	}
	cmd := posixCmd
	if osType == "windows" {
		cmd = windowsEncodedCommand(windowsDockerScript(posixCmd))
	}

	if osType != "windows" && s.agentCtl != nil {
		output, code, execErr := s.AgentExec(agentID, cmd, timeout)
		if execErr == nil {
			if code != 0 {
				return "", "agent", dockerCommandError(output, code)
			}
			return output, "agent", nil
		}
		if !s.HasEnabledSSHEndpoint(agentID) {
			return "", "agent", execErr
		}
	}

	output, code, runErr := s.RunCommandWithExit(agentID, cmd, timeout)
	if runErr != nil {
		return "", "ssh", runErr
	}
	if code != 0 {
		return "", "ssh", dockerCommandError(output, code)
	}
	return output, "ssh", nil
}

func windowsDockerScript(posixCmd string) string {
	// Agent/SSH 传入的已是 docker CLI；Windows 侧用 PowerShell 执行同一条命令。
	escaped := strings.ReplaceAll(posixCmd, "'", "''")
	return `[Console]::OutputEncoding=[Text.Encoding]::UTF8; $ProgressPreference='SilentlyContinue'; cmd /c '` + escaped + `'`
}

func dockerCommandError(output string, code int) error {
	msg := strings.TrimSpace(output)
	if isDockerUnavailable(errors.New(msg)) || code == 127 {
		return ErrDockerUnavailable
	}
	if msg == "" {
		return fmt.Errorf("docker 命令失败（exit %d）", code)
	}
	return errors.New(msg)
}

func isDockerUnavailable(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrDockerUnavailable) {
		return true
	}
	msg := strings.ToLower(err.Error())
	for _, needle := range []string{
		"cannot connect to the docker daemon",
		"is the docker daemon running",
		"docker: not found",
		"docker: command not found",
		"executable file not found",
		"permission denied while trying to connect to the docker",
		"error during connect",
		"npipe:////./pipe/docker_engine",
		"open //./pipe/docker_engine",
	} {
		if strings.Contains(msg, needle) {
			return true
		}
	}
	return false
}

func validateDockerRef(id string) error {
	id = strings.TrimSpace(id)
	if dockerIDPattern.MatchString(id) || dockerNamePattern.MatchString(id) {
		return nil
	}
	return errors.New("容器或网络标识无效")
}

func validateDockerImageRef(ref string) error {
	ref = strings.TrimSpace(ref)
	if dockerIDPattern.MatchString(ref) || dockerImagePattern.MatchString(ref) {
		return nil
	}
	return errors.New("镜像标识无效")
}

func firstJSONLine(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "{") {
			return line
		}
	}
	return strings.TrimSpace(output)
}

func countNonEmptyLines(output string) int {
	n := 0
	seen := map[string]struct{}{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if _, ok := seen[line]; ok {
			continue
		}
		seen[line] = struct{}{}
		n++
	}
	return n
}

type dockerInfoJSON struct {
	Containers        int `json:"Containers"`
	ContainersRunning int `json:"ContainersRunning"`
	ContainersPaused  int `json:"ContainersPaused"`
	ContainersStopped int `json:"ContainersStopped"`
	Images            int `json:"Images"`
}

type dockerPSJSON struct {
	ID     string `json:"ID"`
	Names  string `json:"Names"`
	Image  string `json:"Image"`
	State  string `json:"State"`
	Status string `json:"Status"`
	Ports  string `json:"Ports"`
}

type dockerStatsJSON struct {
	ID       string `json:"ID"`
	Name     string `json:"Name"`
	CPUPerc  string `json:"CPUPerc"`
	MemUsage string `json:"MemUsage"`
	MemPerc  string `json:"MemPerc"`
	NetIO    string `json:"NetIO"`
	BlockIO  string `json:"BlockIO"`
}

func parseDockerPS(output string) []DockerContainerStat {
	out := make([]DockerContainerStat, 0)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row dockerPSJSON
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		name := strings.TrimPrefix(strings.Split(row.Names, ",")[0], "/")
		out = append(out, DockerContainerStat{
			ID:     row.ID,
			Name:   name,
			Image:  row.Image,
			State:  strings.ToLower(row.State),
			Status: row.Status,
			Ports:  row.Ports,
		})
	}
	return out
}

func applyDockerStats(containers []DockerContainerStat, output string) {
	byKey := map[string]dockerStatsJSON{}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row dockerStatsJSON
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		if row.ID != "" {
			byKey[row.ID] = row
			if len(row.ID) > 12 {
				byKey[row.ID[:12]] = row
			}
		}
		if row.Name != "" {
			byKey[row.Name] = row
		}
	}
	for i := range containers {
		stat, ok := byKey[containers[i].ID]
		if !ok && len(containers[i].ID) > 12 {
			stat, ok = byKey[containers[i].ID[:12]]
		}
		if !ok {
			stat, ok = byKey[containers[i].Name]
		}
		if !ok {
			continue
		}
		containers[i].CPUUsage = parsePercent(stat.CPUPerc)
		containers[i].MemPercent = parsePercent(stat.MemPerc)
		containers[i].MemUsage, containers[i].MemLimit = parsePairBytes(stat.MemUsage)
		containers[i].NetRx, containers[i].NetTx = parsePairBytes(stat.NetIO)
		containers[i].BlkioRead, containers[i].BlkioWrite = parsePairBytes(stat.BlockIO)
	}
}

func parseDockerImages(output string) []DockerImage {
	out := make([]DockerImage, 0)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row struct {
			ID         string `json:"ID"`
			Repository string `json:"Repository"`
			Tag        string `json:"Tag"`
			Size       string `json:"Size"`
			CreatedAt  string `json:"CreatedAt"`
			Created    string `json:"CreatedSince"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		created := row.CreatedAt
		if created == "" {
			created = row.Created
		}
		out = append(out, DockerImage{
			ID:         row.ID,
			Repository: row.Repository,
			Tag:        row.Tag,
			Size:       row.Size,
			Created:    created,
		})
	}
	return out
}

func parseDockerVolumes(output string) []DockerVolume {
	out := make([]DockerVolume, 0)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row struct {
			Name       string `json:"Name"`
			Driver     string `json:"Driver"`
			Mountpoint string `json:"Mountpoint"`
			Size       string `json:"Size"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		out = append(out, DockerVolume{
			Name:       row.Name,
			Driver:     row.Driver,
			Mountpoint: row.Mountpoint,
			Size:       row.Size,
		})
	}
	return out
}

func parseDockerNetworks(output string) []DockerNetwork {
	out := make([]DockerNetwork, 0)
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var row struct {
			ID     string `json:"ID"`
			Name   string `json:"Name"`
			Driver string `json:"Driver"`
		}
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			continue
		}
		out = append(out, DockerNetwork{ID: row.ID, Name: row.Name, Driver: row.Driver})
	}
	return out
}

func applyVolumeInspect(list []DockerVolume, output string) {
	var rows []struct {
		Name       string `json:"Name"`
		Mountpoint string `json:"Mountpoint"`
		Driver     string `json:"Driver"`
		UsageData  *struct {
			Size int64 `json:"Size"`
		} `json:"UsageData"`
	}
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return
	}
	byName := map[string]int{}
	for i, item := range list {
		byName[item.Name] = i
	}
	for _, row := range rows {
		idx, ok := byName[row.Name]
		if !ok {
			continue
		}
		if row.Mountpoint != "" {
			list[idx].Mountpoint = row.Mountpoint
		}
		if row.Driver != "" {
			list[idx].Driver = row.Driver
		}
		if row.UsageData != nil && row.UsageData.Size >= 0 {
			list[idx].Size = formatDockerBytes(row.UsageData.Size)
		}
	}
}

func applyNetworkInspect(list []DockerNetwork, output string) {
	var rows []struct {
		ID         string `json:"Id"`
		Name       string `json:"Name"`
		Driver     string `json:"Driver"`
		Containers map[string]struct {
			Name string `json:"Name"`
		} `json:"Containers"`
		IPAM struct {
			Config []struct {
				Subnet  string `json:"Subnet"`
				Gateway string `json:"Gateway"`
			} `json:"Config"`
		} `json:"IPAM"`
	}
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return
	}
	byKey := map[string]int{}
	for i, item := range list {
		byKey[item.ID] = i
		byKey[item.Name] = i
		if len(item.ID) > 12 {
			byKey[item.ID[:12]] = i
		}
	}
	for _, row := range rows {
		idx, ok := byKey[row.ID]
		if !ok {
			idx, ok = byKey[row.Name]
		}
		if !ok && len(row.ID) > 12 {
			idx, ok = byKey[row.ID[:12]]
		}
		if !ok {
			continue
		}
		if row.Driver != "" {
			list[idx].Driver = row.Driver
		}
		list[idx].Containers = len(row.Containers)
		if len(row.IPAM.Config) > 0 {
			list[idx].Subnet = row.IPAM.Config[0].Subnet
			list[idx].Gateway = row.IPAM.Config[0].Gateway
		}
	}
}

func parseDockerInspect(output string) (*DockerInspect, error) {
	var rows []map[string]any
	if err := json.Unmarshal([]byte(output), &rows); err != nil {
		return nil, fmt.Errorf("解析容器详情失败: %w", err)
	}
	if len(rows) == 0 {
		return nil, errors.New("容器不存在")
	}
	raw := rows[0]
	detail := &DockerInspect{
		ID:       asString(raw["Id"]),
		Name:     strings.TrimPrefix(asString(raw["Name"]), "/"),
		Image:    asString(raw["Image"]),
		Created:  asString(raw["Created"]),
		Env:      []string{},
		Labels:   map[string]string{},
		Ports:    []string{},
		Mounts:   []DockerMount{},
		Networks: []DockerEndpoint{},
	}
	if state, ok := raw["State"].(map[string]any); ok {
		detail.State = asString(state["Status"])
		detail.Status = asString(state["Status"])
		detail.StartedAt = asString(state["StartedAt"])
	}
	if cfg, ok := raw["Config"].(map[string]any); ok {
		if image := asString(cfg["Image"]); image != "" {
			detail.Image = image
		}
		detail.Command = joinAnyStrings(cfg["Cmd"])
		if env, ok := cfg["Env"].([]any); ok {
			for _, item := range env {
				detail.Env = append(detail.Env, asString(item))
			}
		}
		if labels, ok := cfg["Labels"].(map[string]any); ok {
			for key, value := range labels {
				detail.Labels[key] = asString(value)
			}
		}
	}
	if host, ok := raw["HostConfig"].(map[string]any); ok {
		if policy, ok := host["RestartPolicy"].(map[string]any); ok {
			detail.RestartPolicy = asString(policy["Name"])
		}
	}
	if mounts, ok := raw["Mounts"].([]any); ok {
		for _, item := range mounts {
			row, ok := item.(map[string]any)
			if !ok {
				continue
			}
			detail.Mounts = append(detail.Mounts, DockerMount{
				Type:        asString(row["Type"]),
				Name:        asString(row["Name"]),
				Source:      asString(row["Source"]),
				Destination: asString(row["Destination"]),
				Mode:        asString(row["Mode"]),
			})
		}
	}
	if nets, ok := raw["NetworkSettings"].(map[string]any); ok {
		if networks, ok := nets["Networks"].(map[string]any); ok {
			for name, item := range networks {
				row, _ := item.(map[string]any)
				detail.Networks = append(detail.Networks, DockerEndpoint{
					Name:      name,
					IPAddress: asString(row["IPAddress"]),
					Gateway:   asString(row["Gateway"]),
				})
			}
		}
	}
	return detail, nil
}

func parsePercent(value string) float64 {
	value = strings.TrimSpace(strings.TrimSuffix(value, "%"))
	n, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	return n
}

func parsePairBytes(value string) (float64, float64) {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return parseDockerSize(value), 0
	}
	return parseDockerSize(parts[0]), parseDockerSize(parts[1])
}

func parseDockerSize(value string) float64 {
	value = strings.TrimSpace(value)
	if value == "" || value == "--" {
		return 0
	}
	match := dockerSizePattern.FindStringSubmatch(value)
	if len(match) != 3 {
		n, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0
		}
		return n
	}
	n, _ := strconv.ParseFloat(match[1], 64)
	switch strings.ToLower(match[2]) {
	case "b":
		return n
	case "kb":
		return n * 1000
	case "kib":
		return n * 1024
	case "mb":
		return n * 1000 * 1000
	case "mib":
		return n * 1024 * 1024
	case "gb":
		return n * 1000 * 1000 * 1000
	case "gib":
		return n * 1024 * 1024 * 1024
	case "tb":
		return n * 1000 * 1000 * 1000 * 1000
	case "tib":
		return n * 1024 * 1024 * 1024 * 1024
	default:
		return n
	}
}

func formatDockerBytes(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%dB", n)
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(n)
	for _, unit := range units {
		value /= 1024
		if value < 1024 {
			return fmt.Sprintf("%.1f%s", value, unit)
		}
	}
	return fmt.Sprintf("%.1fPB", value/1024)
}

func asString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	case nil:
		return ""
	default:
		return fmt.Sprint(v)
	}
}

func joinAnyStrings(value any) string {
	items, ok := value.([]any)
	if !ok {
		return asString(value)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, asString(item))
	}
	return strings.Join(parts, " ")
}
