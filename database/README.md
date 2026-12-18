# Meerkat 数据库结构管理

本目录是数据库结构的**唯一权威来源**。旧的 `init.sql`（DROP+CASCADE 全量快照）已废除——它会在误用时静默清空目标库，且无法表达增量变更。

## 目录结构

```
database/
├── baseline/
│   ├── 001_schema.sql      # 全量结构（pg_dump --schema-only，2026-12-17 基线）
│   ├── 002_seed.sql        # 种子数据（菜单/角色/字典/告警规则/危险命令库等参考数据；
│   │                       #   sa_system_user 有意排除，admin 由 webserver 首启自建）
│   └── 003_sequences.sql   # 种子导入后的 serial/identity 序列推进
├── migrations/             # 增量迁移：NNN_描述.sql，只增不改
├── migrate.ps1 / migrate.sh  # 迁移执行器（见下）
└── README.md
```

## 规则（红线）

1. **基线文件不可修改**：`baseline/` 三份文件由 pg_dump 从基线库导出，任何人都不得手改。需要变更结构时，一律新增迁移脚本。
2. **迁移脚本只增不改**：`migrations/NNN_描述.sql` 按文件名升序执行、每个文件包在一个事务里、执行记录写入 `schema_migrations` 表。**已应用过的迁移永不修改**——发现写错了，追加一个新迁移来纠正。
3. **一个迁移一件事**：命名建议 `001_add_index_agents_online.sql` 这样的"序号_动词_对象"格式。
4. **新装环境一次性导入基线 + 全部迁移**（执行器自动完成），**已有环境只执行迁移**。

## 执行器用法

```powershell
# Windows
powershell -ExecutionPolicy Bypass -File database\migrate.ps1                 # 应用全部未执行迁移
powershell -ExecutionPolicy Bypass -File database\migrate.ps1 -Status         # 查看待执行
powershell -ExecutionPolicy Bypass -File database\migrate.ps1 -AdoptBaseline  # 已有库首次接入：只记账不重放基线
```
```bash
# Linux
bash database/migrate.sh            # / --status / --adopt-baseline
```

连接参数来自仓库根目录 `.env`（`MONITOR_POSTGRES_PASSWORD`）或环境变量（`MONITOR_PG_HOST/PORT/USER/DB`、`MONITOR_PG_BIN` 指定 psql 路径）。

## 何时需要重新导出基线

只有一种情况：**决定不再支持从更早版本增量升级**、需要重置迁移历史时（例如发布 2.0 大版本）。流程：在基线库上应用全部迁移 → 用 `pg_dump --schema-only` 重新导出 001 → 清空 `migrations/`（其效果已并入新基线）→ 更新本文件中的基线日期。

## 种子数据边界

002 只包含**参考/配置数据**（菜单、角色及菜单绑定、字典、部门/岗位/租户框架、系统配置、危险命令库、告警规则、事件中心策略等）。以下内容**有意不进基线**：用户表（含密码哈希）、通知渠道（含加密凭据）、远端连接配置（含加密凭据）、以及全部运行时数据（agent 资产、指标收据、告警事件、审计、变更/事件中心流水、AI 会话等）。
