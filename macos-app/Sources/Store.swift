import Foundation
import SwiftUI

/// What the menu bar icon and header show. The daemon's own states plus
/// `.unreachable` for "no answer on the control socket".
enum AppState: String {
    case starting, active, standby, paused, offline, error, unreachable

    init(daemonState: String) {
        self = AppState(rawValue: daemonState) ?? .error
    }

    var title: String {
        switch self {
        case .active: return loc("Aktif", "Active")
        case .standby: return loc("Beklemede", "Standby")
        case .paused: return loc("Duraklatıldı", "Paused")
        case .offline: return loc("Çevrimdışı", "Offline")
        case .error: return loc("Hata", "Error")
        case .starting: return loc("Başlıyor", "Starting")
        case .unreachable: return loc("Ulaşılamıyor", "Unreachable")
        }
    }

    var color: Color {
        switch self {
        case .active: return Color(red: 0.19, green: 0.78, blue: 0.35)
        case .starting: return Color(red: 0.25, green: 0.55, blue: 0.98)
        case .standby: return Color(red: 0.98, green: 0.69, blue: 0.10)
        case .paused: return Color(red: 0.55, green: 0.58, blue: 0.66)
        case .offline: return Color(red: 0.55, green: 0.58, blue: 0.66)
        case .error: return Color(red: 0.95, green: 0.27, blue: 0.27)
        case .unreachable: return Color(red: 0.55, green: 0.58, blue: 0.66)
        }
    }

    var symbol: String {
        switch self {
        case .active: return "checkmark.shield.fill"
        case .starting, .standby: return "shield.lefthalf.filled"
        case .paused: return "pause.circle.fill"
        case .offline: return "wifi.slash"
        case .error: return "exclamationmark.shield.fill"
        case .unreachable: return "shield.slash.fill"
        }
    }
}

@MainActor
final class AppStore: ObservableObject {
    @Published private(set) var status: DaemonStatus?
    @Published private(set) var log: [JournalEntry] = []      // newest first
    @Published private(set) var networks: [NetworkList] = []
    @Published private(set) var connectionError: DaemonError?
    @Published private(set) var actionError: String?
    @Published private(set) var info: String?
    @Published private(set) var busy = false {
        didSet { if !busy { busyWith = nil } }
    }
    /// Which action keeps it busy, for the button that says so ("install",
    /// "trial"), so that the trial's button does not make Install say
    /// "Installing…".
    @Published private(set) var busyWith: String?
    @Published private(set) var updateResult: String?
    @Published private(set) var updateResultIsError = false
    /// When a five-minute trial ends (wall clock), and whether one ended
    /// while the app looked on: the panel then says so instead of going
    /// back to "not installed" without a word.
    @Published private(set) var trialEnd: Date?
    /// The emergency brake was applied: the stopped service's card says so
    /// (as in the Windows window) until the service answers again.
    @Published private(set) var braked = false
    @Published private(set) var trialOver = false
    /// A trial was just started: the service needs a few seconds to answer.
    @Published private(set) var trialStarting: Date?
    /// The system proxy points at this Mac (SpoofDPI and the like set it):
    /// what macOS has in place of Windows' GoodbyeDPI warning.
    @Published private(set) var localProxy: LocalProxy?

    /// Polling pace. While the popover is open the data is live (2 s); while it is
    /// closed only the menu bar icon depends on it, so one cheap `status` call every
    /// 30 s is enough (the popover refreshes everything the moment it opens).
    static let openInterval: UInt64 = 2_000_000_000
    static let openErrorInterval: UInt64 = 5_000_000_000
    static let closedInterval: UInt64 = 30_000_000_000

    private let client: DaemonClient
    private var pollTask: Task<Void, Never>?
    private var errorClear: Task<Void, Never>?
    private(set) var popoverVisible = false
    /// A preview store: the panel's own refresh on appearing read the real
    /// service of the Mac the screenshots were made on.
    private var frozen = false
    private var previewDNSLeft = false
    /// The service has answered this copy of the app, if only with a refusal.
    private var sawService = false
    /// AUTODPI_TRACE=1 logs popover visibility changes and each poll to stderr (testing aid).
    static let trace = ProcessInfo.processInfo.environment["AUTODPI_TRACE"] == "1"

    init(client: DaemonClient = .shared) {
        self.client = client
        // The settings page switches the icon from another process
        // (`defaults write`); this sees it at once.
        colorIconWatch = UserDefaults.standard.observe(\.colorIcon, options: [.new]) { _, _ in
            Task { @MainActor in AppStore.shared.syncColorIcon() }
        }
        stateTextWatch = UserDefaults.standard.observe(\.stateText, options: [.new]) { _, _ in
            Task { @MainActor in AppStore.shared.syncColorIcon() }
        }
    }

    /// Fixed data for previews and screenshots; never polls.
    init(preview status: DaemonStatus?, log: [JournalEntry], networks: [NetworkList], error: DaemonError? = nil) {
        self.client = .shared
        self.frozen = true
        self.status = status
        self.log = log
        self.networks = networks
        self.connectionError = error
    }

    var state: AppState {
        if connectionError?.isUnreachable == true { return .unreachable }
        guard let s = status else { return .unreachable }
        return AppState(daemonState: s.state)
    }

    var isPaused: Bool { state == .paused }

    /// The service answers, but not to this account: only administrators may
    /// use its socket.
    var isDenied: Bool {
        if case .denied? = connectionError { return true }
        return false
    }

    /// Where the service keeps the user's DNS setting while it holds it.
    nonisolated static let dnsSaved = "/Library/Application Support/AutoDPI/dns-saved.json"

