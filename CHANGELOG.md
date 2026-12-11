# Changelog

## 0.2.4 RC — 2026-12-11

**When a site does not open**

- **DNS servers** on the settings page now works with the servers it names as examples. With only AdGuard,
  Quad9 or Google in it, AutoDPI stayed on "Standby" for good and no blocked site opened: before it starts,
  it checks the server, and it asked in a way only Cloudflare's servers understand. The window blamed your
  connection for it.
- A DNS server that filters, such as AdGuard, has to be the only one in that field. With several servers
  the first answer is used, so ads could still get through. The settings page now says so.
- A site whose name has Turkish letters in it can now be checked and added to the list. It used to be
  turned down as not being a name. So was an address copied from the browser, such as
  `https://example.com/page`: that works now too, and only the site's name is used.

**Removing AutoDPI**

- "Remove and Delete Everything" used to leave a few things behind: the app's settings and caches in your
  user folder and, on Windows, the window's browser data, the WinDivert driver's file and what Windows had
  noted about AutoDPI's icon. They go now. If you keep the lists, the caches and temporary files still go.
- Windows: removing AutoDPI from Settings → Apps now asks whether the learned lists, the logs and the
  settings should go too. It used to keep the lists and the logs without asking.
- Windows: when an antivirus had taken AutoDPI's program file, AutoDPI could not be removed, and **AutoDPI
  Setup** only brought up the window that could not do anything. It can now be removed without that file,
  and opening **AutoDPI Setup** from the folder you downloaded offers to repair it.

**Security**

- macOS: while an update was being installed, another program already running on an administrator's account
  could have used that moment to become administrator without your password. The new version is now made
  ready in a folder no other program can enter.
- Windows: before AutoDPI was installed for the first time, another account or program on the computer
  could have put files into the folder it installs to. The install now takes such files over or removes
  them.

**Fixes**

- **Pause** now gives the network back at once. While the connection was not answering, which is when you
  are likely to press it, it could take more than 20 seconds.
- When the computer ran out of open files for a moment, AutoDPI stopped taking new connections and sites
  hung until it was restarted. It now carries on.
- When an antivirus had removed ciadpi, one of the helper programs, AutoDPI did not start again after a
  restart of the computer. It now starts and uses the other engines.
- macOS: if the Mac was shut down in the middle of a five-minute trial, its DNS setting stayed changed. The
  window now says so and puts it back with one button.
- macOS: the emergency brake said that it did not finish when there was no internet connection, although it
  had done everything.
- macOS: on an account that is not an administrator the window showed an error although AutoDPI worked. It
  now says that it works and who can change it.
- macOS: once its service had been disabled in macOS, AutoDPI could be neither started nor installed again.
- macOS: the window is now sized in another way, as a further guard against the crash on opening that
  0.2.1 fixed.

## 0.2.3 RC — 2026-12-10

- AutoDPI is free and stays free. If you want to support it, there is now a cup button at the bottom of
  the AutoDPI window, between **Open Settings** and the power button, and a **Buy me a coffee** tab on the
  settings page. It links to GitHub Sponsors. Bitcoin and USDT (TRON) are listed there too and will get
  their addresses in an update soon.
- The settings page no longer stays running in the background after you close its tab: it stops a few
  seconds later, and **Open Settings** starts it again. A tab you leave open in the background stays
  connected as long as the browser keeps it.
- macOS: after AutoDPI was updated, **Open Settings** could still bring up the settings page of the old
  version. It now opens the new one.
- macOS: pressing **Open Settings** twice in a row no longer opens the page twice.
- Windows: while the service is off, the power button's first item and the icon's menu now say **Quit
  AutoDPI** and close it. Before, the window only answered that the service could not be shut down. Opened
  from inside the zip, the power button no longer opens an empty menu.
- Windows: settings can be saved during **Try for 5 minutes**. Saving said that autodpi.exe was not found.
- Pressing **Save** twice on the settings page no longer asks for your password twice.
- Windows: the settings page no longer shows the **DNS takeover** switch, which did nothing there.
- The settings page used to say to attach the support report to a problem report. It names the sites you
  opened and GitHub issues are public, so it now says to send it only to the person helping you.
- AutoDPI does less while it sits in the background. The macOS menu bar icon is no longer redrawn every
  few seconds when nothing has changed, and the service wakes up far less often. Pause and Resume also
  take effect sooner.

## 0.2.2 — 2026-12-04

