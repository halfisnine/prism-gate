param(
    [ValidateRange(1, 65535)]
    [int]$LocalPort = 14181,
    [string]$IdentityFile = ""
)

# Run on the home Windows client. No passwords or global settings are saved.
Set-StrictMode -Version Latest
$ErrorActionPreference = "Stop"
if ($env:OS -ne "Windows_NT") {
    throw "Run this script in PowerShell on your home Windows computer."
}
$sshCommand = Get-Command ssh.exe -CommandType Application -ErrorAction Stop

# Never replace or stop a process already using this local port.
$probe = New-Object System.Net.Sockets.TcpClient
$occupied = $false
try {
    $probe.Connect("127.0.0.1", $LocalPort)
    $occupied = $true
} catch [System.Net.Sockets.SocketException] {
    $occupied = $false
} finally {
    $probe.Dispose()
}
if ($occupied) {
    throw "Local port $LocalPort is busy. Reuse your existing tunnel, or run with -LocalPort 14182."
}

$sshArguments = @(
    "-N", "-T",
    "-p", "25678",
    "-o", "ExitOnForwardFailure=yes",
    "-o", "ServerAliveInterval=20",
    "-o", "ServerAliveCountMax=3",
    "-o", "TCPKeepAlive=yes",
    "-o", "ConnectTimeout=15",
    "-o", "NumberOfPasswordPrompts=1",
    "-L", "127.0.0.1:${LocalPort}:127.0.0.1:4181"
)
if ($IdentityFile) {
    $resolvedKey = (Resolve-Path -LiteralPath $IdentityFile).ProviderPath
    $sshArguments += @("-i", $resolvedKey)
}
$sshArguments += "root@122.51.28.87"

Write-Host "Silver Moon Gate: http://127.0.0.1:$LocalPort/admin/#models"
Write-Host "Keep this window open. Press Ctrl+C to stop."
Write-Host "Use the same SSH credentials as your existing company VM connection."
Write-Host "The tunnel will retry after a connection ends."
while ($true) {
    & $sshCommand.Source @sshArguments
    Write-Host "SSH ended (exit $LASTEXITCODE). Retrying in 5 seconds; Ctrl+C to stop."
    Start-Sleep -Seconds 5
}
