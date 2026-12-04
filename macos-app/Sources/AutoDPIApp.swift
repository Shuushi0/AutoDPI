import SwiftUI
import AppKit

extension AppStore {
    static let shared = AppStore()
}

/// Opening AutoDPI while it runs (a double-click in Finder or Launchpad)
/// starts no second copy: macOS hands the running one a "reopen" instead,
/// and without this nothing at all appeared.
final class AppDelegate: NSObject, NSApplicationDelegate {
    func applicationShouldHandleReopen(_ sender: NSApplication, hasVisibleWindows flag: Bool) -> Bool {
        MainActor.assumeIsolated {
            AppStore.shared.openedByHand()
            MainWindow.shared.show()
        }
        return false
    }
}

struct AutoDPIApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @ObservedObject private var store = AppStore.shared
    @ObservedObject private var settings = SettingsLauncher.shared

    var body: some Scene {
        MenuBarExtra {
            PopoverView(store: store, settings: settings)
        } label: {
            Image(nsImage: MenuBarIcon.image(for: store.state, colored: store.colorIcon))
            if store.stateText {
                Text(store.stateTitle)
            }
        }
        .menuBarExtraStyle(.window)
    }
}
