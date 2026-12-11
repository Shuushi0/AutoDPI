import SwiftUI
import AppKit

/// What AutoDPI shows when a person opens it: the shield's own panel, or
/// what looks just like it.
///
/// AutoDPI lives in the menu bar and has no Dock icon. Opened for the first
/// time it showed nothing at all: a gray shield appeared next to the clock,
/// which a new user does not look at and may not know to be where apps go.
/// So the same view is drawn as the panel the shield opens, under the
/// shield, so the user sees the place AutoDPI will be from now on and no
/// window of a kind they will never meet again. The real panel cannot be
/// opened from code (SwiftUI's MenuBarExtra has no way to), and the shield
/// is not always on screen (a full menu bar on a notched screen, a menu bar
/// tidying app): under the clock then, where it would be.
///
/// Like the real panel it closes when the user clicks elsewhere or presses
/// Esc; never while an install or a removal is under way, when the password
/// prompt takes the focus. Before the service is installed it also stays for
/// its first five seconds whatever is clicked: that is the first time a new
/// user sees it, often right after System Settings or Finder, and a stray
/// click must not take the Install button away.
///
/// Not at login: there the app is started for the shield alone.
@MainActor final class MainWindow: NSObject, NSWindowDelegate {
    static let shared = MainWindow()
    nonisolated static let showRequest = Notification.Name("com.autodpi.menubar.show")

    /// How long the panel stays whatever the user clicks, before the
    /// service is installed.
    static let pinned: TimeInterval = 5

    private var window: NSWindow?
    /// The hosted content, measured whenever it may have changed size.
    private var content: NSHostingController<AnyView>?
    private var resizeQueued = false
    private var pinnedUntil = Date.distantPast
    /// Where the panel hangs from: its top center.
    private var anchor = NSPoint.zero

    /// Called once at start: shows the panel unless this is the start at
    /// login, and from then on whenever another copy asks for it.
    func arm(arguments: [String]) {
        DistributedNotificationCenter.default().addObserver(forName: Self.showRequest, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated {
                AppStore.shared.openedByHand()
                MainWindow.shared.show()
            }
        }
        guard !Self.startedAtLogin(arguments: arguments), !arguments.contains("--problem") else { return }
        // After the app has finished starting: there is no NSApp to show a
        // window in before that.
        DispatchQueue.main.async { MainActor.assumeIsolated { MainWindow.shared.show() } }
    }

    /// The login entry starts the app with --login. An entry written by an
    /// earlier version does not: there, a start within two minutes of the
    /// Dock's (which starts with the session) is the one at login.
    static func startedAtLogin(arguments: [String]) -> Bool {
        if arguments.contains("--login") { return true }
        if arguments.contains("--window") { return false }
        if let dock = NSRunningApplication.runningApplications(withBundleIdentifier: "com.apple.dock").first?.launchDate {
            return Date().timeIntervalSince(dock) < 120
        }
        return false
    }

    /// What the panel shows: the view the shield opens, and nothing else.
    static func content(store: AppStore) -> some View {
        PopoverView(store: store, settings: SettingsLauncher.shared)
            .background(PanelBackground())
            .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
            .fixedSize() // its own size, whatever the window has at the moment
            .onGeometryChange(for: CGSize.self, of: { $0.size }) { _ in
                MainActor.assumeIsolated { MainWindow.shared.contentMayHaveResized() }
            }
    }

    func show() {
        if window == nil {
            let host = NSHostingController(rootView: AnyView(Self.content(store: AppStore.shared)))
            // The window is sized here, after SwiftUI's layout pass, never by
            // SwiftUI itself: a hosting view resizing its own window from
            // inside that pass looped until the stack ran out on some Macs
            // (issue #4). Without sizing options it still did so for as long
            // as it was the window's content view; inside a plain view it
            // has no window to resize.
            host.sizingOptions = []
            let box = NSView(frame: NSRect(origin: .zero, size: Self.size(of: host)))
            host.view.frame = box.bounds
            host.view.autoresizingMask = [.width, .height]
            box.addSubview(host.view)
            let w = Panel(contentRect: box.frame,
                          styleMask: [.borderless, .nonactivatingPanel], backing: .buffered, defer: false)
            w.contentView = box
            w.isOpaque = false
            w.backgroundColor = .clear
            w.hasShadow = true
            w.isMovable = false
            w.isReleasedWhenClosed = false
            // A panel hides whenever its app is not the active one, and an app
            // opened from Finder or System Settings often is not.
            w.hidesOnDeactivate = false
            w.collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
            w.delegate = self
            // The size first, then the place: placed while the view had no
            // size yet, the window then grew from where it was put.
            w.setContentSize(Self.size(of: host))
            content = host
            window = w
        }
        anchor = Self.anchorPoint()
        place()
        // Above everything, as the real panel is.
        window?.level = .popUpMenu
        let installed = FileManager.default.isExecutableFile(atPath: AppStore.installedProgram)
        pinnedUntil = installed ? .distantPast : Date().addingTimeInterval(Self.pinned)
        NSApp.activate(ignoringOtherApps: true)
        window?.makeKeyAndOrderFront(nil)
    }

