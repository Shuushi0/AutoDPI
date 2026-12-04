# Emergency brake (Windows): stop everything autodpi started and show where
# traffic routes afterwards. Run in an elevated PowerShell, in the extracted
# folder (scripts\ in the source tree):
#   powershell -ExecutionPolicy Bypass -File .\restore-network.ps1
# Safe to run any time; touches only our own service and processes.
# Saved as UTF-8 with BOM so Windows PowerShell 5.1 reads the Turkish text.
$ErrorActionPreference = 'Continue'
# CommonApplicationData is C:\ProgramData from the shell, not from an environment variable a user could have set.
$support = Join-Path ([Environment]::GetFolderPath('CommonApplicationData')) 'AutoDPI'

# Texts come in pairs, T 'Türkçe' 'English', in the language autodpi uses
# (AUTODPI_LANG, the settings, the display language); without the installed
# autodpi.exe the display language decides.
$script:TR = (Get-UICulture).TwoLetterISOLanguageName -eq 'tr'
$installed = Join-Path $support 'autodpi.exe'
if (Test-Path $installed) {
    # In a try: an autodpi.exe that may not run (blocked by a security
    # program or policy) throws here, and when this script is called from the
    # menu that ended the whole brake before it had stopped anything.
    try { $lang = & $installed lang 2>$null } catch { $lang = $null }
    if ($lang) { $script:TR = "$lang".Trim() -eq 'tr' }
}
function T([string]$trText, [string]$enText) { if ($script:TR) { $trText } else { $enText } }

# Without administrator rights every command below fails without a word, and
# the lines at the end would still say that it is done.
if (-not [bool](& "$env:SystemRoot\System32\whoami.exe" /groups | Select-String -SimpleMatch 'S-1-16-12288')) {
    Write-Host (T 'Acil fren yönetici PowerShell ister: Başlat''a sağ tık > Terminal (Yönetici), sonra yeniden çalıştırın. Hiçbir şey değiştirilmedi.' 'The emergency brake needs an administrator PowerShell: right-click Start > Terminal (Admin), then run it again. Nothing was changed.') -ForegroundColor Red
    exit 1
}

# Service recovery restarts the service 10 s after any exit that is not a clean
# stop, so force-killing it below would just bring the capture back. Turn the
# recovery actions off first (no actions, failure flag off); the service sets
# them again the next time it is started (service.RefreshJob).
# (cmd /c: Windows PowerShell 5.1 drops the empty actions= argument otherwise.)
cmd.exe /c 'sc.exe failure AutoDPI reset= 0 actions= ""' | Out-Null
sc.exe failureflag AutoDPI 0 | Out-Null

# -NoWait: without it Stop-Service waits for as long as the service stays in
# "stop pending", which for a stuck one is for ever, and nothing below would
# run. Ten seconds for an orderly stop, then the process is ended.
Stop-Service -Name AutoDPI -Force -NoWait -ErrorAction SilentlyContinue
for ($i = 0; $i -lt 20; $i++) {
    $svc = Get-Service -Name AutoDPI -ErrorAction SilentlyContinue
    if (-not $svc -or $svc.Status -eq 'Stopped') { break }
    Start-Sleep -Milliseconds 500
}
# Still alive (stuck in STOP_PENDING)? End the service process itself.
$q = sc.exe queryex AutoDPI | Select-String 'PID\s*:\s*(\d+)'
if ($q) {
    $svcPid = [int]$q.Matches[0].Groups[1].Value
    if ($svcPid -gt 0) { Stop-Process -Id $svcPid -Force -ErrorAction SilentlyContinue }
}
# A foreground "autodpi daemon" (trial) and helpers from the install dir.
Get-CimInstance Win32_Process -Filter "Name='autodpi.exe'" |
    Where-Object { $_.CommandLine -match '\sdaemon(\s|$)' } |
    ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }
Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith("$support\bin\", 'OrdinalIgnoreCase') } |
    Stop-Process -Force -ErrorAction SilentlyContinue
Start-Sleep -Seconds 1
# The wintun adapter, its routes and its DNS go away with sing-box; drop
# anything the TUN answered from the DNS client cache.
Clear-DnsClientCache
# The WinDivert driver sing-box loaded for tlsspoof stays loaded until the next
# boot otherwise. Only ours (sing-box's cache path), and not while another
# sing-box based program runs: that one may be using it.
$wd = Get-CimInstance Win32_SystemDriver -Filter "Name='WinDivert'" -ErrorAction SilentlyContinue
if ($wd -and $wd.PathName -like '*\sing-box\windivert\*' -and -not (Get-Process sing-box -ErrorAction SilentlyContinue)) {
    sc.exe stop WinDivert | Out-Null
}

# The tray app (and its window) may stay: it does not touch the network, it
# only shows that the service is not running.
Write-Host (T 'kalan süreçler (boş olmalı; tepsi simgesi sayılmaz):' 'remaining processes (should be empty; the tray icon does not count):')
Get-Process | Where-Object { $_.Path -and $_.Path.StartsWith($support, 'OrdinalIgnoreCase') -and $_.ProcessName -ne 'autodpi-tray' } |
    Format-Table Id, Path
Write-Host (T 'servis kurtarma şimdi kapalı; servis yeniden başlatılınca geri açılır (servis açılışta yine başlar).' 'service recovery is now off; it comes back when the service is started again (the service still starts at boot).')
Write-Host (T '1.1.1.1 şu arayüzden çıkıyor:' '1.1.1.1 leaves through:')
Find-NetRoute -RemoteIPAddress 1.1.1.1 -ErrorAction SilentlyContinue | Select-Object -First 1 -ExpandProperty InterfaceAlias
