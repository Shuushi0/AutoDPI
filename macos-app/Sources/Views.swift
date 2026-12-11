import SwiftUI
import AppKit

enum PopTab: String, CaseIterable, Identifiable {
    case log, list, coffee
    var id: String { rawValue }
}

// MARK: - Formatting helpers

enum Fmt {
    static let clock: DateFormatter = {
        let f = DateFormatter()
        f.locale = L10n.locale
        f.dateFormat = "HH:mm:ss"
        return f
    }()

    static let relative: RelativeDateTimeFormatter = {
        let f = RelativeDateTimeFormatter()
        f.locale = L10n.locale
        f.unitsStyle = .short
        return f
    }()

    static func number(_ n: Int) -> String {
        n.formatted(.number.locale(L10n.locale))
    }

    static func sourceLabel(_ s: String) -> String {
        switch s {
        case "auto": return loc("Otomatik", "Automatic")
        case "manual": return loc("Elle", "Manual")
        default: return s.isEmpty ? "—" : s
        }
    }
}

struct KindStyle {
    var symbol: String
    var color: Color
    var label: String

    static func of(_ kind: String) -> KindStyle {
        switch kind {
        case "repaired": return .init(symbol: "arrow.triangle.2.circlepath.circle.fill", color: .green, label: loc("Onarıldı", "Repaired"))
        case "listed": return .init(symbol: "plus.circle.fill", color: .blue, label: loc("Listeye eklendi", "Listed"))
        case "removed": return .init(symbol: "minus.circle.fill", color: .orange, label: loc("Listeden çıkarıldı", "Removed"))
        case "capture": return .init(symbol: "dot.radiowaves.left.and.right", color: .teal, label: loc("Yakalama", "Capture"))
        case "dns": return .init(symbol: "network", color: .indigo, label: "DNS")
        case "engine": return .init(symbol: "gearshape.2.fill", color: .purple, label: loc("Motor", "Engine"))
        case "network": return .init(symbol: "wifi", color: .blue, label: loc("Ağ", "Network"))
        case "state": return .init(symbol: "bolt.horizontal.circle.fill", color: .orange, label: loc("Durum", "State"))
        case "pause": return .init(symbol: "pause.circle.fill", color: .gray, label: loc("Duraklatıldı", "Paused"))
        case "resume": return .init(symbol: "play.circle.fill", color: .green, label: loc("Sürdürüldü", "Resumed"))
        case "restart": return .init(symbol: "arrow.clockwise.circle.fill", color: .orange, label: loc("Yeniden başlatma", "Restart"))
        case "shutdown": return .init(symbol: "power.circle.fill", color: .red, label: loc("Kapatma", "Shutdown"))
        case "list-reset": return .init(symbol: "trash.circle.fill", color: .orange, label: loc("Liste sıfırlandı", "List reset"))
        case "update": return .init(symbol: "arrow.down.circle.fill", color: .blue, label: loc("Güncelleme", "Update"))
        default: return .init(symbol: "circle.fill", color: .gray, label: kind)
        }
    }
}

// MARK: - Root

@MainActor struct PopoverView: View {
    @ObservedObject var store: AppStore
    @ObservedObject var settings: SettingsLauncher
    // @State is a macro in the current SDK and the macro plugin (SwiftUIMacros)
    // only ships with Xcode, so the property wrapper is spelled out by hand.
    private let tabState: State<PopTab>
    /// The tab to go back to when the coffee pane closes.
    private let lastTabState = State(initialValue: PopTab.log)
    private let queryState = State(initialValue: "")
    private var tab: PopTab {
        get { tabState.wrappedValue }
        nonmutating set { tabState.wrappedValue = newValue }
    }

    init(store: AppStore, settings: SettingsLauncher? = nil, initialTab: PopTab = .log) {
        self.store = store
        self.settings = settings ?? .shared
        tabState = State(initialValue: initialTab)
    }