- Some programs connect with the older kind of secure connection (TLS 1.2): the Discord app's updater on
  Windows is one. On some networks the two usual engines open a site for the browser but not for these
  programs, so the Discord app stayed on "Update failed" while discord.com opened in the browser (issue
  #5). AutoDPI now tries each engine both ways and uses one that opens both. Sites it listed before are
  moved to that engine at its next check, within a few minutes of the update. Sites you added by hand keep
  the engine you chose.
- When such a program opened a site that was not on the list yet, AutoDPI could take a connection that was
  about to be cut for one that worked, and not try the next engine. It now waits for the server's whole
  first answer before it decides.
- **Measure in detail** now also measures each technique with TLS 1.2, in a row of its own under each site,
  and says which techniques open a site only for browsers.

## 0.2.1 — 2026-12-04

- macOS: on some Macs AutoDPI closed by itself a few seconds after it was opened, before its window could
  be used (issue #4). It now opens as it should. Thanks to KelixAU, who reported it and sent a fix.

## 0.2.0 — 2026-12-04

**Installing without a Terminal**

- macOS: AutoDPI now comes as a dmg. Its window shows what to do: drag the app into Applications, open it
  and press **Install**; your administrator password is asked once. The app is not signed with an Apple
  developer account, so the first time macOS asks you to allow it under System Settings → Privacy &
  Security, and the password window may say that Apple could not verify the script. Both are expected.
- Windows: double-click **AutoDPI Setup** in the folder you extracted. A window opens, the same as the one
  on macOS, with **Install** and **Try for 5 minutes**. It is an ordinary window in the middle of the
  screen and on the taskbar, and it stays put while Windows asks for permission. Opened from inside the
  zip, it says to extract it first.
- Windows: the black menu window (`AutoDPI.cmd`) is gone. Everything it did is in the AutoDPI window or on
  the settings page.
- Windows: AutoDPI is now listed in Settings → Apps, with its own icon, and can be removed from there.
  Removing asks Yes or No, with No as the default, and ends with a message that it is done. The programs
  show AutoDPI's icon in Explorer and Task Manager too.
- Windows: after an install a notification says where the icon is (next to the clock, or under the ^
  arrow).
- Windows: a newer AutoDPI downloaded by hand updates the installed one: open **AutoDPI Setup** in the new
  folder and press **Update**. Your lists and settings stay.
- macOS: **Try for 5 Minutes**, as on Windows: AutoDPI runs without installing, shows the time left, and
  puts the network back when it ends.
- While a trial runs, its card in the window and a strip on the settings page show the time left, with
  **Install Now** and **Stop the Trial**.
- Windows: a trial no longer leaves its helper programs or the packet driver behind. The sites it learned
  are kept for an install.
- macOS: dragging the app to the Trash used to leave the service running with nothing left to remove it
  with. AutoDPI now notices within a few minutes and asks whether the service should go too.
- macOS: a newer AutoDPI put into Applications by hand takes the place of the older one, and offers to
  update the service when the one that is running is older.
- macOS: the login item is now called **AutoDPI**. It showed up as "open", with a gear, in Login Items and
  in the "can run in the background" notice macOS shows after installing.

**The AutoDPI window**

- macOS: opening AutoDPI now opens its menu bar panel by itself, right under the shield (or under the
  clock when the menu bar hides the shield), with the Install button in it. Until now it only put the
  shield in the menu bar.
- Removing AutoDPI, the emergency brake and the support report are in the power button's menu. Removing
  asks whether to keep your learned lists; the buttons are named for what they do, and Enter means Cancel
  there. After the brake, the window says it was applied until the service is started again.
- macOS: when no service runs, the power menu says **Quit AutoDPI**. Before the install, Open Settings and
  the items that need the service are grayed out.
- Windows: questions such as "Shut the service down?" now open inside the AutoDPI window. They used to
  open as a browser box wider than the window, with the Cancel button off the screen.
- Windows: when GoodbyeDPI or zapret is running, the window says so in red, with a button that stops them
  (key G of the old menu). The settings page can look for them any time (Maintenance).
- Windows: when another tool (Psiphon, Ultrasurf, ByeDPI's proxy mode) left the browsers' proxy setting
  pointing at your own computer, the window now says so and turns it off with one button. No site opens
  while it is left like that, with AutoDPI or without it. The settings page has the same check
  (Maintenance).
- macOS: the same for a system proxy left at `127.0.0.1` (SpoofDPI leaves it so): the menu bar panel says
  so and turns it off with one button.
- An installed service that is stopped now reads "Off", not "Unreachable".
- Windows: the window opens above the clock wherever it is opened from, and its buttons work on the first
  click.
- Windows: opening AutoDPI twice quickly no longer closes the window it had just opened.

**The icon**

- macOS: the menu bar icon is now plain, like macOS's own icons. Its shape tells the state: a filled shield
  while AutoDPI works, a pause sign while it is paused, an outline or a slashed sign when it does not
  work. If you liked the colored shield, turn on **Colored menu bar icon** on the settings page
  (Options). **Show the state in the menu bar**, next to it, writes "Active", "Paused" and so on beside
  the icon; it is off unless you turn it on.
- macOS: **Hide the Icon, Keep Running** in the power menu: the icon leaves and does not come back at
  login; opening AutoDPI again brings it back. Tick "Bring it back at the next login" if you only want it
  gone until then. This takes the place of "Quit the Menu Bar App Only", and on Windows of "Close the icon
  only".
- Windows: the icon's right-click menu no longer has "Hide the icon" and "Close the icon only"; hiding is
  in the window's power menu. Before the install it offers nothing that cannot work.
- A hidden icon, or one you closed, now comes back by itself when AutoDPI runs into an error that lasts
  more than a few seconds, and goes again once it is fixed. Nothing extra runs for this while all is
  well.
- **Try the states** on the settings page (Maintenance): pick a state and the icon, the window and the
  page show it for 20 seconds. Your traffic is not touched. With Error you can see a hidden icon come
  back.

**When a site does not open**

- The settings page has **Check a site** (List tab): type a site and AutoDPI tells you right away whether
  it is blocked on your network and which engine opens it, or that the server itself does not answer. A
  blocked site can be added to the list from there, and **Measure in detail** tries each technique. Until
  now only the command line could do this.
- **Run the checks** (Maintenance) lists what AutoDPI looked over and what is wrong.
- **Did not open**, on the List tab, lists the sites AutoDPI tried and could not open. Before, a site that
  did not open left no trace anywhere you could see.
- When your internet connection itself stops answering, AutoDPI now says so next to its state. Until now
  it went on showing "Active" while nothing opened, which looked as if AutoDPI had cut the connection.
- With the cable out or Wi-Fi gone for a moment, the window now says "Offline" instead of "Active", and
  sites that fail meanwhile are not put under **Did not open**.
- The line next to the state and the recent events are in Turkish when the app is. They were English
  everywhere, and some were written for a log; they now say what you need to know ("the DNS servers
  cannot be reached from this network").

**New settings**

- **Sites to leave alone.** Connections to the sites you put here go out untouched: AutoDPI does not step
  in and never lists them. For a site or program that does not work properly while AutoDPI is on (a
  bank, a school portal, a game); before, the only way out was to pause everything.
- **DNS servers.** You can now choose on the settings page which servers names are asked of. It was
  possible only by editing the settings file.

**Support report**

- A support report, on macOS as on Windows: Maintenance → **Create a support report**, or the power
  button's menu. One zip file on your desktop with the state, the checks, the list and the log; your
  user name is left out of it. Nothing is sent anywhere. Look inside before sharing: it names the sites
  you opened.
- Windows: the report also has Windows' own DNS and proxy settings, the service's records and what
  Defender did with AutoDPI's files, as the old menu's report did.

**Privacy**

- macOS: the log and the copy of the list the capture reads can now be read by administrators only. They
  name sites you opened, and every account on the computer could read them.
- macOS: "Remove and Delete Everything" now also deletes the logs and the menu bar app. A plain "Remove"
  keeps them, as it keeps the learned lists.
- The README says what AutoDPI changes and keeps on your computer, what leaves it, and how to check a
  download.

**Fixes**

- Some listed sites still did not open: Discord was one (issue #2). When a site asks the browser to start
  its secure connection over with another kind of key, which happens more and more often, the second
  start went out without AutoDPI's disguise and the network cut it. That one is now disguised as well,
  by both engines that do it (tlsrec and ciadpi). The changes are to sing-box and byedpi, two of the
  programs inside AutoDPI; each is kept as a separate file in the source, so you can read exactly what
  was changed, and each was offered to its authors.
- Windows: ciadpi is now built from byedpi's source, as on macOS, instead of taken from byedpi's
  ready-made download, so that it carries the change above.
- The third engine, tlsspoof, sent its decoy in a way DPI boxes saw through, so it opened nothing. It now
  sends it in a way they fall for, so when the first two engines fail there is still a third.
- When the tlsspoof engine cannot send its decoy on your computer (on Windows, when its driver cannot be
  loaded), the measurement of a site and the log now say so and why.
- If ciadpi, one of the helper programs, was not running (an antivirus had taken its file, for instance),
  every site listed for it stopped opening while the state said "Active". Those sites now go through
  the other engines until it is back, and the state line says so.
- Windows: saving the settings or pressing Restart now restarts the service in a moment. It used to be
  down for ten seconds each time, and Windows recorded every restart as the service having stopped
  unexpectedly.
- On a slow connection, such as a phone's hotspot during a download, AutoDPI no longer switches itself
  off for a few minutes: its own connection check gives a slow line more time.
- When the provider of a network could not be found right after a start, AutoDPI gave up after four
  minutes and kept that network's list apart until the next restart. It now keeps trying every few
  minutes.
- After a restart, a network AutoDPI has seen before uses its list from the first moment, not once its
  provider has been looked up again.
- After the language is changed in the settings, the window now shows the new one throughout. Set back
  to the system's language, it stayed half in one, half in the other.
- The settings page no longer accepts a decoy name such as "4" that is not a host name.
- A mistake in a hand-edited settings file put every setting back to its default without a word. The
  state line now says that the file could not be read.
- With DNS servers other than the built-in ones, AutoDPI could not tell which network it was on, and what
  it learned stayed with the router instead of the internet provider.
- The emergency brake is now kept with the installed service; it used to exist only in the folder you
  downloaded. On Windows the brake and removing AutoDPI now also unload the packet driver AutoDPI loaded.
- macOS: after the emergency brake, **Start the service** works again. It used to find nothing to start
  until the next restart of the computer.
- Windows: after the emergency brake, a service started again restarts itself after a crash, as before.
  It used to stay off for good.
- After an update, the folder you first unpacked AutoDPI into still holds the older version. A support
  report or a network measurement started from that folder no longer tries to put its older helper
  programs in place of the ones the installed service uses ("access denied" on Windows).

## 0.1.2 — 2026-11-24

**AutoDPI is smaller**

The part of AutoDPI that captures your traffic is sing-box. Until now it came with everything sing-box
can do; from this version on it carries only what AutoDPI uses.

- AutoDPI takes about 18 MB less space on your disk, and its updates are that much smaller to download.
- Nothing changes in how your connections are handled: it is the same sing-box version, with the same
  settings.
- The libraries inside it were brought up to date.
- Before a new version takes the place of the one you have, it checks on your own computer that it
  works there. If it does not, the version you have stays.
- Going through sing-box's parts one by one and deciding what could go was done with the help of an AI
  assistant.

**Updates**

- Updates are no longer installed by themselves. When a new version is out, AutoDPI tells you in the
  menu bar app, the tray window and the settings page, and installs it when you press Update. (This
  version itself still arrives the old way if you had left automatic updates on.)
- An update that does not work on your computer undoes itself: the version you had comes back.
- An update survives a power cut, a crash, or an antivirus holding one of its files. You are not left
  without a program.
- The update line says what failed (the check, the download or the install) and why.
- macOS: `sudo autodpi install` now also puts AutoDPI.app into Applications and opens it.

**Windows**

- The trial run (7 in the menu) now opens the control panel by itself, so you can watch what it does
  while you try your sites. Press 3 in the menu window to open the panel again, Q to end the trial
  early.

## 0.1.1 — 2026-11-06

**System audit**

- AutoDPI now checks what else on the computer decides where names resolve: DNS rules left by other tools
  (NRPT on Windows, `/etc/resolver` on macOS), other local DNS servers, the DNS of network adapters and
  hosts entries. It also compares the system resolver with encrypted DNS. A problem shows on the status line
  in every app, and `autodpi doctor`, `autodpi status` and the log name it. It changes nothing by itself.
- Windows support reports now include `dns.txt`, written without the program itself, so it is there even
  when the service cannot run.

**Fixes**

- After a network change a blocked site could stay closed for up to ten minutes. Connections cut by the
  capture restarting were taken for the server's refusal.
- Flows that no path could open are now written to the log, so a report shows why a site does not open.
- While a network waited for a login, or the service waited to retry, the log got a new line for every
  attempt. The same reason is now written once.
- The update banner no longer pushes the version line and "Check for updates" out of the Windows tray
  window, which is also a little taller.
- The result of a check for updates now shows right above its button, on the web page and in the apps.

**Documents**

- A longer legal notice and disclaimer in the READMEs.
- The project's copyright now reads Shuushi0, and the documents no longer name specific sites.

## 0.1.0 — 2026-11-03

First public release.

**Service**

- A system-wide background service for macOS (launchd daemon) and Windows (Windows service) that gets
  around SNI-based DPI blocking and DNS poisoning without a VPN account.
- All traffic goes through a sing-box TUN. Sites already known to be blocked on the current network go
  straight to an engine; any other TCP/443 connection tries the real path first, and on a reset or an
  injected reply the observer replays the same ClientHello through an engine, so the very first attempt
  opens. The site is then validated and listed.
- Engines, in a configurable order: `tlsrec` (the ClientHello split into two TLS records), `ciadpi`
  (byedpi's desync chain) and `tlsspoof` (a decoy ClientHello first; root only).
- Learning per network, keyed by the ISP's AS number, stored as registrable domains. Only a reset, an
  injected reply or a clean close right after the ClientHello counts as a block; a link that only times out is looked at again later and never
  listed on the first try. Listed sites are re-tested periodically and leave the list once they open
  directly again; sites that open directly several times in a row take a light path.
- DNS: while active, the system resolver points at 1.1.1.1, which the TUN answers over DoH with two
  racing resolvers; the original setting is saved and restored. QUIC is refused only for listed sites,
  and IPv6 is captured only when the network has it. Local and internal names (`.lan`, `.corp`,
  single-word names, `local_domains`) are answered by the network's own DNS.
- `escalate_on_silence` lets a flow that only times out try every engine (networks that drop packets
  silently).
- Fail-open: helpers die with the daemon, the capture is released when its health checks keep failing,
  and re-engaging backs off. While another VPN tunnel, or on Windows GoodbyeDPI or zapret, is running,
  the service waits in standby.
- Pause and resume, and a clean shutdown that the service manager respects until the next start or
  boot.

**Updates**

- The service looks for a newer release once a day (`update_check_hours`), checks its signature and,
  with `auto_update` (on by default), installs it once the connection is idle; a new version that does
  not come up properly is rolled back. With automatic updates off, the apps and the page announce it
  with Update, Notes and Skip.
- Settings → Updates on the page; Check for updates in the menu bar app and the tray window;
  `autodpi update` on the command line.

**Apps**

- macOS menu bar app: state-colored shield; a popover with the state, pause/resume, the network,
  counters, recent events and the learned list with search; opens the settings page; shuts the service
  down or quits; starts a stopped service under the administrator prompt.
- Windows tray app, installed with the service: the same shield in the notification area, a popup with
  the same content as the macOS popover (WebView2), a right-click menu, autostart at sign-in, and
  "hide the icon" with a way back through the Start menu.
- Settings page (`autodpi ui`): Overview, List, Settings, Maintenance and Log tabs. Add or remove sites,
  edit the engine order and the settings (saved under an administrator prompt or UAC), run maintenance
  (refresh the capture, flush DNS, re-test, restart, clear logs, reset lists) and filter the journal.
  The tray popup is its compact view.

**Command line**

- `install`, `uninstall [--purge]`, `status`, `list [--all]`, `add`, `remove`, `test [--all]`,
  `pause`, `resume`, `networks`, `log`, `maint <action>`, `update`, `ui`, `doctor`, `lab`, `version`.

**Windows**

- `AutoDPI.cmd` opens a menu (install, status, control panel, pause and resume, network lab, a
  five-minute trial, report, uninstall, emergency brake, stopping GoodbyeDPI or zapret);
  `AutoDPI Panel.cmd` opens the settings page.
- `restore-network.ps1` (and `restore-network.sh` on macOS) is the emergency brake: it stops everything
  and puts DNS back.

**Languages**

- English and Turkish everywhere: the command line, the apps, the page, the Windows menu and the
  emergency brakes. The system's language decides; the `language` setting or `AUTODPI_LANG` overrides
  it.

**Build**

- One self-contained binary per platform with sing-box 1.14.4 (a slim build from pinned source) and
  byedpi 0.17.3 embedded and checksum-verified; `scripts/release.sh` builds both archives,
  `SHA256SUMS` and its signature `SHA256SUMS.sig`.
