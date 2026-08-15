# 软糖铺本地开发环境一键启动/停止
#
# 用法：
#   pwsh scripts/dev.ps1        启动：PostgreSQL(Docker) + Go 后端(:8080) + 前端(:5173)
#   pwsh scripts/dev.ps1 -Stop  停止：前端 + 后端 + 数据库容器（数据卷保留）
#
# 日志：.dev/backend.log、.dev/web.log；进程 PID 记录在 .dev/ 下，供 -Stop 使用。
param([switch]$Stop)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$devDir = Join-Path $root '.dev'
$backendBinary = Join-Path $devDir 'backend.exe'
$devEnvFile = Join-Path $root '.env.dev'
New-Item -ItemType Directory -Force -Path $devDir | Out-Null

function Say([string]$msg) { Write-Host "[dev] $msg" }

function Load-EnvFile([string]$path) {
    if (-not (Test-Path $path)) { return }
    foreach ($line in Get-Content $path) {
        $line = $line.Trim()
        if ($line -eq '' -or $line.StartsWith('#')) { continue }
        $sep = $line.IndexOf('=')
        if ($sep -le 0) { continue }
        $key = $line.Substring(0, $sep).Trim()
        $value = $line.Substring($sep + 1).Trim()
        if ($value.Length -ge 2 -and (($value[0] -eq '"' -and $value[$value.Length - 1] -eq '"') -or ($value[0] -eq "'" -and $value[$value.Length - 1] -eq "'"))) {
            $value = $value.Substring(1, $value.Length - 2)
        }
        Set-Item -Path "Env:$key" -Value $value
    }
}

function Http-Up([string[]]$urls) {
    foreach ($url in $urls) {
        try {
            Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 2 | Out-Null
            return $url
        }
        catch { }
    }
    return $null
}

function Wait-Http([string[]]$urls, [string]$name, [int]$timeoutSec = 180) {
    # 用 HTTP 探测而非 TCP：vite 可能只监听 IPv6 ::1 或 IPv4 127.0.0.1，
    # 因此按 localhost / 127.0.0.1 / [::1] 依次探测
    $deadline = (Get-Date).AddSeconds($timeoutSec)
    while ((Get-Date) -lt $deadline) {
        $url = Http-Up $urls
        if ($url) { Say "$name 就绪 $url"; return $true }
        Start-Sleep 1
    }
    Say "$name 启动超时（$($urls -join ' / ')），请查看 .dev 下日志"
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
        # 容器名可能被 docker-compose.yml 改掉，改用 compose 查询实际容器 ID
        $container = (& docker compose --env-file $devEnvFile ps -q postgres 2>$null | Select-Object -First 1)
        if ($container) {
            $status = docker inspect --format '{{.State.Health.Status}}' $container 2>$null
            if ($status -eq 'healthy') { Say 'PostgreSQL 就绪 :5432'; return $true }
        }
        Start-Sleep 2
    }
    Say 'PostgreSQL 启动超时，请检查 docker compose ps / logs'
    return $false
}

# 前后端可用性探测地址（启动预检、等待就绪、停止后复查共用）
$checks = @(
    @{
        Name = '后端 :8080'
        Urls = @('http://127.0.0.1:8080/api/v1/apps')
    }
    @{
        Name = '前端 :5173'
        Urls = @('http://localhost:5173/', 'http://127.0.0.1:5173/', 'http://[::1]:5173/')
    }
)

# ---------- 停止 ----------
if ($Stop) {
    Say '停止前端与后端…'
    Stop-ByPidFile (Join-Path $devDir 'web.pid')
    Stop-ByPidFile (Join-Path $devDir 'backend.pid')
    foreach ($check in $checks) {
        if (Http-Up $check.Urls) { Say "警告: $($check.Name) 仍在运行（可能非本脚本启动），请手动处理" }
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
foreach ($check in $checks) {
    if (Http-Up $check.Urls) {
        Say "$($check.Name) 已在运行。先运行 'pwsh scripts/dev.ps1 -Stop'，或手动停止占用进程"
        exit 1
    }
}

if (-not (Test-Path $devEnvFile)) {
    Say '缺少 .env.dev，请先按 docs/project-status.md 创建本地开发环境文件'
    exit 1
}
Load-EnvFile $devEnvFile

Say '启动 PostgreSQL 容器…'
Push-Location $root; docker compose --env-file $devEnvFile up -d; Pop-Location
if (-not (Wait-DbHealthy)) { exit 1 }

# 后端环境变量由 .env.dev 注入，包含 APP_ENV 与数据库连接

Say '构建 Go 后端（go build -o .dev/backend.exe .）…'
Push-Location $root
& go build -o $backendBinary .
$buildExit = $LASTEXITCODE
Pop-Location
if ($buildExit -ne 0) {
    Say 'Go 后端构建失败，请查看上方错误'
    exit 1
}

Say '启动 Go 后端（.dev/backend.exe）…'
$backend = Start-Process -FilePath $backendBinary -WorkingDirectory $root `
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

$ok = (Wait-Http $checks[0].Urls $checks[0].Name) -and (Wait-Http $checks[1].Urls $checks[1].Name)
if (-not $ok) { exit 1 }

Say ''
Say '全部就绪：'
Say '  商店前台   http://localhost:5173/'
Say '  管理后台   http://localhost:5173/admin/login'
if ($env:ADMIN_TOTP_ENABLED -eq 'true') {
    Say "  管理登录   密码 devpassword + 动态码（go run ./scripts/totcp $env:ADMIN_TOTP_SECRET）"
}
else {
    Say '  管理登录   密码 devpassword'
}
Say '  日志       .dev/backend.log、.dev/web.log'
Say '  停止       pwsh scripts/dev.ps1 -Stop'
