# Public UI/API smoke against a running server (default single binary :8080).
# Checks SPA routes, public apps API, and update-check endpoint contract.
param(
    [string]$BaseUrl = 'http://localhost:8080'
)

$ErrorActionPreference = 'Stop'

function Check-Url([string]$path, [int[]]$allowed = @(200)) {
    $url = "$BaseUrl$path"
    try {
        $res = Invoke-WebRequest -Uri $url -UseBasicParsing -TimeoutSec 10 -SkipHttpErrorCheck
    }
    catch {
        throw "Smoke failed: $url => $($_.Exception.Message)"
    }
    if ($res.StatusCode -notin $allowed) {
        throw "Smoke failed: $url => HTTP $($res.StatusCode)"
    }
    Write-Host "[smoke] $($res.StatusCode) $path"
    return $res
}

Check-Url '/' | Out-Null
Check-Url '/p/sujiya' | Out-Null
Check-Url '/faq' | Out-Null
Check-Url '/admin/login' | Out-Null
$apps = Check-Url '/api/v1/apps' | Out-Null
Check-Url '/api/v1/apps/sujiya/latest' @(200, 404) | Out-Null

Write-Host "[smoke] ok ($BaseUrl)"