    var body: some View {
        VStack(spacing: 12) {
            HeaderView(store: store)

            if let u = store.status?.update, let n = u.notice {
                UpdateBanner(store: store, info: u, notice: n)
            }

            if let p = store.localProxy { ProxyCard(store: store, proxy: p) }

            if let err = store.connectionError, err.isUnreachable {
                if store.dnsLeftBehind { DNSLeftCard(store: store) }
                UnreachableCard(store: store, error: err)
            } else {
                if store.serviceIsOlder { ServiceUpdateCard(store: store) }
                if let end = store.trialEnd { TrialCard(store: store, end: end) }
                NetworkCard(status: store.status)
                StatsRow(status: store.status)
                // The coffee pane (the footer's cup) shows where the tabs'
                // panes do, with neither tab picked.
                Picker("", selection: Binding<PopTab?>(
                    get: { tab == .coffee ? nil : tab },
                    set: { if let t = $0 { tab = t } })) {
                    Text(loc("Son olaylar", "Recent events")).tag(PopTab?.some(.log))
                    Text(loc("Öğrenilen liste", "Learned list")).tag(PopTab?.some(.list))
                }
                .pickerStyle(.segmented)
                .labelsHidden()

                Group {
                    switch tab {
                    case .log: LogList(entries: store.log)
                    case .list: LearnedList(list: store.currentList, query: queryState.projectedValue)
                    case .coffee: CoffeePane()
                    }
                }
                .frame(height: 214)
            }

            if let msg = store.actionError ?? settings.lastError {
                Label(msg, systemImage: "exclamationmark.triangle.fill")
                    .font(.system(size: 11))
                    .foregroundStyle(.orange)
                    .frame(maxWidth: .infinity, alignment: .leading)
            } else if let msg = store.info {
                Label(msg, systemImage: "info.circle")
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            FooterView(store: store, settings: settings, coffeeOn: tab == .coffee) {
                if tab == .coffee {
                    tab = lastTabState.wrappedValue
                } else {
                    lastTabState.wrappedValue = tab
                    tab = .coffee
                }
            }
        }
        .padding(14)
        .frame(width: 372)
        .background(WindowVisibilityObserver { store.setPopoverVisible($0) })
        .onAppear { Task { await store.refresh() } }
    }
}

/// Reports whether the window this view lives in is on screen. The menu bar popover is
/// one window that is shown and hidden, and SwiftUI's own appear/disappear callbacks
/// are not reliable for it, so the window's occlusion and key state are watched.
struct WindowVisibilityObserver: NSViewRepresentable {
    var onChange: (Bool) -> Void

    func makeNSView(context: Context) -> ObserverView {
        let v = ObserverView()
        v.onChange = onChange
        return v
    }

    func updateNSView(_ v: ObserverView, context: Context) { v.onChange = onChange }

    final class ObserverView: NSView {
        var onChange: ((Bool) -> Void)?
        private var tokens: [NSObjectProtocol] = []
        private var last: Bool?

        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            tokens.forEach { NotificationCenter.default.removeObserver($0) }
            tokens = []
            guard let w = window else { report(false); return }
            let names: [Notification.Name] = [
                NSWindow.didChangeOcclusionStateNotification, NSWindow.didBecomeKeyNotification,
                NSWindow.didResignKeyNotification, NSWindow.willCloseNotification,
                NSWindow.didMiniaturizeNotification,
            ]
            for n in names {
                tokens.append(NotificationCenter.default.addObserver(forName: n, object: w, queue: .main) { [weak self] _ in
                    // After the window has settled into its new state.
                    DispatchQueue.main.async { self?.evaluate() }
                })
            }
            evaluate()
        }

        private func evaluate() {
            guard let w = window else { report(false); return }
            report(w.isVisible && (w.occlusionState.contains(.visible) || w.isKeyWindow))
        }

        private func report(_ visible: Bool) {
            guard visible != last else { return }
            last = visible
            onChange?(visible)
        }

        deinit { tokens.forEach { NotificationCenter.default.removeObserver($0) } }
    }
}

// MARK: - Header

struct StateBadge: View {
    var state: AppState
    var size: CGFloat = 42

    var body: some View {
        ZStack {
            Circle()
                .fill(LinearGradient(colors: [state.color.opacity(0.95), state.color.opacity(0.70)],
                                     startPoint: .top, endPoint: .bottom))
            Image(systemName: state.symbol)
                .font(.system(size: size * 0.46, weight: .semibold))
                .foregroundStyle(.white)
        }
        .frame(width: size, height: size)
        .shadow(color: state.color.opacity(0.35), radius: 6, y: 2)
    }
}

struct HeaderView: View {
    @ObservedObject var store: AppStore

    var body: some View {
        HStack(spacing: 12) {
            StateBadge(state: store.state)
            VStack(alignment: .leading, spacing: 2) {
                Text("AutoDPI")
                    .font(.system(size: 15, weight: .semibold))
                HStack(spacing: 5) {
                    Circle().fill(store.state.color).frame(width: 7, height: 7)
                    Text(store.stateTitle)
                        .font(.system(size: 12, weight: .medium))
                        .foregroundStyle(store.state.color)
                }
                if let d = store.status?.detail, !d.isEmpty {
                    Text(d)
                        .font(.system(size: 11))
                        .foregroundStyle(.secondary)
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .help(d) // the whole text: two lines cut a long reason short
                }
            }
            Spacer(minLength: 8)
            if store.status != nil {
                PauseButton(store: store)
            }
        }
    }
}

struct PauseButton: View {
    @ObservedObject var store: AppStore

