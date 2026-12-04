import AppKit
import SwiftUI

enum MenuBarIcon {
    // Each look drawn once: the menu bar label is re-evaluated on every
    // published change and must not rebuild an image each time.
    private struct Key: Hashable { let state: AppState; let colored: Bool }
    private static var cache: [Key: NSImage] = [:]

    /// The menu bar icon for a state. Plain by default, as Apple asks of
    /// menu bar icons: a template image macOS tints to match the menu bar,
    /// where the shape tells the state (a filled shield works, an outline
    /// does not). `colored` is the tinted shield of earlier versions, kept
    /// for those who want it (Settings, or the power menu).
    @MainActor static func image(for state: AppState, colored: Bool) -> NSImage {
        let key = Key(state: state, colored: colored)
        if let hit = cache[key] { return hit }
        let img = colored ? renderColored(state) : renderPlain(state)
        cache[key] = img
        return img
    }

    private static let size = NSSize(width: 20, height: 18)

    /// Without color starting and standby would look alike, and a crossed
    /// out shield too much like a working one: what does not work is drawn
    /// as an outline.
    private static func plainSymbol(_ state: AppState) -> String {
        switch state {
        case .active: return "checkmark.shield.fill"
        case .starting: return "shield.lefthalf.filled"
        case .standby: return "shield"
        case .paused: return "pause.circle"
        case .offline: return "wifi.slash"
        case .error: return "exclamationmark.shield"
        case .unreachable: return "shield.slash"
        }
    }

    private static func renderPlain(_ state: AppState) -> NSImage {
        let cfg = NSImage.SymbolConfiguration(pointSize: 15, weight: .medium, scale: .medium)
        let sym = (NSImage(systemSymbolName: plainSymbol(state), accessibilityDescription: nil)
            ?? NSImage(systemSymbolName: "shield", accessibilityDescription: nil))?.withSymbolConfiguration(cfg)
        let img = NSImage(size: size, flipped: false) { rect in
            guard let sym else { return false }
            let s = sym.size
            sym.draw(in: NSRect(x: (rect.width - s.width) / 2, y: (rect.height - s.height) / 2, width: s.width, height: s.height))
            return true
        }
        img.isTemplate = true
        img.accessibilityDescription = "AutoDPI: \(state.title)"
        return img
    }

    private static func renderColored(_ state: AppState) -> NSImage {
        let color = NSColor(state.color)
        var symbol = NSImage(systemSymbolName: state.symbol, accessibilityDescription: "AutoDPI: \(state.title)")
        if symbol == nil {
            symbol = NSImage(systemSymbolName: "shield.fill", accessibilityDescription: "AutoDPI")
        }
        // Symbols with a knocked-out glyph take [glyph, body]; the single-layer ones
        // (half shield, wifi.slash) must be one color throughout.
        let singleLayer: Set<AppState> = [.starting, .standby, .offline]
        let palette = singleLayer.contains(state) ? [color, color] : [NSColor.white, color]
        let cfg = NSImage.SymbolConfiguration(pointSize: 15, weight: .medium, scale: .medium)
            .applying(NSImage.SymbolConfiguration(paletteColors: palette))
        let sym = symbol?.withSymbolConfiguration(cfg)
        let img = NSImage(size: size, flipped: false) { rect in
            guard let sym else { return false }
            let s = sym.size
            let r = NSRect(x: (rect.width - s.width) / 2, y: (rect.height - s.height) / 2, width: s.width, height: s.height)
            sym.draw(in: r)
            return true
        }
        img.isTemplate = false
        img.accessibilityDescription = "AutoDPI: \(state.title)"
        return img
    }
}
