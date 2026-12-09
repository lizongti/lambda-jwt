$ErrorActionPreference = 'Stop'
$hostsFile = "$env:SystemRoot\System32\drivers\etc\hosts"
$keep = @(Get-Content $hostsFile | Where-Object { $_ -notmatch 'scp-sandbox-local' })
$entries = @(
    '127.0.0.1 sbox-a.sandbox.local # scp-sandbox-local',
    '127.0.0.1 sbox-b.sandbox.local # scp-sandbox-local',
    '127.0.0.1 sbox-c.sandbox.local # scp-sandbox-local'
)
Set-Content -Path $hostsFile -Value ($keep + $entries) -Encoding ASCII
Write-Host 'hosts updated:'
Get-Content $hostsFile | Select-String 'scp-sandbox-local'