    var body: some View {
        let paused = store.isPaused
        Button {
            store.togglePause()
        } label: {
            HStack(spacing: 5) {
                if store.busy {
                    ProgressView().controlSize(.small).scaleEffect(0.7)
                } else {
                    Image(systemName: paused ? "play.fill" : "pause.fill")
                        .font(.system(size: 10, weight: .bold))
                }
                Text(paused ? loc("Sürdür", "Resume") : loc("Duraklat", "Pause"))
                    .font(.system(size: 12, weight: .semibold))
            }
            .padding(.horizontal, 12)
            .padding(.vertical, 6)
            .foregroundStyle(paused ? Color.white : Color.primary)
            .background(
                Capsule().fill(paused ? AppState.active.color : Color.primary.opacity(0.09))
            )
        }
        .buttonStyle(.plain)
        .disabled(store.busy)
        .help(paused ? loc("Sürdür", "Resume") : loc("Duraklat: tüm trafik serbest bırakılır (servis açık kalır)", "Pause: all traffic is let go (the service stays on)"))
    }
}

// MARK: - Cards

struct Card<Content: View>: View {
    @ViewBuilder var content: Content
    var body: some View {
        content
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(RoundedRectangle(cornerRadius: 12, style: .continuous).fill(Color.primary.opacity(0.055)))
            .overlay(RoundedRectangle(cornerRadius: 12, style: .continuous).strokeBorder(Color.primary.opacity(0.06)))
    }
}

struct NetworkCard: View {
    var status: DaemonStatus?

    var body: some View {
        Card {
            let n = status?.network
            HStack(alignment: .top, spacing: 10) {
                Image(systemName: (n?.online ?? false) ? "wifi" : "wifi.slash")
                    .font(.system(size: 14, weight: .semibold))
                    .foregroundStyle((n?.online ?? false) ? Color.accentColor : .secondary)
                    .frame(width: 20)
                VStack(alignment: .leading, spacing: 3) {
                    Text(loc("Şu anki ağ", "Current network"))
                        .font(.system(size: 10, weight: .semibold))
                        .foregroundStyle(.secondary)
                        .textCase(.uppercase)
                        .environment(\.locale, L10n.locale) // Turkish İ on a Mac in another language
                    Text(networkTitle(n))
                        .font(.system(size: 12.5, weight: .medium))
                        .lineLimit(2)
                        .fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                    let meta = networkMeta(n)
                    if !meta.isEmpty {
                        Text(meta)
                            .font(.system(size: 11))
                            .foregroundStyle(.secondary)
                    }
                }
            }
        }
    }

    private func networkTitle(_ n: NetInfo?) -> String {
        guard let n else { return "—" }
        if n.label.isEmpty { return n.online ? loc("Henüz belirlenmedi", "Not identified yet") : loc("Bağlantı yok", "No connection") }
        return n.label
    }

    private func networkMeta(_ n: NetInfo?) -> String {
        guard let n else { return "" }
        var parts: [String] = []
        if !n.iface.isEmpty { parts.append(n.iface) }
        if !n.gateway.isEmpty { parts.append(loc("ağ geçidi \(n.gateway)", "gateway \(n.gateway)")) }
        if n.provisional { parts.append(loc("AS aranıyor", "looking up the AS")) }
        return parts.joined(separator: " · ")
    }
}

struct StatTile: View {
    var value: String
    var label: String
    var tint: Color = .primary

    var body: some View {
        VStack(spacing: 2) {
            Text(value)
                .font(.system(size: 17, weight: .semibold, design: .rounded))
                .monospacedDigit()
                .foregroundStyle(tint)
                .lineLimit(1)
                .minimumScaleFactor(0.7)
            Text(label)
                .font(.system(size: 10))
                .foregroundStyle(.secondary)
                .lineLimit(1)
        }
        .frame(maxWidth: .infinity)
        .padding(.vertical, 9)
        .background(RoundedRectangle(cornerRadius: 10, style: .continuous).fill(Color.primary.opacity(0.055)))
        .overlay(RoundedRectangle(cornerRadius: 10, style: .continuous).strokeBorder(Color.primary.opacity(0.06)))
    }
}

struct StatsRow: View {
    var status: DaemonStatus?

    var body: some View {
        VStack(spacing: 6) {
            HStack(spacing: 6) {
                StatTile(value: Fmt.number(status?.entries ?? 0), label: loc("Liste", "List"))
                StatTile(value: Fmt.number(status?.observer.direct ?? 0), label: loc("Direkt", "Direct"), tint: AppState.active.color)
                StatTile(value: Fmt.number(status?.observer.fallback ?? 0), label: loc("Yedek motor", "Fallback engine"), tint: AppState.starting.color)
            }
            if let s = status {
                HStack(spacing: 4) {
                    Text(verbatim: loc("Motorlar: \(s.engines.joined(separator: " › "))", "Engines: \(s.engines.joined(separator: " › "))"))
                    Spacer()
                    Text(verbatim: loc("\(Fmt.number(s.open)) açık alan adı", "\(Fmt.number(s.open)) open names"))
                }
                .font(.system(size: 10.5))
                .foregroundStyle(.secondary)
                .padding(.horizontal, 2)
            }
        }
    }
}

