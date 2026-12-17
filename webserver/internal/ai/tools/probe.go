package tools

import "encoding/json"

// ---------------------------------------------------------------------------
// 目标机探测 / 运维工具集（语义移植自 OpsMini 的主机工具）。
//
// 与 terminal_exec 的区别：每个工具是一条预组装的只读探测或受控运维命令，
// 模型只给结构化参数、不自己拼 shell——参数在服务端按字符集校验后组装，
// 杜绝参数注入。全部命令面向 POSIX（Linux/Unix）目标机，经用户的可见终端
// 以 capture 包装执行，操作过程用户全程可见；只读工具 L0 免确认，写类工具
// 按分级授权走确认流程。Windows / 网络设备目标机在执行层明确报错。
//
// OpsMini 工具中不移植的部分（平台形态不同，见 doc/aiops-opsmini-porting.md §5.10）：
// docker_*（R10 红线）、list_websites / list_databases / list_cron_jobs / cron_write
// （OpsMini 面板自身的数据模型）、search_skills / install_skill（SkillHub）、
// remember / change_history / change_diff（记忆与 sentinel 变更中心）、
// firewall_rule / block_ip / unblock_ip（远程防火墙写操作）、quarantine / snapshot
// 系列（隔离区与快照体系）、exec_command（已有同语义的 terminal_exec）。
// query_metrics 在本平台由时序库工具承担（见 registerPlatformTools）。
// ---------------------------------------------------------------------------

// 只读探测工具名。
const (
	NameSysOverview   = "sys_overview"
	NameListProcesses = "list_processes"
	NameListPorts     = "list_ports"
	NameListDisks     = "list_disks"
	NameListNetwork   = "list_network"
	NameListServices  = "list_services"
	NameDirUsage      = "dir_usage"
	NameReadFile      = "read_file"
	NameSearchLogs    = "search_logs"
)

// 受控运维（写类）工具名。
const (
	NameCleanTemp   = "clean_temp"
	NameTruncateLog = "truncate_log"
	NameFreezeProc  = "freeze_process"
	NameResumeProc  = "resume_process"
	NameKillProcess = "kill_process"
	NameWriteFile   = "write_file"
	NameDeletePath  = "delete_path"
	NameCompressDir = "compress_dir"
	NameModifySSHd  = "modify_sshd"
)

