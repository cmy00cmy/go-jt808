param(
    [string]$RemoteHost = "ubuntu@43.142.114.211",
    [string]$RemoteDir = "/home/ubuntu/yulang-gps"
)

$ErrorActionPreference = "Stop"
$platformDir = Resolve-Path (Join-Path $PSScriptRoot "..")
$webDir = Join-Path $platformDir "web"
$buildDir = Join-Path $platformDir "build"
$binPath = Join-Path $buildDir "yulang-gps-platform"
$bundleRel = "build/deploy-bundle.tar.gz"
$bundlePath = Join-Path $buildDir "deploy-bundle.tar.gz"
$go = "C:\Program Files\Go\bin\go.exe"

Write-Host "1/4 Building Vue 3 frontend..." -ForegroundColor Cyan
Push-Location $webDir
try {
    pnpm build
    if ($LASTEXITCODE -ne 0) { throw "pnpm build failed with exit code $LASTEXITCODE" }
} finally {
    Pop-Location
}

Write-Host "2/4 Running Go unit tests & cross-compiling Linux amd64 binary..." -ForegroundColor Cyan
Push-Location $platformDir
try {
    & $go test -count=1 ./...
    if ($LASTEXITCODE -ne 0) { throw "go test failed with exit code $LASTEXITCODE" }
    New-Item -ItemType Directory -Force -Path $buildDir | Out-Null
    $env:GOOS = "linux"
    $env:GOARCH = "amd64"
    $env:CGO_ENABLED = "0"
    & $go build -trimpath -ldflags="-s -w" -o $binPath ./cmd/server
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}

Write-Host "3/4 Packaging and uploading bundle via scp to $RemoteHost..." -ForegroundColor Cyan
Push-Location $platformDir
try {
    if (Test-Path $bundlePath) { Remove-Item $bundlePath -Force }
    tar.exe -czf $bundleRel build/yulang-gps-platform deploy/Dockerfile.platform deploy/start.sh deploy/stop.sh deploy/restart.sh deploy/status.sh
    if ($LASTEXITCODE -ne 0) { throw "tar.exe failed with exit code $LASTEXITCODE" }
    scp $bundleRel "${RemoteHost}:/tmp/deploy-bundle.tar.gz"
    if ($LASTEXITCODE -ne 0) { throw "scp failed with exit code $LASTEXITCODE" }
} finally {
    if (Test-Path $bundlePath) { Remove-Item $bundlePath -Force }
    Pop-Location
}

Start-Sleep -Seconds 5

Write-Host "4/4 Backing up old binary, rebuilding and restarting platform container..." -ForegroundColor Cyan
@'
set -euo pipefail
rm -rf /tmp/yulang-deploy-stage
mkdir -p /tmp/yulang-deploy-stage __REMOTE_DIR__/bin __REMOTE_DIR__/scripts
tar -xzf /tmp/deploy-bundle.tar.gz -C /tmp/yulang-deploy-stage
rm -f /tmp/deploy-bundle.tar.gz

if [ -f __REMOTE_DIR__/bin/yulang-gps-platform ]; then
    cp -f __REMOTE_DIR__/bin/yulang-gps-platform __REMOTE_DIR__/bin/yulang-gps-platform.bak
fi
mv -f /tmp/yulang-deploy-stage/build/yulang-gps-platform __REMOTE_DIR__/bin/yulang-gps-platform.new
cp -f /tmp/yulang-deploy-stage/deploy/Dockerfile.platform __REMOTE_DIR__/Dockerfile.platform
cp -f /tmp/yulang-deploy-stage/deploy/*.sh __REMOTE_DIR__/scripts/
rm -rf /tmp/yulang-deploy-stage

sed -i 's/\r$//' __REMOTE_DIR__/scripts/*.sh __REMOTE_DIR__/Dockerfile.platform
chmod +x __REMOTE_DIR__/scripts/*.sh __REMOTE_DIR__/bin/yulang-gps-platform.new
mv -f __REMOTE_DIR__/bin/yulang-gps-platform.new __REMOTE_DIR__/bin/yulang-gps-platform
__REMOTE_DIR__/scripts/restart.sh
'@.Replace("__REMOTE_DIR__", $RemoteDir) | ssh $RemoteHost "tr -d '\r' | bash -s"
if ($LASTEXITCODE -ne 0) { throw "remote deploy failed with exit code $LASTEXITCODE" }

Write-Host "Docker Compose deploy complete!" -ForegroundColor Green