/// The system proxy points at this Mac: in red when nothing answers there
/// (no site opens), else as a note (another tool carries the browsers'
/// traffic). Windows shows GoodbyeDPI and zapret in its place.
struct ProxyCard: View {
    @ObservedObject var store: AppStore
    var proxy: LocalProxy

    var body: some View {
        Card {
            VStack(alignment: .leading, spacing: 8) {
                // Short, and its height settled: a title that just about fit
                // on one line made the panel's size and its layout chase each
                // other until the app crashed.
                Label(proxy.alive ? loc("Sistem proxy'si açık", "The system proxy is on") : loc("Eski proxy ayarı kalmış", "A proxy setting was left behind"),
                      systemImage: "exclamationmark.triangle.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(proxy.alive ? Color.orange : Color.red)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(proxy.alive
                     ? loc("Tarayıcılar \(proxy.host):\(proxy.port) adresindeki bir programdan geçiyor (SpoofDPI gibi). AutoDPI ile birlikte gerekmez; ikisi aynı işi yapar.",
                           "Browsers go through a program at \(proxy.host):\(proxy.port) (SpoofDPI, for one). With AutoDPI it is not needed: both do the same job.")
                     : loc("Ayarlar, \(proxy.host):\(proxy.port) adresinde artık çalışmayan bir programı gösteriyor. Bu yüzden siteler AutoDPI olsa da olmasa da açılmaz.",
                           "The settings point at \(proxy.host):\(proxy.port), where no program runs any more. Because of that no site opens, with AutoDPI or without it."))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Button {
                    store.clearLocalProxy()
                } label: {
                    // Text only: with an SF Symbol in this label the panel's
                    // layout never settled and the app crashed on opening
                    // (seen on macOS 27 with "xmark.circle.fill").
                    Text(loc("Proxy ayarını kapat", "Turn the Proxy Setting Off"))
                        .font(.system(size: 12, weight: .semibold))
                        .padding(.horizontal, 12).padding(.vertical, 7)
                        .frame(maxWidth: .infinity)
                        .foregroundStyle(.white)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(proxy.alive ? Color.orange : Color.red))
                }
                .buttonStyle(.plain)
                .disabled(store.busy)
                .help(loc("Proxy'yi 127.0.0.1'e yönlendiren ayarı her ağda kapatır (yönetici parolası sorulur)", "Turns off the setting that sends traffic to 127.0.0.1, on every network (asks for the administrator password)"))
            }
        }
    }
}

/// A trial the Mac was shut down in the middle of left the DNS setting
/// changed (AppStore.dnsLeftBehind).
struct DNSLeftCard: View {
    @ObservedObject var store: AppStore

    var body: some View {
        Card {
            VStack(alignment: .leading, spacing: 8) {
                Label(loc("DNS ayarınız değişik kaldı", "Your DNS setting was left changed"), systemImage: "exclamationmark.triangle.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Color.orange)
                    .fixedSize(horizontal: false, vertical: true)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Text(loc("Deneme yarıda kesildiği için Mac'iniz hâlâ 1.1.1.1 DNS sunucusunu kullanıyor. Eski ayarınıza dönmek için düğmeye basın; yönetici parolanız sorulur.",
                         "The trial was cut short, so your Mac still uses the DNS server 1.1.1.1. Press the button to go back to your own setting; your administrator password is asked."))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Button {
                    store.runBrake()
                } label: {
                    // Text only, as in ProxyCard.
                    Text(loc("DNS ayarımı geri yükle", "Put My DNS Setting Back"))
                        .font(.system(size: 12, weight: .semibold))
                        .padding(.horizontal, 12).padding(.vertical, 7)
                        .frame(maxWidth: .infinity)
                        .foregroundStyle(.white)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.orange))
                }
                .buttonStyle(.plain)
                .disabled(store.busy)
            }
        }
    }
}

/// The five-minute trial: the time left, ticking.
struct TrialCard: View {
    @ObservedObject var store: AppStore
    var end: Date

