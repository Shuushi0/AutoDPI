// Draws the disk image window's background:
//   swiftc macos-app/tools/dmg-background.swift -o dmg-background && ./dmg-background out-dir
// writes background.png (600×380) and background@2x.png; scripts/build-dmg.sh
// joins them into one TIFF for Finder.
//
// An arrow from where the app sits (left) to where the Applications folder
// sits (right), and one line in each language under it. The gray is a middle
// one on purpose: Finder writes the icons' names in black in light mode and
// in white in dark mode, and both have to be read on it.
//
// Keep the positions in step with scripts/build-dmg.sh (app at 150,170,
// Applications at 450,170, window content 600×380).
import AppKit

let out = CommandLine.arguments.count > 1 ? CommandLine.arguments[1] : "."
let width: CGFloat = 600, height: CGFloat = 380

func draw(scale: CGFloat, to path: String) {
    let px = NSSize(width: width * scale, height: height * scale)
    guard let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: Int(px.width), pixelsHigh: Int(px.height),
                                     bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                                     colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0) else { exit(1) }
    rep.size = NSSize(width: width, height: height) // points: the @2x file draws the same picture finer
    NSGraphicsContext.saveGraphicsState()
    NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)

    // y grows upwards here; Finder's positions grow downwards from the top.
    func y(_ top: CGFloat) -> CGFloat { height - top }

    let bg = NSGradient(starting: NSColor(calibratedRed: 0.49, green: 0.51, blue: 0.55, alpha: 1),
                        ending: NSColor(calibratedRed: 0.42, green: 0.44, blue: 0.48, alpha: 1))
    bg?.draw(in: NSRect(x: 0, y: 0, width: width, height: height), angle: -90)

    // The arrow, between the two icons (112 pt wide, centered at x 150 and 450).
    let white = NSColor(calibratedWhite: 1, alpha: 0.92)
    white.setStroke()
    white.setFill()
    let line = NSBezierPath()
    line.lineWidth = 6
    line.lineCapStyle = .round
    line.move(to: NSPoint(x: 236, y: y(170)))
    line.line(to: NSPoint(x: 350, y: y(170)))
    line.stroke()
    let head = NSBezierPath()
    head.move(to: NSPoint(x: 368, y: y(170)))
    head.line(to: NSPoint(x: 346, y: y(170) + 15))
    head.line(to: NSPoint(x: 346, y: y(170) - 15))
    head.close()
    head.fill()

    // The words, under the icons' names.
    let style = NSMutableParagraphStyle()
    style.alignment = .center
    let shadow = NSShadow()
    shadow.shadowColor = NSColor(calibratedWhite: 0, alpha: 0.35)
    shadow.shadowOffset = NSSize(width: 0, height: -1)
    shadow.shadowBlurRadius = 2
    let lines: [(String, NSFont, CGFloat)] = [
        ("AutoDPI'ı sağdaki klasöre sürükleyin", .systemFont(ofSize: 17, weight: .semibold), 292),
        ("Drag AutoDPI onto the folder on the right", .systemFont(ofSize: 14, weight: .regular), 320),
    ]
    for (text, font, top) in lines {
        let attrs: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: white, .paragraphStyle: style, .shadow: shadow]
        let h = font.boundingRectForFont.height
        (text as NSString).draw(in: NSRect(x: 20, y: y(top) - h / 2, width: width - 40, height: h + 4), withAttributes: attrs)
    }

    NSGraphicsContext.restoreGraphicsState()
    guard let png = rep.representation(using: .png, properties: [:]) else { exit(1) }
    do { try png.write(to: URL(fileURLWithPath: path)) } catch { exit(1) }
}

try? FileManager.default.createDirectory(atPath: out, withIntermediateDirectories: true)
draw(scale: 1, to: (out as NSString).appendingPathComponent("background.png"))
draw(scale: 2, to: (out as NSString).appendingPathComponent("background@2x.png"))
