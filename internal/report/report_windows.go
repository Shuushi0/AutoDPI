package report

import "os"

// winSystem is what Windows says about the things that decide whether
// AutoDPI works: the Windows version, the service's own record, the DNS
// settings and what else answers names, and Defender's detections of
// AutoDPI's files. The old command-line menu collected these; its report
// went with it. Process names only, no paths: a path can hold the user's
// name. Defender's other detections stay out.
const winSystem = `
'--- NRPT'
Get-DnsClientNrptRule -ErrorAction SilentlyContinue | ForEach-Object { '{0} -> {1}' -f ($_.Namespace -join ','), ($_.NameServers -join ',') }
'--- hosts'
Get-Content "$env:windir\System32\drivers\etc\hosts" -ErrorAction SilentlyContinue | Where-Object { $_ -match '\S' -and $_ -notmatch '^\s*#' }
'--- DNS servers'
Get-DnsClientServerAddress -ErrorAction SilentlyContinue | Where-Object ServerAddresses | ForEach-Object { '{0} ({1}): {2}' -f $_.InterfaceAlias, $_.AddressFamily, ($_.ServerAddresses -join ',') }
'--- port 53'
$listen = @(Get-NetUDPEndpoint -LocalPort 53 -ErrorAction SilentlyContinue) + @(Get-NetTCPConnection -LocalPort 53 -State Listen -ErrorAction SilentlyContinue)
$listen | ForEach-Object { '{0} pid {1} {2}' -f $_.LocalAddress, $_.OwningProcess, (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName }
'--- adapters'
Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object Status -eq 'Up' | ForEach-Object { '{0}: {1}' -f $_.Name, $_.InterfaceDescription }
'--- metrics'
Get-NetIPInterface -AddressFamily IPv4 -ConnectionState Connected -ErrorAction SilentlyContinue | Sort-Object InterfaceMetric | ForEach-Object { '{0}: {1}' -f $_.InterfaceAlias, $_.InterfaceMetric }
'--- WinHTTP proxy'
netsh winhttp show proxy
'--- user proxy (WinINET, what browsers use)'
Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings' -ErrorAction SilentlyContinue | ForEach-Object { 'ProxyEnable={0} ProxyServer={1} AutoConfigURL={2}' -f $_.ProxyEnable, $_.ProxyServer, $_.AutoConfigURL }
`

const winDefender = `
$mine = 'autodpi|sing-box|ciadpi|wintun|windivert'
$found = @(Get-MpThreatDetection -ErrorAction SilentlyContinue | Where-Object { [regex]::IsMatch(($_.Resources -join ' '), $mine, 'IgnoreCase, CultureInvariant') })
if ($found.Count -eq 0) { 'No Defender detection of AutoDPI files.' }
$found | Where-Object { [regex]::IsMatch(($_.Resources -join ' '), $mine, 'IgnoreCase, CultureInvariant') } | ForEach-Object {
  [pscustomobject]@{
    Time          = $_.InitialDetectionTime
    Threat        = (Get-MpThreat -ThreatID $_.ThreatID -ErrorAction SilentlyContinue).ThreatName
    ActionSuccess = $_.ActionSuccess
    Files         = ($_.Resources | Where-Object { [regex]::IsMatch($_, $mine, 'IgnoreCase, CultureInvariant') } | ForEach-Object { ($_ -split '[\\/]')[-1] }) -join '; '
  }
} | Format-List
`

const winEvents = `
Get-WinEvent -FilterHashtable @{ LogName = 'System'; ProviderName = 'Service Control Manager'; StartTime = (Get-Date).AddDays(-1) } -ErrorAction SilentlyContinue |
  Where-Object { [regex]::IsMatch($_.Message, 'AutoDPI|WinDivert', 'IgnoreCase, CultureInvariant') } | Format-List TimeCreated, Message
`

func ps(script string) []string {
	return []string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", "[Console]::OutputEncoding = [Text.Encoding]::UTF8; " + script}
}

func system() []sysCmd {
	root := os.Getenv("SystemRoot")
	if root == "" {
		root = `C:\Windows`
	}
	shell := root + `\System32\WindowsPowerShell\v1.0\powershell.exe`
	return []sysCmd{
		{"windows.txt", root + `\System32\cmd.exe`, []string{"/c", "ver"}},
		{"service.txt", root + `\System32\sc.exe`, []string{"queryex", "AutoDPI"}},
		{"dns.txt", shell, ps(winSystem)},
		{"defender.txt", shell, ps(winDefender)},
		{"service-events.txt", shell, ps(winEvents)},
	}
}

func chownLike(string, os.FileInfo) {}
