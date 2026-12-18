package config

import (
	"os"
	"strings"
)

// LoadDotEnv 按固定顺序查找并加载第一个存在的 .env 文件：
// MONITOR_ENV_FILE 环境变量 → ./.env → ../.env → ../../.env（找到即止）。
//
// 用途：Postgres 密码 / InfluxDB token / admin_token 等密钥统一放仓库根目录
// .env（MONITOR_POSTGRES_PASSWORD / MONITOR_INFLUX_TOKEN /
// MONITOR_COLLECTOR_ADMIN_TOKEN），启动时在读取 YAML 配置之前自动注入环境变量，
// 使密钥不必落入版本库（server/configs/server.local.yaml 中的对应字段留空）。
//
// 解析规则：
//   - 仅处理 KEY=VALUE 行；支持 # 注释行与空行；
//   - 自动去除 UTF-8 BOM、行尾 \r（CRLF）、键值两侧空白，以及值两侧成对的单/双引号；
//   - 不覆盖已存在的真实环境变量（真实环境变量优先于 .env 文件）。
//
// 返回实际加载的文件路径；未找到任何文件时返回空字符串（静默跳过，不报错）。
func LoadDotEnv() string {
	candidates := make([]string, 0, 4)
	if custom := os.Getenv("MONITOR_ENV_FILE"); custom != "" {
		candidates = append(candidates, custom)
	}
	candidates = append(candidates, ".env", "../.env", "../../.env")
	for _, path := range candidates {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		parseDotEnv(data, func(key, value string) {
			// 只补缺：真实环境变量（非空）优先；已存在但为空的变量视为未设置，
			// 允许 .env 填充——启动脚本可能先导出了空值占位。
			if existing, exists := os.LookupEnv(key); !exists || existing == "" {
				_ = os.Setenv(key, value)
			}
		})
		return path
	}
	return ""
}

// utf8BOM 是 UTF-8 字节序标记（EF BB BF），.env 文件开头出现时需去除。
var utf8BOM = string([]byte{0xEF, 0xBB, 0xBF})

// parseDotEnv 解析 .env 文本并对每个键值对回调 set；纯解析逻辑，不触碰进程环境。
func parseDotEnv(data []byte, set func(key, value string)) {
	text := strings.TrimPrefix(string(data), utf8BOM)
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		set(key, trimEnvQuotes(strings.TrimSpace(value)))
	}
}

// trimEnvQuotes 去除值两侧成对的单引号或双引号。
func trimEnvQuotes(value string) string {
	if len(value) >= 2 {
		if (value[0] == '"' && value[len(value)-1] == '"') ||
			(value[0] == '\'' && value[len(value)-1] == '\'') {
			return value[1 : len(value)-1]
		}
	}
	return value
}
