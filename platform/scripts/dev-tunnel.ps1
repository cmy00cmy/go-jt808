param(
    [string]$RemoteHost = "ubuntu@43.142.114.211",
    [int]$LocalPort = 5433,
    [int]$RemotePort = 5433
)

Write-Host "Starting SSH tunnel 127.0.0.1:$LocalPort -> $RemoteHost`:127.0.0.1:$RemotePort ..." -ForegroundColor Cyan
Write-Host "Keep this window open while developing locally. Press Ctrl+C to stop." -ForegroundColor Yellow
ssh -N -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 -L "${LocalPort}:127.0.0.1:${RemotePort}" $RemoteHost
