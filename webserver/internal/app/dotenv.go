package app

import (
	"bufio"
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
)

// LoadDotEnv 加载仓库根目录（或工作目录）的 .env 到进程环境变量。
//
// 背景：密钥（JWT、凭据加密主密钥、PG 口令、InfluxDB token、Collector 管理令牌）
// 不再写入 yaml 配置文件，统一收敛到仓库根目录 .env（已被 .gitignore 排除），
// 由 webserver 与 collector 启动时自动加载。
//
// 查找顺序：MONITOR_ENV_FILE 显式指定 → ./.env → ../.env → ../../.env，取第一个存在的文件。
// 解析规则：
//   - 只补缺：真实环境变量优先（os.LookupEnv 已存在则不覆盖），与 LoadConfig 的覆盖顺序一致；
//   - 支持 # 注释、空行、KEY=VALUE（值两侧成对的单/双引号去除）、CRLF、UTF-8 BOM；
//   - 找不到 .env 时静默返回——必填密钥的空值校验由 LoadConfig 统一报错，并给出修复指引。
func LoadDotEnv() {
	paths := make([]string, 0, 4)
	if explicit := strings.TrimSpace(os.Getenv("MONITOR_ENV_FILE")); explicit != "" {
		paths = append(paths, explicit)
	} else {
		paths = append(paths, ".env", filepath.Join("..", ".env"), filepath.Join("..", "..", ".env"))
	}
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // UTF-8 BOM（记事本保存常见）
		scanner := bufio.NewScanner(bytes.NewReader(data))
		for scanner.Scan() {
			line := strings.TrimSpace(strings.TrimSuffix(scanner.Text(), "\r"))
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			if len(value) >= 2 {
				if (value[0] == '"' && value[len(value)-1] == '"') ||
					(value[0] == '\'' && value[len(value)-1] == '\'') {
					value = value[1 : len(value)-1]
				}
			}
			if key == "" {
				continue
			}
			// 只补缺：真实环境变量（非空）优先；已存在但为空的变量视为未设置，
			// 允许 .env 填充——启动脚本可能先导出了空值占位。
			if existing, exists := os.LookupEnv(key); exists && existing != "" {
				continue
			}
			if err := os.Setenv(key, value); err != nil {
				slog.Warn(".env 变量写入进程环境失败", "key", key, "err", err)
			}
		}
		slog.Info("已加载 .env 密钥文件", "path", path)
		return
	}
}
