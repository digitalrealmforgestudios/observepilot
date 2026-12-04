# ObservePilot Agent installer for Windows (Windows Service).
#   powershell -ExecutionPolicy Bypass -File install.ps1 -Url https://observe.example.com -Token ope_xxx
param(
  [Parameter(Mandatory = $true)][string]$Url,
  [string]$Token = "",
  [string]$Version = "latest",
  [string]$ReleaseUrl = "https://github.com/digitalrealmforgestudios/observepilot/releases"
)
$ErrorActionPreference = "Stop"
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
  throw "Run this script as Administrator."
}

$arch = if ([Environment]::Is64BitOperatingSystem) { if ($env:PROCESSOR_ARCHITECTURE -eq "ARM64") { "arm64" } else { "amd64" } } else { throw "32-bit Windows is not supported" }
$base = if ($Version -eq "latest") { "$ReleaseUrl/latest/download" } else { "$ReleaseUrl/download/v$($Version.TrimStart('v'))" }
$archive = "observe-agent_windows_$arch.zip"
$tmp = New-Item -ItemType Directory -Path (Join-Path $env:TEMP ([guid]::NewGuid()))

Invoke-WebRequest "$base/$archive" -OutFile "$tmp\$archive"
Invoke-WebRequest "$base/checksums.txt" -OutFile "$tmp\checksums.txt"
$expected = (Select-String -Path "$tmp\checksums.txt" -Pattern " $archive$").Line.Split(" ")[0]
$actual = (Get-FileHash "$tmp\$archive" -Algorithm SHA256).Hash.ToLower()
if ($expected -ne $actual) { throw "Checksum mismatch for $archive" }

$installDir = "C:\Program Files\ObservePilot"
$dataDir = "C:\ProgramData\ObservePilot"
New-Item -ItemType Directory -Force -Path $installDir, $dataDir | Out-Null
Expand-Archive "$tmp\$archive" -DestinationPath $tmp -Force
Copy-Item "$tmp\observe-agent.exe" "$installDir\observe-agent.exe" -Force

$config = "$dataDir\agent.yaml"
if (-not (Test-Path $config)) {
@"
agent:
  mode: host
  data_dir: 'C:\ProgramData\ObservePilot'
platform:
  url: $Url
  enrollment_token_file: 'C:\ProgramData\ObservePilot\enrollment-token'
"@ | Set-Content -Path $config -Encoding UTF8
}
if ($Token) {
  Set-Content -Path "$dataDir\enrollment-token" -Value $Token -NoNewline
  $acl = Get-Acl "$dataDir\enrollment-token"; $acl.SetAccessRuleProtection($true, $false)
  $acl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule("SYSTEM", "FullControl", "Allow")))
  $acl.AddAccessRule((New-Object Security.AccessControl.FileSystemAccessRule("Administrators", "FullControl", "Allow")))
  Set-Acl "$dataDir\enrollment-token" $acl
}

& "$installDir\observe-agent.exe" service install --config $config
& "$installDir\observe-agent.exe" service start --config $config
Remove-Item -Recurse -Force $tmp
Write-Host "ObservePilot agent installed and running as the 'observepilot-agent' Windows service."
