#requires -Version 7.2
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
Push-Location (Join-Path $PSScriptRoot '..')
$oldPath = $env:PATH
try {
    if ($IsWindows -and (Test-Path .tools/go/bin/go.exe)) {
        $env:PATH = "$(Resolve-Path .tools/go/bin);$oldPath"
    }
    Write-Output "Foundation verification started at $([DateTime]::UtcNow.ToString('o'))"
    go version
    if ($LASTEXITCODE) { throw 'Go is unavailable' }
    docker compose version
    if ($LASTEXITCODE) { throw 'Docker Compose is unavailable' }
    go mod verify
    if ($LASTEXITCODE) { throw 'Module verification failed' }
    $unformatted = gofmt -l cmd internal
    if ($LASTEXITCODE -or $unformatted) { throw "Run gofmt on: $unformatted" }
    go build ./...
    if ($LASTEXITCODE) { throw 'Build failed' }
    go vet ./...
    if ($LASTEXITCODE) { throw 'go vet failed' }
    go test -count=1 -v ./...
    if ($LASTEXITCODE) { throw 'Go tests failed' }
    & ./tests/tenants.ps1
    Write-Output "PASS foundation at $([DateTime]::UtcNow.ToString('o'))"
} finally {
    $env:PATH = $oldPath
    Pop-Location
}
