# AutoDPI

**AutoDPI opens the sites your network blocks, on macOS and Windows. There is nothing to set up and no VPN
account: install it and it finds out by itself which sites are blocked and how to open them.**

**[Download AutoDPI](https://github.com/Shuushi0/AutoDPI/releases)**: a dmg for macOS, a zip for Windows.

A small background service for macOS and Windows that gets around **SNI-based DPI blocking and DNS
poisoning**, system-wide, without a VPN account. It notices when a connection is blocked, repairs that
very connection, remembers the site for the network you are on, and sends later connections the working
way. Browsers, any app: it works at the network layer.

Türkçe: [README.tr.md](README.tr.md)

## Install

Download from the [Releases page](https://github.com/Shuushi0/AutoDPI/releases).

**macOS (Apple Silicon, macOS 13+)**

1. Open `AutoDPI-<version>.dmg` and drag AutoDPI into Applications.
2. Open AutoDPI from Applications. The first time, macOS says it cannot check the app (it is not signed
   with an Apple developer account). Press **Done** in that message (the other button moves the app to
   the Trash), then open System Settings → Privacy & Security, scroll to the bottom, find the line
   about AutoDPI and press **Open Anyway**.
3. The AutoDPI window opens. Press **Install**; your administrator password is asked once. The password
   window may say that Apple could not verify the script: that is expected, as AutoDPI is not signed by
   Apple. Or press **Try for 5 Minutes** to see it work without installing (it asks for the password
   too); its card has **Install Now** and **Stop the Trial**.

The window reads "Active", and from now on AutoDPI lives in the menu bar: the shield with a tick next to
the clock. Open a site that was blocked: the first try may take a second longer, after that the site is on
the list.

To remove it: the shield → the power button → **Remove AutoDPI…**. "Remove, Keep the Lists" keeps the
learned lists, the logs and the app for a later install; "Remove and Delete Everything" deletes them all,
along with the app's settings and caches.
If you drag the app to the Trash instead, AutoDPI notices within a few minutes and asks whether its
service should be removed too.

**Windows 10 (1803 or later) or 11, 64-bit**

1. Extract the whole zip to a folder (right-click → Extract All) and double-click **AutoDPI Setup**
   in it. The programs are not signed, so SmartScreen may say "Windows protected your PC": choose
   **More info**, then **Run anyway**.
2. In the window that opens, press **Install** (administrator permission is asked once), or **Try for 5
   minutes** to see it work without installing (it asks for the permission too); its card has
   **Install now** and **Stop the trial**.

After the install AutoDPI lives in the notification area and the Start menu, and the folder can be
deleted; a notification says where the icon is. To remove it: the tray window → the power button →
**Remove AutoDPI…**, or Settings → Apps → AutoDPI → Uninstall. Both ask whether to keep the learned
lists, the logs and the settings for a later install or to delete everything. The service, the firewall
rules and the sign-in entry go either way; deleting everything also deletes what AutoDPI keeps in your
user folder. The Wintun driver stays, because some VPN programs use it too.
If your antivirus puts one of the files in quarantine, do not turn the antivirus off: allow the AutoDPI
folder in it, or open an issue. The window uses the Edge WebView2 runtime (part of Windows 11 and current
Windows 10); without it the window cannot install AutoDPI and the settings page opens in the browser
instead.

Turn another VPN (for example Cloudflare WARP) off first: while a tunnel owns the traffic the service
waits in standby by itself and engages once it is gone. The same goes for GoodbyeDPI and zapret on
Windows: they rewrite the same packets, so the service waits until they are closed. The AutoDPI window
then says so in red, with a button that stops them. Coming from a tool that set a proxy (SpoofDPI on
macOS; Psiphon, Ultrasurf or ByeDPI's proxy mode on Windows): quit it. When the proxy setting still
points at your own computer (`127.0.0.1`), the AutoDPI window says so in red and has a button that
turns the setting off; left as it is, no site opens with or without AutoDPI.

## The apps

- **macOS menu bar app** (`AutoDPI.app`): a shield in the menu bar, plain like macOS's own icons; its
  shape tells the state (filled while it works, an outline when it does not; a pause sign while paused,
  a crossed-out Wi-Fi when offline). The shield colored by the state, as in earlier versions, is a switch
  away on the settings page, under Options. There it can also write the state beside the icon
  ("Active", "Paused"). A click opens a popover with the state and a pause button, the current network,
  counters (list, direct, fallback engine), the recent events and the learned list with a search field.
  "Open Settings" opens the settings page; the cup shows how to support AutoDPI; the power button shuts
  the service down and quits (it starts again with the computer; when no service runs it only quits), hides the icon while AutoDPI keeps
  running, writes a support report, runs the emergency brake or removes AutoDPI. When the service is
  stopped the popover offers to start it, and when it is not installed, to install it (administrator
  password).
- **Windows tray app**: the same shield in the notification area, in color. A click opens a small window
  with the same content as the macOS popover and the same power button. A right-click offers to open
  AutoDPI, pause and resume, the settings page, starting the service (when it is stopped) and shutting it
  down (when it is stopped, quitting AutoDPI). It starts at every sign-in.
- **Hiding the icon** (the power button → **Hide the icon, keep running**): the service runs on without
  it, and opening AutoDPI again (Applications, or the Start menu) brings it back. Tick "Bring it back at
  the next login" ("…at the next sign-in" on Windows) in the same question to have it gone only until
  then. While the icon is hidden it comes back by itself if AutoDPI runs into an error that lasts more
  than a few seconds, and goes again once it is fixed.
- **Settings page** ("Open Settings" in either app): a local page in the browser, reachable from this
  computer only. Its tabs:
  - *Overview*: the state and what it means for traffic, a traffic bar (direct, via engine, passed
    through), the network, the engine order, the service, the newest list entries and events.
  - *List*: the learned sites of this network or of all networks, with search, source filter and
    sorting; add a site by hand or remove one. **Check a site** looks at one site now and says in plain
    words whether it is blocked here and which engine opens it, and can measure in detail which
    technique gets through. **Did not open** lists the sites AutoDPI tried and could not open.
  - *Settings*: engine order, decoy SNI, language, re-test interval, hedge delay, QUIC blocking,
    all engines on silent blocks, local domains, sites to leave alone, the DNS servers and how
    often to look for updates. Saving asks for administrator permission; when a setting needs it the
    service restarts by itself, the language and the update check apply at once. On macOS also DNS
    takeover, and the menu bar icon in color and the state written beside it; the last two
    apply at once.
  - *Maintenance*: refresh the capture, flush DNS, re-test the list, reset open names, restart the
    service, run the checks, create a support report, try the states (the icon, the window and the page
    show the one you pick for 20 seconds), clear the logs, reset this network's or every network's
    learned list (sites added by hand stay). On Windows also look for GoodbyeDPI and zapret and for a
    proxy setting left behind.
  - *Log*: the event journal, filtered by kind or searched.
  - *Buy me a coffee*: how to support AutoDPI.

## Emergency brake

When the internet does not work and AutoDPI may be why: the power button of the menu bar app or the tray
window → **Emergency Brake: Put the Network Back**. It asks for administrator permission, stops
everything and puts your network settings back. The service then stays off until the computer restarts or
you start it again from the app.

## Getting help

Open an issue at <https://github.com/Shuushi0/AutoDPI/issues>. A support report helps (the power button →
Create a Support Report, or Maintenance → Create a support report on the settings page; it is written to
your desktop as `autodpi-report.zip`), but it names the sites you opened and issues are public: do not
attach it there. Say that you have one, and it will be asked for in private.

## Supporting AutoDPI

AutoDPI is free and stays free. If it is useful to you and you want to help keep it going, you can
sponsor it on [GitHub Sponsors](https://github.com/sponsors/Shuushi0). Bitcoin and USDT (TRON) addresses are
coming soon, under the cup button in the AutoDPI window and on the settings page's **Buy me a coffee** tab.

## How it works

```
app ─► sing-box TUN ─┬─ blocked site on this network ─► engine ─► internet
       (all traffic)  └─ any other TCP/443 ─► observer ─ tries the real path first;
                                                          on a reset or fake reply replays the same
                                                          ClientHello through an engine (first attempt opens),
                                                          then validates and lists the site
```

- **Engines**, tried in order: `tlsrec` (splits the ClientHello into two TLS records), `ciadpi` (byedpi
  desync chain), `tlsspoof` (decoy ClientHello, root only).
- **Learning is per network** (keyed by the ISP's AS number), stored as registrable domains. A site that
  opens directly several times in a row is cached in memory and passes through a light path; if it is
  blocked later, a retry opens it and it is listed. Only a reset or an injected reply counts as a block,
  so a stalled link never lists anything.
- **DNS**: while active, DNS questions are caught in the TUN and answered over DoH (two resolvers, with
  failover). On macOS the system resolver also points at 1.1.1.1; your original setting is saved and
  restored on stop. On Windows the setting is not changed. QUIC is refused only for listed sites so their
  apps fall back to TCP. IPv6 is captured only when the network has it.
- **Fail-open**: helper processes die with the daemon, the capture is released if its health checks keep
  failing, and re-engaging backs off. Real use is under 100 MB and ~2 % of one core.

## Updates

When a new version is out, the menu bar app, the tray window and the settings page say so; press
**Update** and it is downloaded and installed. Nothing installs by itself. Before it goes in, its
signature is checked and it checks itself on your computer; if the new version does not work, the
previous one comes back. Your lists and settings stay.

Downloaded by hand: on Windows open **AutoDPI Setup** in the new folder and press **Update**; on macOS
put the new app in Applications, open it and press **Update the Service** (your password is asked).

## Configuration

Everything below is set on the settings page (Settings tab); when a setting needs it, saving restarts the
service by itself. The page writes `config.json` in the service's folder (`/Library/Application
Support/AutoDPI/` on macOS, `%ProgramData%\AutoDPI\` on Windows); the last row's keys exist only in that
file and are meant for developers.

| key | default | meaning |
|---|---|---|
| `engines` | `["tlsrec","ciadpi","tlsspoof"]` | engine order |
| `doh_servers` | `["1.1.1.1","1.0.0.1"]` | the DNS servers names are asked of, encrypted (DoH); IP addresses only, for example `9.9.9.9` or `94.140.14.14` |
| `direct_domains` | `[]` | sites AutoDPI leaves alone: connections to them and to the names under them go out untouched |
| `dns_takeover` | `true` | point the system resolver at the TUN (macOS) |
| `block_quic` | `true` | refuse QUIC for listed sites |
| `escalate_on_silence` | `false` | let a flow that only times out try every engine (networks that drop packets silently) |
| `local_domains` | `[]` | extra domain suffixes answered by the network's own DNS (company or school networks); `.local`, `.lan`, `.corp`, `.internal` and single-word names always are |
| `retest_hours` | `3` | how often listed sites are re-checked |
| `spoof_sni` | `www.google.com` | decoy name for `tlsspoof` |
| `update_check_hours` | `24` | how often to look for a newer version; `0`: only when asked |
| `language` | (the system's) | `"tr"` or `"en"`: the language of the apps and the page |
| `hedge_ms` | `1200` | when the real path is slower than this, the next engine starts alongside it |
| `first_byte_ms`, `max_conn`, `ciadpi_args`, `ipv4_only`, `warp_profile` | | advanced, for developers |

While AutoDPI is active the system's own DNS setting is not used: a DNS filter on the router, a Pi-hole
or a provider's family filter does not apply until you pause or stop it. A filter that answers DoH on an
IP address of its own (for example AdGuard's `94.140.14.14`) can go in DNS servers on the Settings tab.
Enter it alone: with several servers the first answer is used, whoever gives it. A filter that is reached
only by a name or a personal link cannot be used.

## What it changes and keeps on your computer

**macOS.** The service (`/Library/LaunchDaemons/com.autodpi.daemon.plist`), the entry that opens the menu
bar app at login (`/Library/LaunchAgents/com.autodpi.menubar.plist`), the command `/usr/local/bin/autodpi`,
`/Applications/AutoDPI.app`, and the folder `/Library/Application Support/AutoDPI/` with the program, its
two helper programs, your settings and the learned lists. While it is active it sets the DNS server of
your connection to 1.1.1.1 (your own setting is saved and put back) and adds a network interface
(`utun`) that the traffic goes through.

**Windows.** A service named AutoDPI, the folder `%ProgramData%\AutoDPI\` with the same contents and the
tray app, an entry that starts the tray app at sign-in, one in the Start menu and one in Settings → Apps,
and a firewall rule its capture program adds for itself. While it is active it adds a network adapter
(Wintun); `tlsspoof` loads the WinDivert packet driver.

**What is kept.** The learned lists: the blocked sites it found, per network (named after your internet
provider). The log (`/var/log/autodpi.log` on macOS, with `autodpi.crash.log` beside it; `autodpi.log` in
the folder on Windows): the names of sites it repaired, could not open or looked at more closely, with
the time; at most two files of 5 MB. Clear them under Maintenance on the page; "Remove and Delete
Everything" deletes them.

**What leaves the computer.** Nothing goes to the project (it has no server). AutoDPI asks Cloudflare (or
the DNS servers you chose) for names, asks Cloudflare which public address you have and, through a DNS
question that contains that address, which provider it belongs to (Team Cymru's public directory): that
is how it tells one network from another. To spot a poisoned answer it also asks your network's own DNS
servers about a few names. It connects to the sites on the learned list now and then to see whether they
are still blocked. It asks GitHub whether there is a newer version.

**Checking a download.** Every release has a `SHA256SUMS` file with the SHA-256 of each download, and
`SHA256SUMS.sig`, the project's signature over it. An installed AutoDPI checks both by itself before it
updates.

## Build from source

Needs Go 1.27.5 or newer, the Xcode Command Line Tools (clang and swiftc), curl, zip and a network
connection, and mingw-w64 for the Windows programs, on an Apple Silicon Mac (`scripts/release.sh` also
runs the tests and `govulncheck`, and stops when a test fails or a published vulnerability is found).
Everything the daemon embeds is pinned and checksum-verified: sing-box 1.14.4 is built from source with
only the parts AutoDPI uses and our own fixes (`tools/singbox`, `tools/singbox/patches`), byedpi 0.17.3
from its release tarball, also with our own fix (`tools/byedpi/patches`).

```bash
scripts/release.sh              # dist/release: AutoDPI-dev.dmg, the macOS and Windows zips, SHA256SUMS
go test -race ./...             # tests; scripts/dev/e2e-notun.sh runs the whole pipeline without root
```

`scripts/fetch-bins.sh`, `build.sh`, `build-app.sh`, `build-dmg.sh` and the `*-windows.sh` scripts do the
steps separately; the first `build-dmg.sh` run asks for permission to control Finder.

## Limits

TCP/443 only (UDP-only blocks such as voice calls are not handled); IPv6-only networks are not
supported; with ECH the SNI is invisible; the macOS build is Apple Silicon only, the Windows build
amd64 only. This is a root daemon: read the code before running it.

## Legal notice and disclaimer

**Server and data.** AutoDPI runs on your own device. The project operates no server: your traffic does
not pass through the project, and your browsing, site lists and usage data are not sent to it. The app
connects to the sites you open, to Cloudflare (1.1.1.1, 1.0.0.1, or the DNS servers you chose) for DNS
and to learn which network it is on, to your network's DNS servers for connection checks, and to GitHub
for updates (see "What it changes and keeps on your computer"). A support report is created only on your
computer and is never sent by itself. It can hold domain names, DNS rules, hosts entries and local
network addresses; look inside before you share it.

**Purpose.** It is meant for personal use and for getting around network-level censorship of lawful
content. Do not use it for anything illegal, for unauthorized access to other people's accounts or
systems, or to harm or overload network infrastructure. AutoDPI asks for no account details and logs in
to no network or service on your behalf.

**Risks.** Getting around filters may break the terms of the network you connect to, such as a dormitory,
campus, workplace or public Wi-Fi. That can lead to restricted access, a suspended account or disciplinary
action. Access to some content may be blocked by a court or administrative order. Checking the law where
you are and the terms of your network is up to you.

**Not a VPN.** AutoDPI does not encrypt your traffic, hide your IP address or make you anonymous. Your
network and internet provider can still see which servers you connect to.

**Disclaimer.** Use is entirely your own decision and responsibility. The software comes "as is" with no
warranty; it does not promise that a site will open or that a connection will be uninterrupted or secure.
As far as the law allows, its authors accept no liability for direct or indirect damage, data loss,
service interruption or sanctions arising from its use (GPL-3.0, sections 15 and 16). This text is not
legal advice.

## License

Copyright (C) 2026 Shuushi0.

GPL-3.0-or-later, see [LICENSE](LICENSE). The release binaries bundle sing-box (GPL-3.0-or-later),
byedpi (MIT) and a few Go modules; see [THIRD_PARTY.md](THIRD_PARTY.md).
