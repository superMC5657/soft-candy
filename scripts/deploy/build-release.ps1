# Build the deployable single binary: frontend assets + Go server.
$ErrorActionPreference = 'Stop'
$root = Split-Path (Split-Path $PSScriptRoot -Parent) -Parent
Push-Location $root
try {
    if (-not (Test-Path 'web\node_modules')) {
        Push-Location web
        try { npm install } finally { Pop-Location }
    }
    Push-Location web
    try { npm run build } finally { Pop-Location }

    New-Item -ItemType Directory -Force -Path 'dist' | Out-Null
    go build -o 'dist/soft-candy.exe' .
    Write-Host "Built dist/soft-candy.exe"
} finally {
    Pop-Location
}
