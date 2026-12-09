#!/usr/bin/env bash
# Undo everything 05-local-domain.sh changed on this machine.
set -uo pipefail
cd "$(dirname "$0")"
export MSYS2_ARG_CONV_EXCL='*'
WIN_DIR=$(cygpath -w "$PWD")

echo "Stopping proxy ..."
taskkill //F //IM scp-sandbox-local-proxy.exe 2>/dev/null || echo "proxy not running"

echo "Removing hosts entries (UAC prompt: please approve) ..."
powershell -NoProfile -Command "Start-Process powershell -Verb RunAs -Wait \
  -ArgumentList '-NoProfile','-ExecutionPolicy','Bypass','-Command',\
  \"Set-Content -Path \\\"\$env:SystemRoot\System32\drivers\etc\hosts\\\" -Value @(Get-Content \\\"\$env:SystemRoot\System32\drivers\etc\hosts\\\" | Where-Object { \$_ -notmatch 'scp-sandbox-local' }) -Encoding ASCII\""
grep 'scp-sandbox-local' /c/Windows/System32/drivers/etc/hosts || echo "hosts entries removed"

echo "Removing CA from CurrentUser\Root ..."
powershell -NoProfile -Command "
\$s = New-Object System.Security.Cryptography.X509Certificates.X509Store('Root','CurrentUser');
\$s.Open('ReadWrite');
\$found = \$s.Certificates | Where-Object { \$_.Subject -like '*SCP Sandbox Local CA*' };
foreach (\$c in \$found) { \$s.Remove(\$c) }
\$s.Close();
Write-Host ('removed ' + \$found.Count + ' certificate(s)')"

echo "Done. Local cert/key/log files kept in $WIN_DIR for reference; delete manually if unwanted."