    var body: some View {
        Card {
            VStack(alignment: .leading, spacing: 6) {
                HStack {
                    Text(loc("5 dakikalık deneme", "Five-minute trial"))
                        .font(.system(size: 12.5, weight: .semibold))
                    Spacer()
                    TimelineView(.periodic(from: .now, by: 1)) { ctx in
                        let left = max(0, Int(end.timeIntervalSince(ctx.date).rounded()))
                        Text(verbatim: loc("\(left / 60) dk \(String(format: "%02d", left % 60)) sn kaldı", "\(left / 60):\(String(format: "%02d", left % 60)) left"))
                            .font(.system(size: 12.5, weight: .semibold).monospacedDigit())
                            .foregroundStyle(Color.accentColor)
                    }
                }
                Text(loc("Süre dolunca AutoDPI kendiliğinden kapanır ve ağ ayarlarınız eski hâline döner. Sürekli kullanmak için Şimdi kur'a basın.",
                         "When the time is up AutoDPI stops by itself and your network settings go back to what they were. To keep it, press Install Now."))
                    .font(.system(size: 11))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                HStack(spacing: 8) {
                    Button {
                        store.stopTrial(thenInstall: true)
                    } label: {
                        Text(loc("Şimdi kur", "Install Now"))
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 6)
                            .frame(maxWidth: .infinity)
                            .foregroundStyle(.white)
                            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Color.accentColor))
                    }
                    .buttonStyle(.plain)
                    .help(loc("Denemeyi bitirir ve kurar (yönetici parolası sorulur)", "Ends the trial and installs (asks for your administrator password)"))
                    Button {
                        store.stopTrial()
                    } label: {
                        Text(loc("Denemeyi durdur", "Stop the Trial"))
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 6)
                            .frame(maxWidth: .infinity)
                            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Color.primary.opacity(0.08)))
                    }
                    .buttonStyle(.plain)
                    .help(loc("Denemeyi şimdi bitirir; ağ ayarlarınız eski hâline döner", "Ends the trial now; your network settings go back to what they were"))
                }
                .disabled(store.busy)
                .opacity(store.busy ? 0.5 : 1)
            }
        }
    }
}

/// The service that is installed is older than this app (a newer AutoDPI was
/// put into Applications by hand, over the old one or beside it): the app
/// carries the newer service program and offers to put it in.
struct ServiceUpdateCard: View {
    @ObservedObject var store: AppStore

    var body: some View {
        Card {
            VStack(alignment: .leading, spacing: 8) {
                Label(loc("Servis eski sürümde", "The service is an older version"), systemImage: "arrow.up.circle.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(Color.accentColor)
                Text(loc("Çalışan servis \(store.status?.version ?? "?"), bu uygulama \(AppVersion.mine). Servisi güncelle'ye basın; yönetici parolanız sorulur, servis birkaç saniyeliğine yeniden başlar.",
                         "The running service is \(store.status?.version ?? "?"), this app is \(AppVersion.mine). Press Update the Service; your administrator password is asked and the service restarts for a few seconds."))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                Button {
                    store.installService()
                } label: {
                    Label(store.busy ? loc("Güncelleniyor…", "Updating…") : loc("Servisi güncelle", "Update the Service"), systemImage: "arrow.up.circle.fill")
                        .font(.system(size: 12, weight: .semibold))
                        .padding(.horizontal, 12).padding(.vertical, 7)
                        .frame(maxWidth: .infinity)
                        .foregroundStyle(.white)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.accentColor))
                }
                .buttonStyle(.plain)
                .disabled(store.busy)
            }
        }
    }
}

struct UnreachableCard: View {
    @ObservedObject var store: AppStore
    var error: DaemonError

    /// Installed and stopped: said in words, not with the path of a socket.
    private var stopped: Bool {
        if case .notRunning = error { return store.serviceInstalled }
        return false
    }

    /// The service is not there at all (as against installed and stopped).
    private var notInstalled: Bool {
        if case .notRunning = error { return !store.serviceInstalled }
        return false
    }

