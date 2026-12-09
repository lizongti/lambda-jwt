$ErrorActionPreference = 'Stop'

Write-Host '=== 1/2 remove CA from CurrentUser\Root ==='
$store = New-Object System.Security.Cryptography.X509Certificates.X509Store('Root', 'CurrentUser')
$store.Open('ReadWrite')
$found = $store.Certificates | Where-Object { $_.Subject -like '*SCP Sandbox Local CA*' }
foreach ($cert in $found) { $store.Remove($cert) }
$store.Close()
Write-Host ("removed " + $found.Count + " certificate(s)")

Write-Host '=== 2/2 remove hosts entries (UAC prompt: please approve) ==='
$hostsScript = @"
`$ErrorActionPreference = 'Stop'
`$hostsFile = "`$env:SystemRoot\System32\drivers\etc\hosts"
`$keep = @(Get-Content `$hostsFile | Where-Object { `$_ -notmatch 'scp-sandbox-local' })
Set-Content -Path `$hostsFile -Value `$keep -Encoding ASCII
Write-Host 'hosts entries removed'
"@
$encoded = [Convert]::ToBase64String([Text.Encoding]::Unicode.GetBytes($hostsScript))
Start-Process powershell -Verb RunAs -Wait -ArgumentList '-NoProfile', '-EncodedCommand', $encoded

Write-Host ''
Write-Host 'Done. Run "docker compose down" separately if you want to stop the proxy.'
