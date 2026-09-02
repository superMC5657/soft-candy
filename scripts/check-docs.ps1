# Documentation drift check (grep-level, no external services).
# Scans LIVE docs only — docs/changelog.md and .scratch/ are historical records
# and intentionally excluded, so stale values there don't fail the build.
# Checked invariants:
#   1. --accent token in web/src/styles/global.css matches docs/frontend-design.md
#   2. schema.sql activation_limit DEFAULT matches the live-doc "默认 3 台" wording
#   3. admin API paths documented in docs/api.md exist in internal/api routes
#   4. every file/dir linked from README's doc index exists
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root
$fail = 0
function Assert-True([string]$desc, [bool]$cond) {
    if ($cond) { Write-Host "[docs] ok: $desc" }
    else { Write-Host "[docs] FAIL: $desc"; $script:fail = 1 }
}

# 1. accent token: global.css is the source of truth
$accent = (Select-String -Path 'web/src/styles/global.css' -Pattern '--accent:\s*(#[0-9a-fA-F]{6})').Matches[0].Groups[1].Value.ToLowerInvariant()
$designAccent = (Select-String -Path 'docs/frontend-design.md' -Pattern '--accent[^\n]*?(#[0-9a-fA-F]{6})').Matches[0].Groups[1].Value.ToLowerInvariant()
Assert-True "frontend-design.md accent ($designAccent) == global.css --accent ($accent)" ($accent -eq $designAccent)

# 2. default activation device count: schema default vs live docs
$schemaDefault = (Select-String -Path 'sql/schema.sql' -Pattern 'activation_limit INT NOT NULL DEFAULT (\d+)').Matches[0].Groups[1].Value
Assert-True "schema.sql apps.activation_limit DEFAULT is 3 (2.52 口径)" ($schemaDefault -eq '3')
$liveDocs = Get-ChildItem 'docs/*.md', 'README.md', 'CONTEXT.md' | Where-Object { $_.Name -ne 'changelog.md' }
$staleCount = ($liveDocs | Select-String -Pattern '默认 ?2 ?台|2 台设备' -SimpleMatch:$false | Measure-Object).Count
Assert-True "live docs contain no stale '默认 2 台 / 2 台设备' wording" ($staleCount -eq 0)

# 3. admin API paths documented in api.md must exist in Go routes
$goRoutes = (Get-ChildItem 'internal/api/*.go' | Select-String -Pattern '.{0,}').Line -join "`n"
foreach ($p in @('max-devices', 'sync-max-devices', 'analytics/summary', 'analytics/export', 'analytics-token')) {
    $inDoc = (Select-String -Path 'docs/api.md' -Pattern $p -SimpleMatch | Measure-Object).Count -gt 0
    $inCode = $goRoutes.Contains($p)
    Assert-True "api.md path '$p' exists in internal/api (doc=$inDoc code=$inCode)" ($inDoc -and $inCode)
}

# 4. README doc index links resolve
$readmeLinks = Select-String -Path 'README.md' -Pattern '\]\((docs/[^)#]+|CONTEXT\.md)\)' -AllMatches |
    ForEach-Object { $_.Matches } | ForEach-Object { $_.Groups[1].Value } | Sort-Object -Unique
foreach ($link in $readmeLinks) {
    Assert-True "README index link exists: $link" (Test-Path $link)
}

if ($fail -ne 0) { throw 'doc consistency check failed' }
Write-Host '[docs] all checks passed'