// readonlyProbeSpecs 是 L0 只读探测工具清单（免确认自主执行）。
func readonlyProbeSpecs() []Spec {
	return []Spec{
		{
			Name: NameSysOverview,
			Description: "One-shot live overview of the TARGET host via its SSH session: hostname, kernel, uptime/load, memory, root filesystem, logged-in users and process count. " +
				"Call this FIRST when diagnosing a target host you only know through the terminal.",
			Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Kind:   KindRead,
			Risk:   RiskReadonly,
		},
		{
			Name:        NameListProcesses,
			Description: "List top processes on the target host by memory or CPU usage (ps aux). Use it to locate resource hogs before killing anything.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"sortBy":{"type":"string","enum":["mem","cpu"],"default":"mem","description":"Sort key."},` +
				`"limit":{"type":"integer","minimum":1,"maximum":50,"default":15,"description":"How many rows to return."}` +
				`},"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
		{
			Name:        NameListPorts,
			Description: "List listening TCP/UDP ports and their owning processes on the target host (ss/netstat). Use it to check port occupancy and service exposure.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"limit":{"type":"integer","minimum":1,"maximum":200,"default":40,"description":"How many rows to return."}` +
				`},"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
		{
			Name:        NameListDisks,
			Description: "List real filesystem partitions with usage on the target host (df -h, pseudo filesystems filtered). Use it to locate full disks.",
			Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Kind:        KindRead,
			Risk:        RiskReadonly,
		},
		{
			Name:        NameListNetwork,
			Description: "List network interfaces (address/mask/state) and the kernel routing table on the target host. Use it to diagnose connectivity issues.",
			Schema:      json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
			Kind:        KindRead,
			Risk:        RiskReadonly,
		},
		{
			Name:        NameListServices,
			Description: "List systemd services and their state on the target host (systemctl list-units, read-only). Filter by running/failed to spot dead services.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"state":{"type":"string","enum":["running","failed","all"],"default":"running"},` +
				`"limit":{"type":"integer","minimum":1,"maximum":100,"default":30}` +
				`},"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
		{
			Name:        NameDirUsage,
			Description: "Show total size of a directory and its largest children on the target host (du -sh + ranked children, equivalent to du -sh *). First tool when a disk is full.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute directory path, e.g. /var/log."},` +
				`"depth":{"type":"integer","minimum":0,"maximum":4,"default":1,"description":"du --max-depth."}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
		{
			Name:        NameReadFile,
			Description: "Read the beginning of a text file on the target host (size + head). Use it for config files and log snippets; output is capped.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute file path, e.g. /etc/nginx/nginx.conf."},` +
				`"lines":{"type":"integer","minimum":1,"maximum":400,"default":100}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
		{
			Name:        NameSearchLogs,
			Description: "Search recent lines of a log file on the target host for a keyword (tail + fixed-string grep, case-insensitive). Use it for errors, login failures, service anomalies.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute log file path, e.g. /var/log/syslog."},` +
				`"keyword":{"type":"string","description":"Fixed string to search (not a regex)."},` +
				`"lines":{"type":"integer","minimum":1,"maximum":200,"default":50,"description":"Max matching lines to return."}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindRead,
			Risk: RiskReadonly,
		},
	}
}

// writeProbeSpecs 是受控运维工具清单：L1 低危写（可按工具放开）与 L2 高危写
// （每次必须人工批准）。
func writeProbeSpecs() []Spec {
	return []Spec{
		{
			Name:        NameCleanTemp,
			Description: "Delete files older than N days under /tmp and /var/tmp ONLY, to free disk space. Reports how many files were removed.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"days":{"type":"integer","minimum":1,"maximum":365,"default":7,"description":"Delete files not modified for this many days."}` +
				`},"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskLowWrite,
		},
		{
			Name:        NameTruncateLog,
			Description: "Truncate a log file to its last N lines after making a .bak copy (keeps the file itself so writers keep their fd). Use it to shrink huge logs.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute log file path."},` +
				`"keepLines":{"type":"integer","minimum":1,"maximum":100000,"default":1000}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskLowWrite,
		},
		{
			Name:        NameFreezeProc,
			Description: "Send SIGSTOP to a process to FREEZE it (not kill): state is preserved and resume_process can continue it. Preferred first step against a suspicious process.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"pid":{"type":"integer","minimum":1,"description":"Target process id."}` +
				`},"required":["pid"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskLowWrite,
		},
		{
			Name:        NameResumeProc,
			Description: "Send SIGCONT to a frozen process to resume it.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"pid":{"type":"integer","minimum":1,"description":"Frozen process id."}` +
				`},"required":["pid"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskLowWrite,
		},
		{
			Name:        NameKillProcess,
			Description: "Send a signal (SIGTERM by default, optional SIGKILL) to a process on the target host. High risk: confirm with the user, try freeze_process first for suspicious ones.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"pid":{"type":"integer","minimum":1,"description":"Target process id."},` +
				`"signal":{"type":"string","enum":["SIGTERM","SIGKILL"],"default":"SIGTERM"}` +
				`},"required":["pid"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskHighWrite,
		},
		{
			Name:        NameWriteFile,
			Description: "Write text content to a file on the target host (overwrite or append). An existing file is backed up to <path>.bak.<epoch> first. High risk: confirm with the user.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute file path."},` +
				`"content":{"type":"string","maxLength":16384,"description":"Text to write."},` +
				`"mode":{"type":"string","enum":["overwrite","append"],"default":"overwrite"}` +
				`},"required":["path","content"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskHighWrite,
		},
		{
			Name:        NameDeletePath,
			Description: "Delete a file or directory on the target host (rm -rf). Shows the size before deletion. High risk: confirm with the user; dangerous system paths are hard-blocked.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute path to delete."}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskHighWrite,
		},
		{
			Name:        NameCompressDir,
			Description: "Compress a directory into a .tar.gz (default under /tmp) for backup or archiving. High risk (writes an archive): confirm with the user.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"path":{"type":"string","description":"Absolute directory to compress."},` +
				`"output":{"type":"string","description":"Optional absolute output path ending in .tar.gz."}` +
				`},"required":["path"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskHighWrite,
		},
		{
			Name:        NameModifySSHd,
			Description: "Change one sshd_config option (PermitRootLogin / PasswordAuthentication / Port), backing up the config first and running sshd -t to validate. High risk: confirm with the user.",
			Schema: json.RawMessage(`{"type":"object","properties":{` +
				`"key":{"type":"string","enum":["PermitRootLogin","PasswordAuthentication","Port"]},` +
				`"value":{"type":"string","description":"yes/no/prohibit-password for flags; 1-65535 for Port."}` +
				`},"required":["key","value"],"additionalProperties":false}`),
			Kind: KindExec,
			Risk: RiskHighWrite,
		},
	}
}

// ProbeSpecs 返回完整的目标机探测 / 运维工具清单（只读在前，写类在后）。
func ProbeSpecs() []Spec {
	return append(readonlyProbeSpecs(), writeProbeSpecs()...)
}
