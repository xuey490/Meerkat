// Package pgtest 为 server 模块需要真实 PostgreSQL 的测试提供隔离会话
// （参照 webserver/internal/testutil/pgtest 的思路，server 模块内自建，不跨模块引用）。
//
// 用法与边界：
//   - 仅当环境变量 COLLECTOR_TEST_PG_DSN 指向可连接的 PostgreSQL 时测试才运行，
//     否则一律 t.Skip——保证 `go test ./...` 在没有数据库的环境稳定通过；
//   - 隔离方式用「独立 schema + search_path」而不是新建 database：前者不需要
//     建库权限，且内嵌 SQL 里的裸表名会自动落到该 schema，业务 SQL 无需改写。
package pgtest

import (
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// envDSN 是启用 PostgreSQL 集成测试的环境变量（完整连接串）。
const envDSN = "COLLECTOR_TEST_PG_DSN"

// schemaSeq 给同一进程内的多个用例生成不同的 schema 名，避免并发测试撞名。
var schemaSeq atomic.Int64

// Open 创建一个只属于当前测试的 PostgreSQL 会话。
//
// 每个用例拿到独立 schema，测试结束自动 DROP SCHEMA ... CASCADE，
// 因此用例之间不会互相污染，也不需要手工清库。
func Open(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := strings.TrimSpace(os.Getenv(envDSN))
	if dsn == "" {
		t.Skipf("跳过 PostgreSQL 集成测试：未设置 %s", envDSN)
	}
	schema := fmt.Sprintf("collector_test_%d_%d", time.Now().UnixNano()%1_000_000_000, schemaSeq.Add(1))

	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatalf("连接测试 PostgreSQL 失败（可用 %s 指定连接串）: %v", envDSN, err)
	}
	if err := admin.Exec("CREATE SCHEMA " + quoteIdent(schema)).Error; err != nil {
		closeDB(admin)
		t.Fatalf("创建测试 schema %s 失败: %v", schema, err)
	}

	// search_path 写在连接串里而不是执行 SET：GORM 会用连接池里的多条连接，
	// 会话级的 SET 只对其中一条生效，其余连接仍会落到 public schema。
	db, err := gorm.Open(postgres.Open(appendSearchPath(dsn, schema)), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		dropSchema(admin, schema)
		closeDB(admin)
		t.Fatalf("打开测试库失败: %v", err)
	}

	t.Cleanup(func() {
		closeDB(db)
		dropSchema(admin, schema)
		closeDB(admin)
	})
	return db
}

// appendSearchPath 按连接串形式（URL 或 keyword/value）追加 search_path。
func appendSearchPath(dsn, schema string) string {
	if strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://") {
		separator := "?"
		if strings.Contains(dsn, "?") {
			separator = "&"
		}
		return dsn + separator + "search_path=" + url.QueryEscape(schema)
	}
	return dsn + " search_path=" + schema
}

// quoteIdent 引用 SQL 标识符。
func quoteIdent(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}

// dropSchema 删除测试 schema 及其全部对象。
func dropSchema(admin *gorm.DB, schema string) {
	if admin == nil {
		return
	}
	_ = admin.Exec("DROP SCHEMA IF EXISTS " + quoteIdent(schema) + " CASCADE").Error
}

// closeDB 关闭连接池。
func closeDB(db *gorm.DB) {
	if db == nil {
		return
	}
	if sqlDB, err := db.DB(); err == nil {
		_ = sqlDB.Close()
	}
}
