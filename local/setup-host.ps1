$ErrorActionPreference = 'Stop'

$scriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$caPath = Join-Path $scriptDir 'certs\ca.crt'
if (-not (Test-Path $caPath)) {
    throw "CA certificate not found: $caPath. Run 'docker compose up -d --build' first."
}

Write-Host '=== 1/2 trust CA in CurrentUser\Root ==='
$cert = New-Object System.Security.Cryptography.X509Certificates.X509Certificate2($caPath)
$store = New-Object System.Security.Cryptography.X509Certificates.X509Store('Root', 'CurrentUser')
$store.Open('ReadWrite')
$store.Add($cert)
$store.Close()
Write-Host ("trusted: " + $cert.Subject)

Write-Host '=== 2/2 hosts entries (UAC prompt: please approve) ==='
$hostsScript = @"
`$ErrorActionPreference = 'Stop'
`$hostsFile = "`$env:SystemRoot\System32\drivers\etc\hosts"
`$keep = @(Get-Content `$hostsFile | Where-Object { `$_ -notmatch 'scp-sandbox-local' })
`$entries = @(
    '127.0.0.1 sbox-a.sandbox.local # scp-sandbox-local',
    '127.0.0.1 sbox-b.sandbox.local # scp-sandbox-local',
    '127.0.0.1 sbox-c.sandbox.local # scp-sandbox-local'
)
Set-Content -Path `$hostsFile -Value (`$keep + `$entries) -Encoding ASCII
Write-Host 'hosts updated:'
Get-Content `$hostsFile | Select-String 'scp-sandbox-local'
"@
$encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($hostsScript))
Start-Process powershell -Verb RunAs -Wait -ArgumentList '-NoProfile', '-EncodedCommand', $encoded

Write-Host ''
Write-Host 'Done. Open https://sbox-c.sandbox.local/demo/index.html in your browser.'
