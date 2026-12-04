import SwiftUI
import AppKit

/// This copy is leaving because another one runs: that one shows its panel,
/// as the user opened AutoDPI. Not at login, where two starts (the login
/// entry and "Open at Login") would otherwise bring up a panel unasked.
func askForThePanel() {
    if MainActor.assumeIsolated({ MainWindow.startedAtLogin(arguments: cliArgs) }) { return }
    DistributedNotificationCenter.default().postNotificationName(MainWindow.showRequest, object: nil, userInfo: nil, deliverImmediately: true)
}

// Developer/test modes (see DevTools.swift) run headless and exit.
let cliArgs = Array(CommandLine.arguments.dropFirst())
if MainActor.assumeIsolated({ DevTools.run(cliArgs) }) { exit(0) }

// --problem: the service started this copy because AutoDPI is in an error
// and the icon was hidden (or the app quit). It shows the icon until the
// error is over and then quits; it changes no setting, and a copy that runs
// already is enough.
let problemMode = cliArgs.contains("--problem")

// "Hide the icon, keep running": the login entry leaves it hidden; opening
// AutoDPI by hand brings it back. For --problem the hidden mark stays: the
// icon goes again once the error is over.
if !problemMode {
    if MainActor.assumeIsolated({ MainWindow.startedAtLogin(arguments: cliArgs) }) {
        if UserDefaults.standard.bool(forKey: AppStore.hiddenKey) { exit(0) }
    } else {
        UserDefaults.standard.removeObject(forKey: AppStore.hiddenKey)
    }
}

// One menu bar item is enough. Three cases when another copy is running:
// - it is an older version (a newer AutoDPI was put beside it, "Keep Both"
//   in Finder, or opened from the disk image): this one takes its place, or
//   the user would go on looking at the old one;
// - it is on its way out (an install started from a copy elsewhere opens
//   this one from /Applications a moment before that copy quits): wait;
// - it is simply running: ask it to show its window and leave. Opening the
//   app again used to do nothing at all, which looked like a broken app.
if let bid = Bundle.main.bundleIdentifier {
    func others() -> [NSRunningApplication] {
        NSRunningApplication.runningApplications(withBundleIdentifier: bid)
            .filter { $0.processIdentifier != ProcessInfo.processInfo.processIdentifier && !$0.isTerminated }
    }
    func isOlder(_ o: NSRunningApplication) -> Bool {
        guard let u = o.bundleURL, let theirs = Bundle(url: u) else { return false }
        return AppVersion.bundle(Bundle.main, isNewerThan: theirs)
    }
    var replacing = false
    for o in others() where isOlder(o) {
        o.terminate()
        replacing = true
    }
    // Waiting is for a copy that is going: one this copy just asked to quit,
    // or the one an install ran from (it opens this copy with --takeover and
    // then quits). A copy that is simply running is asked for its window at
    // once: waiting there only kept the user six seconds without one.
    if replacing || cliArgs.contains("--takeover") {
        var waited = 0
        while !others().isEmpty && waited < 30 { usleep(200_000); waited += 1 } // up to six seconds
        // An older copy that would not quit in time (an alert of its own was
        // open, say) is ended: an older version does not answer the request
        // for its window, and this copy leaving would leave the user with
        // the old one or, once it went, with none.
        // SIGKILL: forceTerminate() sends SIGTERM, which this app (0.1.2 too)
        // turns into a polite quit, and a hung copy stays.
        let stuck = others().filter(isOlder)
        if !stuck.isEmpty {
            stuck.forEach { kill($0.processIdentifier, SIGKILL) }
            waited = 0
            while !others().filter(isOlder).isEmpty && waited < 10 { usleep(200_000); waited += 1 }
        }
    }
    if !others().isEmpty {
        if !problemMode { askForThePanel() }
        exit(0)
    }
}

// The check above sees only copies that have already registered with macOS,
// which an app does once it is running. Two copies started in the same moment
// (the login entry runs the program itself, and the user may also have
// AutoDPI under "Open at Login") would each miss the other: a lock that only
// one process can hold settles it. Held for as long as this copy runs.
var instanceLock: Int32 = -1
do {
    let dir = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first?
        .appendingPathComponent("com.autodpi.menubar", isDirectory: true)
    if let dir {
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        instanceLock = open(dir.appendingPathComponent("instance.lock").path, O_CREAT | O_RDWR | O_CLOEXEC, 0o600)
    }
    if instanceLock >= 0 {
        var waited = 0 // a copy on its way out lets go when it ends
        while flock(instanceLock, LOCK_EX | LOCK_NB) != 0 && waited < 30 { usleep(200_000); waited += 1 }
        if waited >= 30 {
            if !problemMode { askForThePanel() }
            exit(0)
        }
    }
}

// Stop cleanly on SIGTERM/SIGINT so the child `autodpi ui` goes away too.
signal(SIGTERM, SIG_IGN)
signal(SIGINT, SIG_IGN)
let termSource = DispatchSource.makeSignalSource(signal: SIGTERM, queue: .main)
termSource.setEventHandler { NSApp.terminate(nil) }
termSource.resume()
let intSource = DispatchSource.makeSignalSource(signal: SIGINT, queue: .main)
intSource.setEventHandler { NSApp.terminate(nil) }
intSource.resume()

MainActor.assumeIsolated { AppStore.shared.problemMode = problemMode }
MainActor.assumeIsolated { AppStore.shared.start() }
MainActor.assumeIsolated { MainWindow.shared.arm(arguments: cliArgs) }
AutoDPIApp.main()