    var body: some View {
        Card {
            VStack(alignment: .leading, spacing: 8) {
                // Not installed is no error to explain with a socket path: it
                // is where everyone starts.
                // The service works, only not for this account to see: no warning.
                Label(notInstalled ? (store.trialOver ? loc("Deneme bitti", "The trial is over") : loc("AutoDPI henüz kurulmadı", "AutoDPI is not installed yet"))
                      : store.braked ? loc("Acil fren uygulandı", "The emergency brake was applied") : error.message,
                      systemImage: notInstalled ? "arrow.down.circle.fill" : store.isDenied ? "info.circle.fill" : "exclamationmark.triangle.fill")
                    .font(.system(size: 13, weight: .semibold))
                    .foregroundStyle(notInstalled || store.isDenied ? Color.accentColor : Color.orange)
                Text(notInstalled
                     ? (store.trialStarting != nil
                        ? loc("Deneme başlatılıyor…", "Starting the trial…")
                        : store.trialOver
                        ? loc("AutoDPI kapandı ve ağ ayarlarınız eski hâline döndü. Sürekli kullanmak için Kur'a basın; yönetici parolanız bir kez sorulur.", "AutoDPI has stopped and your network settings are back to what they were. To keep it, press Install; your administrator password is asked once.")
                        : store.canInstall
                        ? loc("Kur'a basın; yönetici parolanız bir kez sorulur. Servis her açılışta kendiliğinden başlar. Parola penceresinde Apple'ın betiği doğrulayamadığı yazabilir: AutoDPI Apple imzalı olmadığı için bu beklenir.", "Press Install; your administrator password is asked once. The service then starts by itself at every boot. The password window may say Apple could not verify the script: that is expected, as AutoDPI is not signed by Apple.")
                        : loc("Bu kopyada kurulum programı yok. AutoDPI'ı yeniden indirip oradaki uygulamayı açın.", "This copy does not carry the installer. Download AutoDPI again and open the app from there."))
                     : store.braked
                     ? loc("AutoDPI durduruldu ve ağ ayarlarınız (DNS) eski hâline getirildi. Yeniden açmak için Servisi başlat'a basın.", "AutoDPI was stopped and your network settings (DNS) were put back. Press Start the service to switch it back on.")
                     : (stopped
                        ? loc("Servis kurulu ama şu an kapalı. Başlatınca engelli siteler yeniden açılır.", "The service is installed but stopped. Blocked sites open again once it is started.")
                        : error.detail))
                    .font(.system(size: 11.5))
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                if case .notRunning = error, store.serviceInstalled {
                    Button {
                        store.startService()
                    } label: {
                        Label(loc("Servisi başlat", "Start the service"), systemImage: "play.fill")
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .frame(maxWidth: .infinity)
                            .foregroundStyle(.white)
                            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.green))
                    }
                    .buttonStyle(.plain)
                    .disabled(store.busy)
                    .help(loc("Sistem servisini başlatır (yönetici parolası sorulur)", "Starts the system service (asks for the administrator password)"))
                } else if notInstalled, store.canInstall {
                    Button {
                        store.installService()
                    } label: {
                        Label(store.busyWith == "install" ? loc("Kuruluyor…", "Installing…") : loc("Kur", "Install"), systemImage: "arrow.down.circle.fill")
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .frame(maxWidth: .infinity)
                            .foregroundStyle(.white)
                            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.accentColor))
                    }
                    .buttonStyle(.plain)
                    .disabled(store.busy)
                    .help(loc("Servisi kurar (yönetici parolası sorulur)", "Installs the service (asks for the administrator password)"))
                    Button {
                        store.startTrial()
                    } label: {
                        Label(store.busyWith == "trial" ? loc("Başlatılıyor…", "Starting…") : loc("5 dakika dene", "Try for 5 Minutes"), systemImage: "timer")
                            .font(.system(size: 12, weight: .semibold))
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .frame(maxWidth: .infinity)
                            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.primary.opacity(0.08)))
                    }
                    .buttonStyle(.plain)
                    .disabled(store.busy)
                    .help(loc("Kurmadan beş dakika çalıştırır; süre dolunca kendiliğinden kapanır ve her şeyi eski hâline getirir (yönetici parolası sorulur)", "Runs for five minutes without installing; then stops by itself and puts everything back (asks for the administrator password)"))
                }
                if !notInstalled {
                    Text(loc("Durum 5 saniyede bir yeniden denetlenir.", "The state is checked again every 5 seconds."))
                        .font(.system(size: 10.5))
                        .foregroundStyle(.tertiary)
                }
            }
        }
    }
}

// MARK: - Lists

struct LogList: View {
    var entries: [JournalEntry]

    var body: some View {
        if entries.isEmpty {
            EmptyHint(symbol: "text.alignleft", text: loc("Henüz olay yok", "No events yet"))
        } else {
            ScrollView {
                LazyVStack(spacing: 0) {
                    ForEach(Array(entries.enumerated()), id: \.element.id) { i, e in
                        LogRow(entry: e)
                        if i < entries.count - 1 { Divider().opacity(0.5) }
                    }
                }
            }
        }
    }
}

struct LogRow: View {
    var entry: JournalEntry

    /// A state event names the state ("active"): in words, as the tray
    /// window on Windows shows it (common.js subjectOf).
    private var subject: String {
        if entry.kind == "state", entry.subject != "" {
            let st = AppState(daemonState: entry.subject)
            if st.rawValue == entry.subject { return st.title }
        }
        return entry.subject.isEmpty ? KindStyle.of(entry.kind).label : entry.subject
    }

