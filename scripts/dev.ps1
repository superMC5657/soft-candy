# 软集本地开发环境一键启动/停止
#
# 用法：
#   pwsh scripts/dev.ps1        启动：PostgreSQL(Docker) + Go 后端(:8080) + 前端(:5173)
#   pwsh scripts/dev.ps1 -Down  停止：前端 + 后端 + 数据库容器（数据卷保留）
#
# 日志：.dev/backend.log、.dev/web.log；进程 PID 记录在 .dev/ 下，供 -Down 使用。
param([switch]$Down)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$devDir = Join-Path $root '.dev'
New-Item -ItemType Directory -Force -Path $devDir | Out-Null

function Say([string]$msg) { Write-Host "[dev] $msg" }

function Http-Up([string]$url) {
    try { Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 2 | Out-Null; return $true }
    catch { return $false }
}

function Wait-Http([string]$url, [string]$name, [int]$timeoutSec = 180) {
    # 用 HTTP 探测而非 TCP：vite 可能仅监听 IPv6 ::1，127.0.0.1 连不上但实际可用
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    while ((Get-Date) -lt $deadline) {
        if (Http-Up $url) { Say "$name 就绪 $url"; return $true }
        Start-Sleep 1
    }
    Say "$name 启动超时（$url），请查看 .dev 下日志"
    return $false
}

# 递归结束进程树（npm/go 会派生子进程，只杀父进程不够）
function Stop-ProcessTree([int]$pid_) {
    Get-CimInstance Win32_Process -ErrorAction SilentlyContinue |
        Where-Object { $_.ParentProcessId -eq $pid_ } |
        ForEach-Object { Stop-ProcessTree $_.ProcessId }
    Stop-Process -Id $pid_ -Force -ErrorAction SilentlyContinue
}

function Stop-ByPidFile([string]$file) {
    if (-not (Test-Path $file)) { return }
    $pid_ = [int](Get-Content $file -First 1)
    if (Get-Process -Id $pid_ -ErrorAction SilentlyContinue) {
        Stop-ProcessTree $pid_
    }
    Remove-Item $file -ErrorAction SilentlyContinue
}

function Wait-DbHealthy([int]$timeoutSec = 120) {
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    while ((Get-Date) -lt $deadline) {
        $status = docker inspect --format '{{.State.Health.Status}}' ruanji-postgres 2>$null
        if ($status -eq 'healthy') { Say 'PostgreSQL 就绪 :5432'; return $true }
        Start-Sleep 2
    }
    Say 'PostgreSQL 启动超时，请检查 docker compose ps / logs'
    return $false
}

# 前后端可用性探测地址（启动预检、等待就绪、停止后复查共用）
$checks = @{
    'http://127.0.0.1:8080/api/v1/apps' = '后端 :8080'
    'http://localhost:5173/'            = '前端 :5173'
}

# ---------- 停止 ----------
if ($Down) {
    Say '停止前端与后端…'
    Stop-ByPidFile (Join-Path $devDir 'web.pid')
    Stop-ByPidFile (Join-Path $devDir 'backend.pid')
    foreach ($kv in $checks.GetEnumerator()) {
        if (Http-Up $kv.Key) { Say "警告: $($kv.Value) 仍在运行（可能非本脚本启动），请手动处理" }
    }
    Say '停止数据库容器…'
    Push-Location $root; docker compose stop; Pop-Location
    Say '已全部停止（数据卷保留，下次启动数据仍在）'
    return
}

# ---------- 启动 ----------
Say '环境检查…'
foreach ($cmd in 'docker', 'go', 'node') {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        Say "缺少 $cmd，请先安装"; exit 1
    }
}
foreach ($kv in $checks.GetEnumerator()) {
    if (Http-Up $kv.Key) {
        Say "$($kv.Value) 已在运行。先运行 'pwsh scripts/dev.ps1 -Down'，或手动停止占用进程"
        exit 1
    }
}

Say '启动 PostgreSQL 容器…'
Push-Location $root; docker compose up -d; Pop-Location
if (-not (Wait-DbHealthy)) { exit 1 }

# 后端环境变量（与 docs/project-status.md 第 3 节一致；仅本地开发用）
$env:PORT = '8080'
$env:SITE_BASE_URL = 'http://localhost:5173'
$env:STORE_DRIVER = 'postgres'
$env:DATABASE_URL = 'postgres://ruanji:ruanji_dev_password@localhost:5432/ruanji?sslmode=disable'
$env:PAYMENT_PROVIDER = 'mock'
$env:MAIL_PROVIDER = 'console'
$env:ADMIN_PASSWORD = 'devpassword'
$env:ADMIN_TOTP_SECRET = 'JBSWY3DPEHPK3PXP'
$env:ADMIN_JWT_SECRET = 'dev-jwt-secret'

Say '启动 Go 后端（go run .）…'
$backend = Start-Process -FilePath 'go' -ArgumentList 'run', '.' -WorkingDirectory $root `
    -WindowStyle Hidden -PassThru `
    -RedirectStandardOutput (Join-Path $devDir 'backend.log') `
    -RedirectStandardError (Join-Path $devDir 'backend.err.log')
$backend.Id | Set-Content (Join-Path $devDir 'backend.pid')

if (-not (Test-Path (Join-Path $root 'web/node_modules'))) {
    Say '首次运行：安装前端依赖（npm install）…'
    Push-Location (Join-Path $root 'web'); npm install; Pop-Location
}

Say '启动前端（vite dev）…'
# npm 在 Windows 上是 .cmd 脚本，Start-Process 无法直接执行，需经 cmd /c 启动
$web = Start-Process -FilePath 'cmd' -ArgumentList '/c', 'npm', 'run', 'dev' -WorkingDirectory (Join-Path $root 'web') `
    -WindowStyle Hidden -PassThru `
    -RedirectStandardOutput (Join-Path $devDir 'web.log') `
    -RedirectStandardError (Join-Path $devDir 'web.err.log')
$web.Id | Set-Content (Join-Path $devDir 'web.pid')

$ok = (Wait-Http 'http://127.0.0.1:8080/api/v1/apps' '后端') -and (Wait-Http 'http://localhost:5173/' '前端')
if (-not $ok) { exit 1 }

Say ''
Say '全部就绪：'
Say '  商店前台   http://localhost:5173/'
Say '  管理后台   http://localhost:5173/admin/login'
Say "  管理登录   密码 devpassword + 动态码（go run ./scripts/totcp $env:ADMIN_TOTP_SECRET）"
Say '  日志       .dev/backend.log、.dev/web.log'
Say '  停止       pwsh scripts/dev.ps1 -Down'