    /// Nothing is installed or running, and the DNS setting of a trial that
    /// was cut short (the Mac was shut down in the middle of it) was never
    /// put back: macOS does not let it be changed during a shutdown, and an
    /// installed service puts it right at its next start. Here there is none.
    var dnsLeftBehind: Bool {
        if frozen { return previewDNSLeft }
        // Not once this copy has seen the service: a trial that ends puts the
        // setting back a moment after it stops answering. After a shutdown
        // the app was started anew.
        guard !sawService, case .notRunning? = connectionError, !serviceInstalled, canBrake, trialStarting == nil, !busy else { return false }
        return FileManager.default.fileExists(atPath: Self.dnsSaved)
    }

    /// The state in a word, as the header shows it. A service that is not
    /// installed is not "unreachable": there is nothing to reach yet.
    var stateTitle: String {
        if state == .unreachable, case .notRunning? = connectionError {
            return serviceInstalled ? loc("Kapalı", "Off") : loc("Kurulu değil", "Not installed")
        }
        if isDenied { return loc("Çalışıyor", "Running") }
        return state.title
    }

    /// The list of the network the daemon is on right now.
    var currentList: NetworkList? {
        networks.first(where: { $0.current }) ?? networks.first
    }

    // MARK: polling

    func start() {
        guard pollTask == nil else { return }
        pollTask = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                let visible = self.popoverVisible
                await self.refresh(full: visible)
                let ns: UInt64
                // With the settings page open the icon follows it closely: the
                // page's "Try the states" lasts 20 seconds, and at the closed
                // pace the icon could miss it or keep it for 30 more.
                if !visible { ns = self.problemMode || SettingsLauncher.shared.isRunning ? Self.openErrorInterval : Self.closedInterval }
                else { ns = self.connectionError != nil ? Self.openErrorInterval : Self.openInterval }
                try? await Task.sleep(nanoseconds: ns)
            }
        }
    }

    func stop() {
        pollTask?.cancel()
        pollTask = nil
    }

    /// Called when the popover window appears or disappears. Opening refreshes at once
    /// and switches to live polling; closing drops back to the slow icon-only poll.
    func setPopoverVisible(_ visible: Bool) {
        guard visible != popoverVisible else { return }
        popoverVisible = visible
        if visible { checkProxy() } // looked at when the panel opens, not all the time
        if Self.trace { FileHandle.standardError.write(Data("popover visible=\(visible)\n".utf8)) }
        if pollTask != nil { stop(); start() }
    }

    /// `full: false` asks only for `status` and publishes it only if what the menu bar
    /// icon shows (state, or reachability) changed, so a closed popover causes no redraws.
    func refresh(full: Bool = true) async {
        if frozen { return }
        syncColorIcon() // in case the change notice from the settings page was missed
        if Self.trace { FileHandle.standardError.write(Data("poll full=\(full)\n".utf8)) }
        let c = client
        let result = await Task.detached(priority: .utility) { () -> Result<(DaemonStatus, [JournalEntry]?, [NetworkList]?), DaemonError> in
            do {
                let st = try c.call(["cmd": "status"], as: DaemonStatus.self)
                guard full else { return .success((st, nil, nil)) }
                // A failed log/list call must not blank out a good status.
                let lg = (try? c.call(["cmd": "log", "n": 40], as: [JournalEntry].self)) ?? []
                let ls = (try? c.call(["cmd": "list"], as: ListResult.self))?.networks ?? []
                return .success((st, lg, ls))
            } catch let e as DaemonError {
                return .failure(e)
            } catch {
                return .failure(.io("\(error)"))
            }
        }.value

        switch result {
        case .success(let (st, lg, ls)):
            sawService = true
            UpdateFollower.follow(st)
            SettingsLauncher.shared.closeIfOutdated()
            noteTrial(st)
            if braked { braked = false } // running again: the brake is history
            leaveIfFixed(st)
            if let lg, let ls {
                if status != st { status = st }
                let ordered = Array(lg.reversed())
                if log != ordered { log = ordered }
                if networks != ls { networks = ls }
            } else if AppState(daemonState: st.state) != state || st.detail != status?.detail || st.update != status?.update {
                status = st
            }
            if connectionError != nil { connectionError = nil }
        case .failure(let e):
            if case .denied = e { sawService = true }
            if connectionError != e { connectionError = e }
            if e.isUnreachable {
                noteTrial(nil)
                if status != nil { status = nil }
                if !log.isEmpty { log = [] }
                if !networks.isEmpty { networks = [] }
            }
        }
    }

    // MARK: actions

    func togglePause() {
        let cmd = isPaused ? "resume" : "pause"
        guard !busy else { return }
        busy = true
        let c = client
        Task { [weak self] in
            let err: DaemonError? = await Task.detached {
                do { try c.send(["cmd": cmd]); return nil }
                catch let e as DaemonError { return e }
                catch { return .io("\(error)") }
            }.value
            guard let self else { return }
            if let err { self.showActionError(err.message) }
            await self.refresh()
            // The daemon applies pause/resume asynchronously (it stops or restarts
            // sing-box), so keep looking until the state has settled.
            if err == nil {
                let wantPaused = cmd == "pause"
                for _ in 0..<16 {
                    let settled = wantPaused ? self.state == .paused : (self.state != .paused && self.state != .starting)
                    if settled { break }
                    try? await Task.sleep(nanoseconds: 500_000_000)
                    await self.refresh()
                }
            }
            self.busy = false
        }
    }

    /// Runs one of the daemon's update actions: check, install or skip.
    func updateAction(_ action: String) {
        guard !busy else { return }
        busy = true
        if action == "check" { showUpdateResult(loc("Denetleniyor…", "Checking…"), keep: true) }
        let c = client
        Task { [weak self] in
            let r: Result<UpdateInfo, DaemonError> = await Task.detached {
                do { return .success(try c.call(["cmd": "update", "action": action], as: UpdateInfo.self, timeout: 45)) }
                catch let e as DaemonError { return .failure(e) }
                catch { return .failure(.io("\(error)")) }
            }.value
            guard let self else { return }
            self.busy = false
            switch r {
            case .failure(let e):
                if action == "check" { self.showUpdateResult(e.message, isError: true) }
                else { self.showActionError(e.message) }
            case .success(let u):
                if action == "check" {
                    if !u.error.isEmpty { self.showUpdateResult(loc("Denetlenemedi: \(u.error)", "The check failed: \(u.error)"), isError: true) }
                    else if u.latest.isEmpty { self.showUpdateResult(loc("AutoDPI güncel.", "AutoDPI is up to date.")) }
                    else { self.showUpdateResult(loc("Sürüm \(u.latest) hazır.", "Version \(u.latest) is out.")) }
                } else if action == "install" {
                    self.showInfo(loc("Güncelleme başladı; servis birazdan yeniden başlayacak.", "The update started; the service restarts shortly."))
                }
            }
            await self.refresh()
        }
    }

    /// Stops the daemon for real (it exits cleanly and launchd leaves it
    /// down), then quits the app. If the daemon cannot be told, the app stays.
    func shutdownServiceAndQuit() {
        guard !busy else { return }
        if status == nil || connectionError?.isUnreachable == true {
            NSApp.terminate(nil) // nothing to stop
            return
        }
        busy = true
        let c = client
        Task { [weak self] in
            let err: DaemonError? = await Task.detached {
                do { try c.send(["cmd": "maint", "action": "shutdown"]); return nil }
                catch let e as DaemonError { return e }
                catch { return .io("\(error)") }
            }.value
            guard let self else { return }
            self.busy = false
            if let err {
                self.showActionError(loc("Servis kapatılamadı: \(err.message)", "The service did not shut down: \(err.message)"))
                return
            }
            NSApp.terminate(nil)
        }
    }

    /// The launchd job of the system service (internal/paths Label).
    nonisolated static let serviceLabel = "com.autodpi.daemon"
    /// AUTODPI_PLIST is for rendering the app's states on a Mac that has
    /// the service installed (DevTools --render).
    static let plistPath = ProcessInfo.processInfo.environment["AUTODPI_PLIST"] ?? "/Library/LaunchDaemons/\(serviceLabel).plist"

    /// Whether the system service is installed (and so can be started).
    var serviceInstalled: Bool { FileManager.default.fileExists(atPath: Self.plistPath) }

    /// Starts the installed system service under an administrator prompt.
    func startService() {
        guard !busy else { return }
        busy = true
        Task { [weak self] in
            // bootstrap first: the emergency brake takes the job out of
            // launchd (bootout), and kickstart alone then finds nothing to
            // start. When the job is still loaded, bootstrap fails and that
            // is fine. enable before both: a job that was disabled once can
            // be neither loaded nor started.
            let cmd = "/bin/launchctl enable system/\(AppStore.serviceLabel); /bin/launchctl bootstrap system \(AppStore.shellWord(AppStore.plistPath)) 2>/dev/null; /bin/launchctl kickstart system/\(AppStore.serviceLabel)"
            let err: String? = await Task.detached { AppStore.runAdmin(cmd) }.value
            guard let self else { return }
            if let err { self.showActionError(err) }
            if err == nil {
                for _ in 0..<20 { // the daemon needs a moment to open its socket
                    await self.refresh()
                    if self.status != nil { break }
                    try? await Task.sleep(nanoseconds: 500_000_000)
                }
            }
            self.busy = false
        }
    }

    /// Runs a shell command as root through the macOS authorization dialog.
    /// Returns nil on success, otherwise the message to show, a declined
    /// prompt included. Without texts of its own it speaks of starting the
    /// service.
    nonisolated static func runAdmin(_ sh: String, prompt: String? = nil, cancelled: String? = nil, failed: String? = nil) -> String? {
        let prompt = prompt ?? loc("AutoDPI servisini başlatmak için yönetici izni gerekiyor.", "AutoDPI needs administrator permission to start its service.")
        return runScript(appleScript(sh, admin: true, prompt: prompt), cancelled: cancelled, failed: failed)
    }

    /// The AppleScript that runs sh, as root under the authorization dialog
    /// when admin is set.
    nonisolated static func appleScript(_ sh: String, admin: Bool, prompt: String = "") -> String {
        // Inside an AppleScript string: a backslash and a double quote are
        // the two characters that need one.
        let lit = { (s: String) in s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") }
        return "do shell script \"\(lit(sh))\"" + (admin ? " with administrator privileges with prompt \"\(lit(prompt))\"" : "")
    }

    nonisolated static func runScript(_ script: String, cancelled: String? = nil, failed: String? = nil) -> String? {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        p.arguments = ["-e", script]
        let errPipe = Pipe()
        p.standardError = errPipe
        p.standardOutput = FileHandle.nullDevice
        do { try p.run() } catch { return loc("osascript çalıştırılamadı: \(error.localizedDescription)", "osascript did not run: \(error.localizedDescription)") }
        p.waitUntilExit()
        if p.terminationStatus == 0 { return nil }
        let msg = String(data: errPipe.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8)?
            .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
        if msg.contains("-128") { return cancelled ?? loc("Yönetici izni iptal edildi; servis başlatılmadı.", "Administrator permission was cancelled; the service was not started.") }
        return (failed ?? loc("Servis başlatılamadı: ", "The service did not start: ")) + Self.plainError(msg)
    }

    /// What osascript reports, down to what the program itself said: without
    /// "0:123: execution error:" in front, the error number behind, or the
    /// program's own "error: ".
    nonisolated static func plainError(_ msg: String) -> String {
        var m = msg
        if let r = m.range(of: "execution error: ") { m = String(m[r.upperBound...]) }
        if let r = m.range(of: #" \(-?\d+\)$"#, options: .regularExpression) { m.removeSubrange(r) }
        for p in ["hata: ", "error: "] where m.hasPrefix(p) { m = String(m.dropFirst(p.count)) }
        return m.trimmingCharacters(in: .whitespacesAndNewlines)
    }

    // MARK: install and uninstall

    /// The service program this app carries (Contents/Resources/autodpi); in
    /// a development build, the one beside the app.
    nonisolated static var bundledProgram: String? {
        let fm = FileManager.default
        if let r = Bundle.main.resourcePath {
            let p = (r as NSString).appendingPathComponent("autodpi")
            if fm.isExecutableFile(atPath: p) { return p }
        }
        let beside = ((Bundle.main.bundlePath as NSString).deletingLastPathComponent as NSString).appendingPathComponent("autodpi")
        return fm.isExecutableFile(atPath: beside) ? beside : nil
    }

    /// The installed service program.
    nonisolated static let installedProgram = "/Library/Application Support/AutoDPI/autodpi"
    /// Where install puts this app.
    nonisolated static let installedApp = "/Applications/AutoDPI.app"

    /// Whether the app in /Applications is the build this copy is. Read from
    /// its file: Bundle keeps what it read the first time.
    nonisolated static var isInPlace: Bool {
        let there = NSDictionary(contentsOfFile: installedApp + "/Contents/Info.plist")
        return ["CFBundleShortVersionString", "CFBundleVersion"].allSatisfy {
            there?[$0] as? String == Bundle.main.infoDictionary?[$0] as? String
        }
    }

    var canInstall: Bool { Self.bundledProgram != nil }

    /// Where a trial keeps its copy of the program while it runs (the
    /// settings page runs from it then), and its log.
    nonisolated static let trialDir = "/Library/Application Support/AutoDPI/trial"
    /// In /var/log, not /tmp: the trial runs as root, and a fixed name in a
    /// folder anyone can write to could be a link to somewhere else.
    nonisolated static let trialLog = "/var/log/autodpi-deneme.log"

    /// Runs AutoDPI for five minutes without installing it, as on Windows:
    /// it stops by itself and puts the network back. The program runs from a
    /// copy (see carriedCommand), which goes once the trial is over.
    func startTrial() {
        guard !busy, let program = Self.bundledProgram else { return }
        busy = true
        busyWith = "trial"
        trialOver = false
        let lang = L10n.turkish ? "tr" : "en"
        let d = Self.shellWord(Self.trialDir)
        let cmd = "/bin/mkdir -p \(d) && /bin/cp -X \(Self.shellWord(program)) \(d)/autodpi && /usr/bin/xattr -c \(d)/autodpi 2>/dev/null; cd /; "
            + "( AUTODPI_LANG=\(lang) \(d)/autodpi daemon --for 5m --log-file \(Self.shellWord(Self.trialLog)); /bin/rm -rf \(d) ) </dev/null >/dev/null 2>&1 &"
        Task { [weak self] in
            let err: String? = await Task.detached {
                AppStore.runAdmin(cmd,
                    prompt: loc("AutoDPI'ı beş dakika denemek için yönetici izni gerekiyor.", "AutoDPI needs administrator permission for the five-minute trial."),
                    cancelled: loc("Yönetici izni iptal edildi; deneme başlamadı.", "Administrator permission was cancelled; the trial did not start."),
                    failed: loc("Deneme başlamadı: ", "The trial did not start: "))
            }.value
            guard let self else { return }
            if let err {
                self.showActionError(err, seconds: 20)
                self.busy = false
                return
            }
            self.trialStarting = Date()
            for _ in 0..<50 { // the service needs a moment to open its socket
                await self.refresh()
                if self.status != nil || self.isDenied { break }
                try? await Task.sleep(nanoseconds: 500_000_000)
            }
            if self.isDenied {
                // A standard account: the trial runs, and this app cannot ask
                // it how long it has left.
                self.showInfo(loc("Deneme başladı: beş dakika sonra kendiliğinden kapanır. Bu hesap yönetici olmadığı için durumu burada görünmez.", "The trial is running: it stops by itself in five minutes. Its state does not show here, because this account is not an administrator."), seconds: 60)
            } else if self.status == nil {
                self.showActionError(loc("Deneme başlamadı. Ayrıntı \(Self.trialLog) dosyasında.", "The trial did not start. The details are in \(Self.trialLog)."), seconds: 30)
            } else {
                self.showInfo(loc("Deneme başladı: beş dakika sonra kendiliğinden kapanır.", "The trial is running: it stops by itself in five minutes."), seconds: 8)
            }
            self.trialStarting = nil
            self.busy = false
        }
    }

    /// "Stop the trial" and "Install Now" on the trial's card. The trial's
    /// service shuts down the clean way (it puts the network back itself;
    /// no password: the control socket takes the request from this user).
    /// Installing waits until the trial has tidied up and its copy is gone
    /// (trialDir): that tidying up, run beside an install, would remove
    /// what the install had just put down.
    func stopTrial(thenInstall: Bool = false) {
        guard !busy else { return }
        busy = true
        let c = client
        Task { [weak self] in
            let err: DaemonError? = await Task.detached {
                do { try c.send(["cmd": "maint", "action": "shutdown"]); return nil }
                catch let e as DaemonError { return e.isUnreachable ? nil : e } // gone already
                catch { return .io("\(error)") }
            }.value
            guard let self else { return }
            if let err {
                self.showActionError(err.message)
                self.busy = false
                return
            }
            var gone = false
            for _ in 0..<80 { // up to 20 s: the service takes at most 18
                if !FileManager.default.fileExists(atPath: Self.trialDir) { gone = true; break }
                try? await Task.sleep(nanoseconds: 250_000_000)
            }
            self.trialEnd = nil
            self.trialOver = false // ended on purpose: no "the trial is over" note
            await self.refresh()
            self.busy = false
            if !gone {
                self.showActionError(loc("Deneme durmadı; birkaç saniye sonra yeniden deneyin.", "The trial did not stop; try again in a few seconds."))
                return
            }
            if thenInstall {
                self.installService()
            } else {
                self.showInfo(loc("Deneme durduruldu; ağ ayarlarınız eski hâline döndü.", "The trial was stopped; your network settings are back to what they were."), seconds: 8)
            }
        }
    }

    /// Follows the trial's clock from each status: set while one runs, and
    /// "over" once the service is gone after one that was nearly done.
    func noteTrial(_ s: DaemonStatus?) {
        // Assigned only on a change: each assignment of a published value
        // redraws the menu bar icon and the closed popover.
        if let s, s.trialLeft > 0 {
            trialEnd = Date().addingTimeInterval(TimeInterval(s.trialLeft))
            if trialOver { trialOver = false }
        } else if s == nil, let end = trialEnd {
            trialOver = end.timeIntervalSinceNow < 20
            trialEnd = nil
        } else if s != nil, trialEnd != nil {
            trialEnd = nil
        }
    }

    // MARK: a proxy left behind

    /// Reads the system proxy (as this user) and tells whether something
    /// answers at it.
    func checkProxy() {
        Task { [weak self] in
            let found = await Task.detached(priority: .utility) { LocalProxy.current() }.value
            guard let self else { return }
            if self.localProxy != found { self.localProxy = found }
        }
    }

    /// Turns the system proxy off on every network service where it points
    /// at this Mac, under the administrator prompt. The program behind it
    /// (if one still runs) is left alone; it is simply no longer used.
    func clearLocalProxy() {
        guard !busy else { return }
        busy = true
        let cmd = "/usr/sbin/networksetup -listallnetworkservices | /usr/bin/tail -n +2 | /usr/bin/sed 's/^\\*//' | while IFS= read -r s; do "
            + "for k in webproxy securewebproxy socksfirewallproxy; do "
            + "if /usr/sbin/networksetup -get$k \"$s\" | /usr/bin/grep -qE '^Server: (127\\.0\\.0\\.1|localhost|::1)$'; then /usr/sbin/networksetup -set${k}state \"$s\" off; fi; "
            + "done; done"
        Task { [weak self] in
            let err: String? = await Task.detached {
                AppStore.runAdmin(cmd,
                    prompt: loc("Proxy ayarını kapatmak için yönetici izni gerekiyor.", "AutoDPI needs administrator permission to turn the proxy setting off."),
                    cancelled: loc("Yönetici izni iptal edildi; proxy ayarı değişmedi.", "Administrator permission was cancelled; the proxy setting was not changed."),
                    failed: loc("Proxy ayarı kapatılamadı: ", "The proxy setting was not turned off: "))
            }.value
            guard let self else { return }
            self.busy = false
            if let err { self.showActionError(err, seconds: 20); return }
            let left = await Task.detached(priority: .utility) { LocalProxy.current() }.value
            self.localProxy = left
            if left == nil { self.showInfo(loc("Proxy ayarı kapatıldı.", "The proxy setting was turned off."), seconds: 8) }
        }
    }

    /// For the rendered screenshots (DevTools --render): states that only
    /// a real trial or a real proxy setting would bring about.
    func preview(proxy: LocalProxy? = nil, trialEnd: Date? = nil, trialOver: Bool = false, dnsLeft: Bool = false) {
        previewDNSLeft = dnsLeft
        localProxy = proxy
        self.trialEnd = trialEnd
        self.trialOver = trialOver
    }

    // MARK: the icon

    /// Started by the service for an error (--problem): the app quits once
    /// the error is over, unless the user has opened AutoDPI meanwhile.
    var problemMode = false

    /// The user opened AutoDPI while this copy ran: it stays, and the icon
    /// is no longer hidden.
    func openedByHand() {
        problemMode = false
        UserDefaults.standard.removeObject(forKey: Self.hiddenKey)
    }

    /// In problem mode, the service works again (not just trying again:
    /// "starting"), the panel is closed and nothing is under way: the icon
    /// goes again if it was hidden. If it was not (the app had been quit,
    /// or this copy got in before the one login starts), it stays.
    private func leaveIfFixed(_ st: DaemonStatus) {
        guard problemMode, !popoverVisible, !busy, NSApp.modalWindow == nil else { return }
        switch AppState(daemonState: st.state) {
        case .active, .paused, .standby, .offline: break
        default: return
        }
        if UserDefaults.standard.bool(forKey: Self.hiddenKey) {
            SettingsLauncher.shared.detach() // an open settings page stays
            NSApp.terminate(nil)
        } else {
            problemMode = false
        }
    }

    /// UserDefaults key: the menu bar shows the colored shields of earlier
    /// versions instead of the plain (template) ones. The settings page
    /// writes it too (cmd/autodpi/ui.go colorIconKey).
    nonisolated static let colorIconKey = "colorIcon"
    @Published private(set) var colorIcon = UserDefaults.standard.bool(forKey: AppStore.colorIconKey)
    private var colorIconWatch: NSKeyValueObservation?

    /// UserDefaults key: the state is written beside the icon ("Active").
    /// Off by default; the settings page writes it too (stateTextKey there).
    nonisolated static let stateTextKey = "stateText"
    @Published private(set) var stateText = UserDefaults.standard.bool(forKey: AppStore.stateTextKey)
    private var stateTextWatch: NSKeyValueObservation?

    /// Picks up both looks after the settings page changed them.
    func syncColorIcon() {
        let on = UserDefaults.standard.bool(forKey: Self.colorIconKey)
        if on != colorIcon { colorIcon = on }
        let text = UserDefaults.standard.bool(forKey: Self.stateTextKey)
        if text != stateText { stateText = text }
    }

    /// UserDefaults key: the icon was hidden; the login entry then leaves it
    /// hidden, and opening AutoDPI from Applications brings it back.
    nonisolated static let hiddenKey = "iconHidden"

    /// "Hide the icon, keep running": the menu bar app quits; the service
    /// runs on. The icon stays away at login too unless the box is ticked,
    /// which is what "Quit the menu bar app only" used to do.
    func confirmHide() {
        let a = NSAlert()
        a.messageText = loc("Simge gizlensin mi?", "Hide the icon?")
        a.informativeText = loc("Simge menü çubuğundan kalkar. AutoDPI arka planda çalışmaya devam eder.\n\nSimgeyi geri getirmek için Uygulamalar klasöründen AutoDPI'ı açın.",
                                "The icon leaves the menu bar. AutoDPI keeps running in the background.\n\nOpen AutoDPI from the Applications folder to bring the icon back.")
        a.showsSuppressionButton = true
        a.suppressionButton?.title = loc("Bir sonraki oturum açılışında geri gelsin", "Bring it back at the next login")
        a.suppressionButton?.state = .off
        a.addButton(withTitle: loc("Simgeyi gizle", "Hide the Icon"))
        a.addButton(withTitle: loc("Vazgeç", "Cancel"))
        a.buttons[1].keyEquivalent = "\u{1b}" // Esc: macOS gives it only to a button named "Cancel"
        NSApp.activate(ignoringOtherApps: true)
        guard a.runModal() == .alertFirstButtonReturn else { return }
        if a.suppressionButton?.state == .on {
            UserDefaults.standard.removeObject(forKey: Self.hiddenKey) // back at the next login
        } else {
            UserDefaults.standard.set(true, forKey: Self.hiddenKey)
        }
        SettingsLauncher.shared.detach() // an open settings page stays
        NSApp.terminate(nil)
    }

    /// The installed service is an older version than this app and the
    /// program it carries.
    var serviceIsOlder: Bool {
        guard canInstall, let v = status?.version, !v.isEmpty else { return false }
        return AppVersion.isNewer(AppVersion.mine, than: v)
    }

    /// Writes the support report to the desktop with the installed program
    /// (as this user: administrators may read the service's log) and shows
    /// it in Finder. Nothing is sent anywhere.
    func writeReport() {
        guard !busy, FileManager.default.isExecutableFile(atPath: Self.installedProgram) else { return }
        busy = true
        showInfo(loc("Rapor hazırlanıyor… (bir dakika sürebilir)", "Collecting the report… (this can take a minute)"), seconds: 120)
        let name = L10n.turkish ? "autodpi-rapor.zip" : "autodpi-report.zip"
        let desktop = FileManager.default.urls(for: .desktopDirectory, in: .userDomainMask).first ?? FileManager.default.homeDirectoryForCurrentUser
        let out = desktop.appendingPathComponent(name)
        Task { [weak self] in
            let ok: Bool = await Task.detached {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: AppStore.installedProgram)
                p.arguments = ["report", "-o", out.path]
                p.standardOutput = FileHandle.nullDevice
                p.standardError = FileHandle.nullDevice
                do { try p.run() } catch { return false }
                p.waitUntilExit()
                return p.terminationStatus == 0
            }.value
            guard let self else { return }
            self.busy = false
            if ok {
                self.showInfo(loc("Rapor masaüstünüze yazıldı: \(name). Açtığınız sitelerin adlarını içerir; paylaşmadan önce içine bakın, herkese açık bir yere koymayın.",
                                  "The report was written to your desktop: \(name). It names the sites you opened; look inside before sharing, and do not put it anywhere public."), seconds: 60)
                NSWorkspace.shared.activateFileViewerSelecting([out])
            } else {
                self.info = nil
                self.showActionError(loc("Rapor yazılamadı.", "The report could not be written."), seconds: 20)
            }
        }
    }

    /// One word for the shell, whatever is in it.
    nonisolated static func shellWord(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }

    /// The command that runs the carried program as root with args. The
    /// program is run from a copy: the one in the app still carries the mark
    /// of a download (which macOS refuses to run without asking), and an app
    /// opened straight from the disk image sits on a read-only volume. All
    /// output goes to stderr, which is what a failure is reported from.
    nonisolated static func carriedCommand(_ program: String, _ args: [String]) -> String {
        let lang = L10n.turkish ? "tr" : "en"
        let words = args.map(shellWord).joined(separator: " ")
        return "T=$(/usr/bin/mktemp -d /tmp/autodpi-setup.XXXXXX) || exit 1; "
            + "trap '/bin/rm -rf \"$T\"' EXIT; "
            + "/bin/cp -X \(shellWord(program)) \"$T/autodpi\" || exit 1; "
            + "/usr/bin/xattr -c \"$T/autodpi\" 2>/dev/null; "
            + "AUTODPI_LANG=\(lang) \"$T/autodpi\" \(words) 1>&2"
    }

    /// Installs the service with the program this app carries, under the
    /// administrator prompt. An app that is not in /Applications is put there
    /// by the install and opened from there; this copy then quits.
    func installService() {
        guard !busy, let program = Self.bundledProgram else { return }
        busy = true
        busyWith = "install"
        let bundle = Bundle.main.bundlePath
        let cmd = Self.carriedCommand(program, ["install", "--app", bundle, "--uid", String(getuid())])
        Task { [weak self] in
            let err: String? = await Task.detached {
                AppStore.runAdmin(cmd,
                    prompt: loc("AutoDPI'ı kurmak için yönetici izni gerekiyor.", "AutoDPI needs administrator permission to install."),
                    cancelled: loc("Yönetici izni iptal edildi; AutoDPI kurulmadı.", "Administrator permission was cancelled; AutoDPI was not installed."),
                    failed: loc("Kurulamadı: ", "Not installed: "))
            }.value
            guard let self else { return }
            if let err {
                self.showActionError(err, seconds: 20)
                self.busy = false
                return
            }
            if (bundle as NSString).standardizingPath != Self.installedApp, !Self.isInPlace {
                // The service is in, the app could not be copied (install
                // only warns about it). Quitting now left nothing on screen.
                self.showActionError(loc("Servis kuruldu ve çalışıyor, ama uygulama Uygulamalar klasörüne kopyalanamadı. AutoDPI'ı oraya kendiniz sürükleyin.", "The service is installed and running, but the app could not be copied to the Applications folder. Drag AutoDPI there yourself."), seconds: 60)
                await self.refresh()
                self.busy = false
                return
            }
            if (bundle as NSString).standardizingPath != Self.installedApp {
                NSApp.terminate(nil) // the installed copy has been opened in this one's place
                return
            }
            for _ in 0..<40 { // the service needs a moment to open its socket
                await self.refresh()
                if self.status != nil { break }
                try? await Task.sleep(nanoseconds: 500_000_000)
            }
            if self.status != nil {
                self.showInfo(loc("Kuruldu. AutoDPI her açılışta kendiliğinden başlar; simgesi menü çubuğunda.", "Installed. AutoDPI starts by itself at every boot; its icon is in the menu bar."), seconds: 10)
            }
            self.busy = false
        }
    }

    /// The emergency brake script: the copy install keeps in the service's
    /// folder, or the one this app carries.
    nonisolated static var brakeScript: String? {
        var candidates = ["/Library/Application Support/AutoDPI/restore-network.sh"]
        if let r = Bundle.main.resourcePath { candidates.append((r as NSString).appendingPathComponent("restore-network.sh")) }
        return candidates.first { FileManager.default.isReadableFile(atPath: $0) }
    }

    var canBrake: Bool { Self.brakeScript != nil }

    /// Asks first, then stops everything and puts the network back, under
    /// the administrator prompt. For the day the internet does not work and
    /// AutoDPI may be why.
    func confirmBrake() {
        guard !busy, canBrake else { return }
        let a = NSAlert()
        a.alertStyle = .warning
        a.messageText = loc("Acil fren kullanılsın mı?", "Use the emergency brake?")
        a.informativeText = loc("AutoDPI durdurulur ve ağ ayarlarınız (DNS) eski hâline getirilir. İnternetiniz AutoDPI yüzünden çalışmıyorsa bunu kullanın. Servis, bilgisayar yeniden açılana ya da siz yeniden başlatana kadar kapalı kalır.",
                                "AutoDPI is stopped and your network settings (DNS) are put back. Use this when your internet does not work because of AutoDPI. The service stays off until the computer restarts or you start it again.")
        a.addButton(withTitle: loc("Acil freni kullan", "Use the Brake"))
        a.addButton(withTitle: loc("Vazgeç", "Cancel"))
        a.buttons[1].keyEquivalent = "\u{1b}" // Esc: macOS gives it only to a button named "Cancel"
        NSApp.activate(ignoringOtherApps: true)
        guard a.runModal() == .alertFirstButtonReturn else { return }
        runBrake()
    }

    /// Runs the brake script: from the emergency brake, and from the card
    /// about a DNS setting left behind (dnsLeftBehind).
    func runBrake() {
        guard !busy, let script = Self.brakeScript else { return }
        let wasInstalled = serviceInstalled
        busy = true
        // Read by the shell, not run as a program of its own: the copy in
        // the app may still carry the mark of a download.
        let cmd = "/bin/bash \(Self.shellWord(script)) 1>&2"
        Task { [weak self] in
            let err: String? = await Task.detached {
                AppStore.runAdmin(cmd,
                    prompt: loc("Ağı eski hâline getirmek için yönetici izni gerekiyor.", "AutoDPI needs administrator permission to put the network back."),
                    cancelled: loc("Yönetici izni iptal edildi; hiçbir şey değiştirilmedi.", "Administrator permission was cancelled; nothing was changed."),
                    failed: loc("Acil fren tamamlanamadı: ", "The emergency brake did not finish: "))
            }.value
            guard let self else { return }
            if let err {
                self.showActionError(err, seconds: 20)
            } else if wasInstalled {
                self.braked = true
            } else {
                self.showInfo(loc("Ağ ayarlarınız eski hâline döndü.", "Your network settings are back to what they were."), seconds: 12)
            }
            await self.refresh()
            self.busy = false
        }
    }

    /// Asks first, then removes the service under the administrator prompt:
    /// with the lists, the logs and this app kept for a later install, or
    /// with everything gone.
    func confirmUninstall() {
        guard !busy else { return }
        let a = NSAlert()
        a.alertStyle = .warning
        a.messageText = loc("AutoDPI kaldırılsın mı?", "Remove AutoDPI?")
        a.informativeText = loc("Servis durdurulur ve kaldırılır; ağ ayarlarınız eski hâline döner.\n\nÖğrenilen listeler, günlükler ve bu uygulama sonraki bir kurulum için saklanabilir ya da silinebilir.",
                                "The service is stopped and removed; your network settings go back to what they were.\n\nThe learned lists, the logs and this app can be kept for a later install, or deleted.")
        a.addButton(withTitle: loc("Kaldır, listeler kalsın", "Remove, Keep the Lists"))
        a.addButton(withTitle: loc("Kaldır ve her şeyi sil", "Remove and Delete Everything"))
        a.addButton(withTitle: loc("Vazgeç", "Cancel"))
        // Enter is Cancel here, as in the Windows window: removing is not
        // what a held Return key should do.
        a.buttons[0].keyEquivalent = ""
        a.buttons[2].keyEquivalent = "\r"
        NSApp.activate(ignoringOtherApps: true)
        switch a.runModal() {
        case .alertFirstButtonReturn: uninstallService(purge: false)
        case .alertSecondButtonReturn: uninstallService(purge: true)
        default: break
        }
    }

    private func uninstallService(purge: Bool) {
        guard !busy else { return }
        busy = true
        let args = purge ? ["uninstall", "--purge"] : ["uninstall"]
        // The installed program when it is there (it is what knows what it
        // installed); the carried one otherwise.
        let cmd: String
        if FileManager.default.isExecutableFile(atPath: Self.installedProgram) {
            cmd = "AUTODPI_LANG=\(L10n.turkish ? "tr" : "en") \(Self.shellWord(Self.installedProgram)) \(args.joined(separator: " ")) 1>&2"
        } else if let program = Self.bundledProgram {
            cmd = Self.carriedCommand(program, args)
        } else {
            busy = false
            showActionError(loc("Kaldırma programı bulunamadı.", "The program that removes AutoDPI was not found."), seconds: 20)
            return
        }
        Task { [weak self] in
            let err: String? = await Task.detached {
                AppStore.runAdmin(cmd,
                    prompt: loc("AutoDPI'ı kaldırmak için yönetici izni gerekiyor.", "AutoDPI needs administrator permission to remove itself."),
                    cancelled: loc("Yönetici izni iptal edildi; AutoDPI kaldırılmadı.", "Administrator permission was cancelled; AutoDPI was not removed."),
                    failed: loc("Kaldırılamadı: ", "Not removed: "))
            }.value
            guard let self else { return }
            if let err {
                self.showActionError(err, seconds: 20)
            } else if !purge {
                self.showInfo(loc("AutoDPI kaldırıldı; ağ ayarlarınız eski hâline döndü.", "AutoDPI was removed; your network settings are back to what they were."), seconds: 12)
            }
            if err == nil && purge {
                // Reached by a copy run from elsewhere (the disk image, say);
                // the installed one was closed by the removal. Its settings
                // and cache are this process's own until it ends.
                if let id = Bundle.main.bundleIdentifier {
                    UserDefaults.standard.removePersistentDomain(forName: id)
                    if let caches = FileManager.default.urls(for: .cachesDirectory, in: .userDomainMask).first {
                        try? FileManager.default.removeItem(at: caches.appendingPathComponent(id))
                    }
                }
                NSApp.terminate(nil) // the app went with everything else
                return
            }
            await self.refresh()
            self.busy = false
        }
    }

    /// What a check for updates said, shown right above its button.
    func showUpdateResult(_ msg: String, isError: Bool = false, keep: Bool = false) {
        updateResult = msg
        updateResultIsError = isError
        guard !keep else { return }
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: isError ? 12_000_000_000 : 8_000_000_000)
            if self?.updateResult == msg { self?.updateResult = nil }
        }
    }

    private func showInfo(_ msg: String, seconds: UInt64 = 5) {
        info = msg
        Task { [weak self] in
            try? await Task.sleep(nanoseconds: seconds * 1_000_000_000)
            if self?.info == msg { self?.info = nil }
        }
    }

    private func showActionError(_ msg: String, seconds: UInt64 = 5) {
        actionError = msg
        errorClear?.cancel()
        errorClear = Task { [weak self] in
            try? await Task.sleep(nanoseconds: seconds * 1_000_000_000)
            if !Task.isCancelled { self?.actionError = nil }
        }
    }
}

extension UserDefaults {
    /// For key-value observing of AppStore.colorIconKey.
    @objc dynamic var colorIcon: Bool { bool(forKey: AppStore.colorIconKey) }
    @objc dynamic var stateText: Bool { bool(forKey: AppStore.stateTextKey) }
}
