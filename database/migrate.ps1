# Meerkat 数据库迁移执行器（Windows）。
#
# 用法：
#   powershell -ExecutionPolicy Bypass -File database\migrate.ps1                     # 应用全部未执行的迁移
#   powershell -ExecutionPolicy Bypass -File database\migrate.ps1 -AdoptBaseline      # 已有库首次接入：跳过基线只记账
#   powershell -ExecutionPolicy Bypass -File database\migrate.ps1 -Status             # 只查看迁移状态
#
# 连接参数：优先环境变量 / 仓库根目录 .env（MONITOR_POSTGRES_PASSWORD），
# 其余 MONITOR_PG_HOST/PORT/USER/DB 缺省 localhost:5432 postgres/postgres。
# psql 位置：MONITOR_PG_BIN → PATH → E:\PostgreSQL\*\bin（本机惯例路径）。
param([switch]$AdoptBaseline, [switch]$Status)

$ErrorActionPreference = "Stop"
$Root = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot ".."))

# ---- .env 只补缺读取（与 scripts/gen-secrets 的键一致）----
function Read-DotEnvValue([string]$Path, [string]$Key) {
    if (-not (Test-Path $Path)) { return $null }
    foreach ($line in Get-Content -LiteralPath $Path) {
        if ($line -match ('^\s*' + $Key + '\s*=\s*(.+?)\s*$')) {
            $value = $Matches[1].Trim()
            if (($value.StartsWith('"') -and $value.EndsWith('"') -and $value.Length -ge 2) -or
                ($value.StartsWith("'") -and $value.EndsWith("'") -and $value.Length -ge 2)) {
                $value = $value.Substring(1, $value.Length - 2)
            }
            if ($value) { return $value }
            return $null
        }
    }
    return $null
}
foreach ($kv in @(@("MONITOR_POSTGRES_PASSWORD", "PGPASSWORD"), @("MONITOR_PG_HOST", "MONITOR_PG_HOST"),
                 @("MONITOR_PG_PORT", "MONITOR_PG_PORT"), @("MONITOR_PG_USER", "MONITOR_PG_USER"),
                 @("MONITOR_PG_DB", "MONITOR_PG_DB"))) {
    $fromEnv = Read-DotEnvValue (Join-Path $Root ".env") $kv[0]
    if ($fromEnv -and -not [Environment]::GetEnvironmentVariable($kv[1])) {
        if ($kv[0] -eq "MONITOR_POSTGRES_PASSWORD") { $env:PGPASSWORD = $fromEnv } else { Set-Item -Path ("Env:" + $kv[1]) -Value $fromEnv }
    }
}
$env:MONITOR_PG_HOST = if ($env:MONITOR_PG_HOST) { $env:MONITOR_PG_HOST } else { "localhost" }
$env:MONITOR_PG_PORT = if ($env:MONITOR_PG_PORT) { $env:MONITOR_PG_PORT } else { "5432" }
$env:MONITOR_PG_USER = if ($env:MONITOR_PG_USER) { $env:MONITOR_PG_USER } else { "postgres" }
$env:MONITOR_PG_DB   = if ($env:MONITOR_PG_DB)   { $env:MONITOR_PG_DB }   else { "postgres" }

$psql = $null
foreach ($cand in @($env:MONITOR_PG_BIN,
                    (Join-Path $Root "setup\third_party\postgresql\bin\psql.exe"),
                    "E:\PostgreSQL\18\bin\psql.exe") + @((Get-Command psql -ErrorAction SilentlyContinue).Source)) {
    if ($cand -and (Test-Path -LiteralPath $cand)) { $psql = $cand; break }
}
if (-not $psql) { throw "找不到 psql：请设置 MONITOR_PG_BIN 或将其加入 PATH" }

function Invoke-PsqlFile([string]$File) {
    & $psql -U $env:MONITOR_PG_USER -h $env:MONITOR_PG_HOST -p $env:MONITOR_PG_PORT -d $env:MONITOR_PG_DB `
        -v ON_ERROR_STOP=1 -q -1 -f $File
    if ($LASTEXITCODE -ne 0) { throw "执行失败：$File（exit=$LASTEXITCODE）" }
}
function Invoke-PsqlScalar([string]$Sql) {
    & $psql -U $env:MONITOR_PG_USER -h $env:MONITOR_PG_HOST -p $env:MONITOR_PG_PORT -d $env:MONITOR_PG_DB `
        -tAc $Sql
    if ($LASTEXITCODE -ne 0) { throw "查询失败：$Sql" }
}

# ---- 迁移账本 ----
$applied = @{}
try {
    $rows = Invoke-PsqlScalar "SELECT version FROM schema_migrations ORDER BY version;"
    foreach ($r in ($rows -split "`n")) { if ($r.Trim()) { $applied[$r.Trim()] = $true } }
} catch {
    Invoke-PsqlScalar "CREATE TABLE IF NOT EXISTS schema_migrations (version text PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now());" | Out-Null
    Write-Host "[OK] 已创建迁移账本 schema_migrations"
}

# ---- 基线：新装库导入一次；已有库用 -AdoptBaseline 记账跳过 ----
if (-not $applied["baseline"]) {
    if ($AdoptBaseline) {
        Invoke-PsqlScalar "INSERT INTO schema_migrations(version) VALUES ('baseline') ON CONFLICT DO NOTHING;" | Out-Null
        $applied["baseline"] = $true
        Write-Host "[OK] 已登记 baseline（既有库不重放）"
    } elseif ($Status) {
        Write-Host "[待执行] baseline（001_schema + 002_seed + 003_sequences）"
    } else {
        foreach ($f in @("baseline\001_schema.sql", "baseline\002_seed.sql", "baseline\003_sequences.sql")) {
            Write-Host "导入 $f ..."
            Invoke-PsqlFile (Join-Path $PSScriptRoot $f)
        }
        Invoke-PsqlScalar "INSERT INTO schema_migrations(version) VALUES ('baseline') ON CONFLICT DO NOTHING;" | Out-Null
        $applied["baseline"] = $true
        Write-Host "[OK] 基线导入完成"
    }
}

# ---- 增量迁移：migrations/*.sql 按文件名升序执行，每个文件一个事务 ----
$pending = @()
foreach ($f in (Get-ChildItem -LiteralPath (Join-Path $PSScriptRoot "migrations") -Filter "*.sql" | Sort-Object Name)) {
    if (-not $applied[$f.BaseName]) { $pending += $f }
}
if ($Status) {
    foreach ($f in $pending) { Write-Host "[待执行] $($f.BaseName)" }
    if (-not $pending) { Write-Host "无待执行迁移" }
    exit 0
}
foreach ($f in $pending) {
    Write-Host "应用迁移 $($f.BaseName) ..."
    Invoke-PsqlFile $f.FullName
    $v = Invoke-PsqlScalar "INSERT INTO schema_migrations(version) VALUES ('" + $f.BaseName.Replace("'", "''") + "') ON CONFLICT DO NOTHING RETURNING version;"
    Write-Host "[OK] $($f.BaseName)"
}
Write-Host "完成：$(if ($pending.Count -eq 0) { '无待执行迁移' } else { "本次应用 $($pending.Count) 个迁移" })"
