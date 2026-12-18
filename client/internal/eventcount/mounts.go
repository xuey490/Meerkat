package eventcount

import (
	"strings"
)

// pseudoFilesystems 是不参与「只读挂载」统计的伪文件系统。
//
// 不排除它们会得到恒定的高计数：/proc、/sys、cgroup 天生就是 ro 挂载，
// 每台机器都「有 10 个只读文件系统」，规则一开就永久告警。
var pseudoFilesystems = map[string]bool{
	"proc": true, "sysfs": true, "devtmpfs": true, "devpts": true,
	"cgroup": true, "cgroup2": true, "securityfs": true, "debugfs": true,
	"tracefs": true, "pstore": true, "bpf": true, "configfs": true,
	"fusectl": true, "mqueue": true, "hugetlbfs": true, "autofs": true,
	"binfmt_misc": true, "rpc_pipefs": true, "nsfs": true, "efivarfs": true,
}

// readonlyByDesign 是设计上就只读、因此不算故障的文件系统类型。
//
// squashfs 是 snap 的只读镜像，iso9660 是光盘——它们永远是 ro，
// 计入统计会让装了 snap 的机器一直挂着「只读文件系统」告警。
var readonlyByDesign = map[string]bool{
	"squashfs": true, "iso9660": true, "udf": true, "erofs": true,
	"cramfs": true, "romfs": true,
}

// readonlyFilesystems 统计真实的只读文件系统挂载数。
//
// 判据（三条同时满足才计数）：
//   - 源设备是块设备（/dev/ 开头）——排除 tmpfs、overlay、网络挂载；
//   - 文件系统类型不是伪文件系统、也不是设计只读的镜像类型；
//   - 挂载选项包含 ro。
//
// 返回 Returns:
//   - count (float64): 只读挂载数。
//   - ok (bool): /proc/self/mounts 可读。
func readonlyFilesystems() (float64, bool) {
	data, err := readFile("/proc/self/mounts")
	if err != nil {
		return 0, false
	}
	count := 0
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		source, fstype, options := fields[0], fields[2], fields[3]
		if !strings.HasPrefix(source, "/dev/") {
			continue
		}
		if pseudoFilesystems[fstype] || readonlyByDesign[fstype] {
			continue
		}
		if hasOption(options, "ro") {
			count++
		}
	}
	return float64(count), true
}

// hasOption 判断挂载选项串是否包含某一项。
//
// 参数 Parameters:
//   - options (string): 逗号分隔的挂载选项。
//   - target (string): 目标选项。
//
// 返回 Returns:
//   - ok (bool): 是否包含。
func hasOption(options, target string) bool {
	for _, option := range strings.Split(options, ",") {
		if option == target {
			return true
		}
	}
	return false
}
