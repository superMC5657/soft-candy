# Lightweight CI check without external services:
#   go vet, go test, frontend production build.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Push-Location $root
try {
    if (-not $env:GOCACHE) {
        $env:GOCACHE = Join-Path $env:TEMP 'soft-candy-go-cache'
        New-Item -ItemType Directory -Force -Path $env:GOCACHE | Out-Null
    }
    Write-Host '[ci] go vet'
    go vet ./...
    Write-Host '[ci] go test'
    go test ./...
    Write-Host '[ci] npm build'
    Push-Location web
    try { npm run build } finally { Pop-Location }
    Write-Host '[ci] docs consistency'
    & (Join-Path $PSScriptRoot 'check-docs.ps1')
    Write-Host '[ci] ok'
} finally {
    Pop-Location
}