    /// The size the content wants, in whole points.
    private static func size(of host: NSHostingController<AnyView>) -> NSSize {
        let s = host.sizeThatFits(in: CGSize(width: 372, height: CGFloat.greatestFiniteMagnitude))
        return NSSize(width: s.width.rounded(.up), height: s.height.rounded(.up))
    }

    /// Under the shield when it is on a screen; else under the clock of the
    /// screen the pointer is on (where the shield would be).
    static func anchorPoint() -> NSPoint {
        let gap: CGFloat = 5
        if let shield = NSApp.windows.first(where: {
            $0.isVisible && $0.className.contains("NSStatusBarWindow")
        }) {
            let f = shield.frame
            if let s = NSScreen.screens.first(where: { $0.frame.contains(NSPoint(x: f.midX, y: f.midY)) }),
               f.width > 0, f.minX >= s.frame.minX, f.maxX <= s.frame.maxX {
                return NSPoint(x: f.midX, y: min(f.minY, s.visibleFrame.maxY) - gap)
            }
        }
        let s = NSScreen.screens.first { NSMouseInRect(NSEvent.mouseLocation, $0.frame, false) } ?? NSScreen.main
        guard let vf = s?.visibleFrame else { return .zero }
        return NSPoint(x: vf.maxX - 200, y: vf.maxY - gap)
    }

    /// Hangs the panel from its anchor, inside the screen.
    private func place() {
        guard let w = window else { return }
        let size = w.frame.size
        let screen = NSScreen.screens.first { $0.frame.contains(NSPoint(x: anchor.x, y: anchor.y - 1)) } ?? NSScreen.main
        guard let vf = screen?.visibleFrame else { return }
        var x = anchor.x - size.width / 2
        x = min(max(x, vf.minX + 8), max(vf.maxX - size.width - 8, vf.minX))
        let y = max(anchor.y - size.height, vf.minY)
        w.setFrameOrigin(NSPoint(x: x.rounded(), y: y.rounded()))
        w.invalidateShadow()
    }

    /// The content changes size as the state comes in ("not installed" is
    /// shorter than the list of events): it grows downwards from the top, as
    /// the real panel does.
    func windowDidResize(_ notification: Notification) {
        // Not from inside the resize that called this.
        DispatchQueue.main.async { MainActor.assumeIsolated { self.place() } }
    }

    /// Follows the content's size once the current layout pass is over, and
    /// only when it really changed.
    func contentMayHaveResized() {
        guard !resizeQueued else { return }
        resizeQueued = true
        DispatchQueue.main.async {
            MainActor.assumeIsolated {
                self.resizeQueued = false
                guard let w = self.window, let host = self.content else { return }
                let want = Self.size(of: host)
                let have = w.contentLayoutRect.size
                guard want.width > 0, want.height > 0,
                      abs(want.width - have.width) > 0.5 || abs(want.height - have.height) > 0.5 else { return }
                w.setContentSize(want)
            }
        }
    }

    /// May it close now? Not in its first seconds before the service is
    /// installed, and not while something it started is under way. Asked
    /// only when the panel loses the focus or Esc is pressed: nothing runs
    /// in the background for it.
    var mayClose: Bool {
        Date() >= pinnedUntil && !AppStore.shared.busy
    }

    /// The panel loses the focus when the user clicks anywhere else (another
    /// app, the desktop, the shield's real panel): it closes then, as the
    /// real one does. One that kept it through its first seconds closes on
    /// the next time it loses it.
    func windowDidResignKey(_ notification: Notification) {
        if mayClose { close() }
    }

    func close() {
        window?.orderOut(nil)
    }
}

/// A borderless window that can still take the keyboard (the list's search
/// field, Esc).
private final class Panel: NSPanel {
    override var canBecomeKey: Bool { true }

    /// Esc.
    override func cancelOperation(_ sender: Any?) {
        if MainWindow.shared.mayClose { MainWindow.shared.close() }
    }
}

/// The material the menu bar's panels are drawn with.
private struct PanelBackground: NSViewRepresentable {
    func makeNSView(context: Context) -> NSVisualEffectView {
        let v = NSVisualEffectView()
        v.material = .popover
        v.blendingMode = .behindWindow
        v.state = .active
        return v
    }

    func updateNSView(_ nsView: NSVisualEffectView, context: Context) {}
}
