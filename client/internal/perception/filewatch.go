package perception

// 文件安全检测的共享评分逻辑（对标 OpsMini sentinel/filewatch.go 的
// webshellPatterns / scoreScript）。扫描入口按平台分文件实现：
//   - filewatch_linux.go：WebRoots 新脚本扫描 + authorized_keys mtime 监控；
//   - filewatch_windows.go：关键文件 FIM（启动项 / 计划任务 / PowerShell profile）。
//
// 语义对齐 OpsMini：kind=file 的信号是「安全发现」（WebShell / 关键文件 /
// 认证后门），不是配置变更——配置变更走 change 源（kind=change）。

import (
	"os"
	"strings"
	"time"
)

// scriptExt 是文档根目录里不应凭空出现的 Web 脚本扩展名。
var scriptExt = map[string]bool{
	".php": true, ".phtml": true, ".php5": true, ".jsp": true, ".jspx": true,
	".aspx": true, ".ashx": true, ".asp": true, ".cgi": true, ".pl": true,
	".py": true, ".sh": true,
}

// webshellPatterns 是内容启发式特征。命中 ≥2 个（或命中 1 个强特征）判高危；
// 单个弱特征保持 medium，让正常上传不惊动人。
var webshellPatterns = []struct {
	Needle string
	Strong bool
}{
	{"eval($_POST", true},
	{"eval($_REQUEST", true},
	{"eval($_GET", true},
	{"assert($_POST", true},
	{"base64_decode(", false},
	{"gzinflate(base64", true},
	{"str_rot13(", false},
	{"shell_exec(", false},
	{"passthru(", false},
	{"preg_replace(\"/e", true},
	{"ProcessStartInfo", false},
	{"Runtime.getRuntime().exec", false},
	{"Request.Item[", false},
	{"/dev/tcp/", true},
}

// scoreScriptBytes 统计缓冲区里的 webshell 特征命中数（导出为纯函数便于测试）。
func scoreScriptBytes(buf []byte) (strong bool, hits int) {
	body := string(buf)
	if len(body) == 0 {
		return false, 0
	}
	for _, p := range webshellPatterns {
		if strings.Contains(body, p.Needle) ||
			strings.Contains(strings.ToLower(body), strings.ToLower(p.Needle)) {
			hits++
			if p.Strong {
				strong = true
			}
		}
	}
	return strong, hits
}

// scoreScript 读取文件头部 64KB 并统计特征命中。
func scoreScript(path string) (strong bool, hits int) {
	f, err := os.Open(path)
	if err != nil {
		return false, 0
	}
	defer f.Close()
	buf := make([]byte, 64<<10)
	n, _ := f.Read(buf)
	return scoreScriptBytes(buf[:n])
}

// fileStateRecord 是 FIM/脚本扫描的单文件观测。
type fileStateRecord struct {
	MTime int64 `json:"mtime"`
	Size  int64 `json:"size"`
}

// fileWatchPersisted 是 filewatch 的落盘状态（路径 → mtime/size）。
type fileWatchPersisted struct {
	SavedAt time.Time                `json:"savedAt"`
	Files   map[string]fileStateRecord `json:"files"`
	// KeyMod 是 authorized_keys 上次的 mtime（仅 Linux 使用）。
	KeyMod int64 `json:"keyMod"`
}