    var body: some View {
        let k = KindStyle.of(entry.kind)
        HStack(alignment: .top, spacing: 9) {
            Image(systemName: k.symbol)
                .font(.system(size: 13))
                .foregroundStyle(k.color)
                .frame(width: 18, height: 18)
            VStack(alignment: .leading, spacing: 1) {
                Text(subject)
                    .font(.system(size: 12, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                (Text(k.label).foregroundColor(k.color) + Text(entry.detail.isEmpty ? "" : "  \(entry.detail)").foregroundColor(.secondary))
                    .font(.system(size: 10.5))
                    .lineLimit(2)
                    .fixedSize(horizontal: false, vertical: true)
            }
            Spacer(minLength: 4)
            Text(Fmt.clock.string(from: entry.time))
                .font(.system(size: 10.5, design: .monospaced))
                .foregroundStyle(.tertiary)
        }
        .padding(.vertical, 6)
        .padding(.horizontal, 2)
        .contentShape(Rectangle())
        .help("\(k.label) · \(subject)\n\(entry.detail)")
    }
}

struct LearnedList: View {
    var list: NetworkList?
    @Binding var query: String

    private var filtered: [ListEntry] {
        guard let l = list else { return [] }
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        let es = q.isEmpty ? l.entries : l.entries.filter { $0.domain.lowercased().contains(q) }
        return es.sorted { ($0.added ?? .distantPast) > ($1.added ?? .distantPast) }
    }

    var body: some View {
        VStack(spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "magnifyingglass").font(.system(size: 11)).foregroundStyle(.secondary)
                TextField(loc("Alan adı ara", "Search domains"), text: $query)
                    .textFieldStyle(.plain)
                    .font(.system(size: 12))
                if !query.isEmpty {
                    Button { query = "" } label: {
                        Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
                    }.buttonStyle(.plain)
                }
                Text(verbatim: "\(filtered.count)")
                    .font(.system(size: 10.5, design: .rounded)).monospacedDigit()
                    .foregroundStyle(.secondary)
            }
            .padding(.horizontal, 9).padding(.vertical, 6)
            .background(RoundedRectangle(cornerRadius: 8, style: .continuous).fill(Color.primary.opacity(0.06)))

            if list == nil || (list?.entries.isEmpty ?? true) {
                EmptyHint(symbol: "list.bullet", text: loc("Bu ağ için öğrenilmiş alan adı yok", "No domain learned for this network"))
            } else if filtered.isEmpty {
                EmptyHint(symbol: "magnifyingglass", text: loc("Eşleşme yok", "No match"))
            } else {
                ScrollView {
                    LazyVStack(spacing: 0) {
                        ForEach(Array(filtered.enumerated()), id: \.element.id) { i, e in
                            EntryRow(entry: e)
                            if i < filtered.count - 1 { Divider().opacity(0.5) }
                        }
                    }
                }
            }
        }
    }
}

struct EntryRow: View {
    var entry: ListEntry

    var body: some View {
        HStack(spacing: 9) {
            Image(systemName: entry.source == "manual" ? "person.crop.circle.fill" : "checkmark.seal.fill")
                .font(.system(size: 12))
                .foregroundStyle(entry.source == "manual" ? Color.secondary : AppState.active.color)
                .frame(width: 18)
            VStack(alignment: .leading, spacing: 1) {
                Text(entry.domain)
                    .font(.system(size: 12, weight: .medium))
                    .lineLimit(1)
                    .truncationMode(.middle)
                Text(subtitle)
                    .font(.system(size: 10.5))
                    .foregroundStyle(.secondary)
            }
            Spacer(minLength: 4)
            Text(entry.engine.isEmpty ? loc("ilk motor", "first engine") : entry.engine)
                .font(.system(size: 10, weight: .medium, design: .monospaced))
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(Capsule().fill(Color.primary.opacity(0.08)))
        }
        .padding(.vertical, 5)
        .padding(.horizontal, 2)
        .help(helpText)
    }

    private var subtitle: String {
        var s = Fmt.sourceLabel(entry.source)
        if let a = entry.added {
            s += " · " + (Date().timeIntervalSince(a) < 60 ? loc("az önce", "just now") : Fmt.relative.localizedString(for: a, relativeTo: Date()))
        }
        return s
    }

    private var helpText: String {
        var s = entry.domain
        if !entry.host.isEmpty && entry.host != entry.domain { s += loc("\nSınanan: \(entry.host)", "\nProbe: \(entry.host)") }
        if let c = entry.checked { s += loc("\nSon kontrol: \(c.formatted(date: .abbreviated, time: .shortened))", "\nLast check: \(c.formatted(date: .abbreviated, time: .shortened))") }
        return s
    }
}

struct EmptyHint: View {
    var symbol: String
    var text: String
    var body: some View {
        VStack(spacing: 6) {
            Image(systemName: symbol).font(.system(size: 20)).foregroundStyle(.tertiary)
            Text(text).font(.system(size: 11.5)).foregroundStyle(.secondary)
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }
}

// MARK: - Footer

struct FooterView: View {
    @ObservedObject var store: AppStore
    @ObservedObject var settings: SettingsLauncher
    var coffeeOn = false
    var toggleCoffee: () -> Void = {}

