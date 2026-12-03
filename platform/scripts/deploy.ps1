param(
    [string]$RemoteHost = "ubuntu@43.142.114.211",
    [string]$RemoteDir = "/home/ubuntu/yulang-gps"
)

$ErrorActionPreference = "Stop"
$platformDir = Resolve-Path (Join-Path $PSScriptRoot "..")
$webDir = Join-Path $platformDir "web"
$buildDir = Join-Path $platformDir "build"
$binPath = Join-Path $buildDir "yulang-gps-platform"
$go = "C:\Program Files\Go\bin\go.exe"

Write-Host "1/4 Building Vue 3 frontend..." -ForegroundColor Cyan
Push-Location $webDir
try {
    pnpm build
} finally {
    Pop-Location
}

Write-Host "2/4 Running Go unit tests & cross-compiling Linux amd64 binary..." -ForegroundColor Cyan
Push-Location $platformDir
try {
    & $go test -count=1 ./...
    New-Item -ItemType Directory -Force -Path $buildDir | Out-Null
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    & $go build -trimpath -ldflags="-s -w" -o $binPath ./cmd/server
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}

Write-Host "3/4 Uploading binary, Dockerfile.platform, and scripts to $RemoteHost..." -ForegroundColor Cyan
Push-Location $platformDir
try {
    tar.exe -cf - build/yulang-gps-platform deploy/Dockerfile.platform deploy/start.sh deploy/stop.sh deploy/restart.sh deploy/status.sh | ssh $RemoteHost "rm -rf /tmp/yulang-deploy-stage && mkdir -p /tmp/yulang-deploy-stage && tar -xf - -C /tmp/yulang-deploy-stage"
} finally {
    Pop-Location
}

Start-Sleep -Seconds 6

Write-Host "4/4 Rebuilding and restarting platform container in Docker Compose..." -ForegroundColor Cyan
@'
set -euo pipefail
mkdir -p __REMOTE_DIR__/bin __REMOTE_DIR__/scripts
mv -f /tmp/yulang-deploy-stage/build/yulang-gps-platform __REMOTE_DIR__/bin/yulang-gps-platform.new
cp -f /tmp/yulang-deploy-stage/deploy/Dockerfile.platform __REMOTE_DIR__/Dockerfile.platform
cp -f /tmp/yulang-deploy-stage/deploy/*.sh __REMOTE_DIR__/scripts/
rm -rf /tmp/yulang-deploy-stage
sed -i 's/\r$//' __REMOTE_DIR__/scripts/*.sh __REMOTE_DIR__/Dockerfile.platform
chmod +x __REMOTE_DIR__/scripts/*.sh __REMOTE_DIR__/bin/yulang-gps-platform.new
mv -f __REMOTE_DIR__/bin/yulang-gps-platform.new __REMOTE_DIR__/bin/yulang-gps-platform
__REMOTE_DIR__/scripts/restart.sh
'@.Replace("__REMOTE_DIR__", $RemoteDir) | ssh $RemoteHost "tr -d '\r' | bash -s"

Write-Host "Docker Compose deploy complete!" -ForegroundColor Green
