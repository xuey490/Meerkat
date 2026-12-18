# 增量迁移目录

- 文件命名：`NNN_简短描述.sql`（如 `001_add_agents_archived_at.sql`），按文件名升序执行。
- 只增不改：已应用的迁移**永不修改**；写错了就追加新迁移纠正。
- 每个文件整体包在一个事务中执行（执行器自动 `-1`），失败即中止、不记账，修复后重跑。
- 执行记录在目标库 `schema_migrations` 表，可用 `migrate.ps1 -Status` / `migrate.sh --status` 查看。
- 需要数据回填（不只改结构）时，直接在迁移里写 `INSERT/UPDATE` 语句，同样受事务保护。