    var body: some View {
        HStack(spacing: 8) {
            Button {
                settings.open()
            } label: {
                Label(loc("Ayarları Aç", "Open Settings"), systemImage: "slider.horizontal.3")
                    .font(.system(size: 12, weight: .semibold))
                    .padding(.horizontal, 12).padding(.vertical, 7)
                    .frame(maxWidth: .infinity)
                    .foregroundStyle(.white)
                    .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.accentColor))
            }
            .buttonStyle(.plain)
            // The settings page is the service's: before an install there
            // is nothing for it to show, and the button stood there as large
            // as Install.
            .disabled(!store.serviceInstalled && store.status == nil)
            .opacity(store.serviceInstalled || store.status != nil ? 1 : 0.35)
            .help(store.serviceInstalled || store.status != nil
                  ? loc("Ayrıntılı ayarlar tarayıcıda açılır", "Detailed settings open in the browser")
                  : loc("Önce AutoDPI'ı kurun", "Install AutoDPI first"))

            // Its pane is drawn only while the service answers.
            if store.connectionError?.isUnreachable != true {
                Button(action: toggleCoffee) {
                    Image(systemName: "cup.and.saucer.fill")
                        .font(.system(size: 12, weight: .semibold))
                        .foregroundStyle(Color.pink)
                        .frame(width: 34, height: 30)
                        .background(RoundedRectangle(cornerRadius: 9, style: .continuous)
                            .fill(coffeeOn ? Color.pink.opacity(0.16) : Color.primary.opacity(0.08)))
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .help(loc("Kahve ısmarla: GitHub Sponsors ve kripto", "Buy me a coffee: GitHub Sponsors and crypto"))
                .accessibilityLabel(loc("Kahve ısmarla", "Buy me a coffee"))
            }

            Menu {
                // With no service answering (not installed, after a trial,
                // after Remove, stopped) there is nothing to shut down, but
                // the app must still be able to go: it is then a plain Quit.
                Button(store.status == nil ? loc("AutoDPI'dan çık", "Quit AutoDPI") : loc("Servisi kapat ve çık", "Shut Down the Service and Quit")) { store.shutdownServiceAndQuit() }
                    .disabled(store.busy)
                Button(loc("Simgeyi gizle, arka planda çalışsın…", "Hide the Icon, Keep Running…")) { store.confirmHide() }
                    .disabled(!store.serviceInstalled)
                Divider()
                Button(loc("Destek raporu oluştur", "Create a Support Report")) { store.writeReport() }
                    .disabled(!store.serviceInstalled || store.busy)
                Button(loc("Acil fren: ağı eski hâline getir…", "Emergency Brake: Put the Network Back…")) { store.confirmBrake() }
                    .disabled(!store.canBrake || store.busy)
                Button(loc("AutoDPI'ı kaldır…", "Remove AutoDPI…")) { store.confirmUninstall() }
                    .disabled(!store.serviceInstalled || store.busy)
            } label: {
                Image(systemName: "power")
                    .font(.system(size: 12, weight: .semibold))
            }
            .menuStyle(.borderlessButton)
            .menuIndicator(.hidden)
            .frame(width: 34, height: 30)
            .background(RoundedRectangle(cornerRadius: 9, style: .continuous).fill(Color.primary.opacity(0.08)))
            .help(loc("Servisi kapat, simgeyi gizle, destek raporu, acil fren ya da AutoDPI'ı kaldır", "Shut the service down, hide the icon, support report, emergency brake or remove AutoDPI"))
        }
        if let s = store.status {
            VStack(spacing: 4) {
                // The answer goes right above the button that asked.
                if let result = store.updateResult {
                    Text(verbatim: result)
                        .font(.system(size: 11, weight: .medium))
                        .foregroundStyle(store.updateResultIsError ? AnyShapeStyle(Color.orange) : AnyShapeStyle(.secondary))
                        .multilineTextAlignment(.center)
                        .fixedSize(horizontal: false, vertical: true)
                }
                HStack(spacing: 6) {
                    Text(verbatim: loc("autodpi \(s.version) · pid \(s.pid) · çalışma süresi \(s.uptime)", "autodpi \(s.version) · pid \(s.pid) · up \(s.uptime)"))
                        .foregroundStyle(.tertiary)
                        .lineLimit(1)
                    if s.update != nil {
                        Button(loc("Güncellemeleri denetle", "Check for updates")) { store.updateAction("check") }
                            .buttonStyle(.plain)
                            .fontWeight(.semibold)
                            .foregroundStyle(Color.accentColor)
                            .disabled(store.busy)
                    }
                }
                .font(.system(size: 10))
            }
            .frame(maxWidth: .infinity)
        }
    }
}
