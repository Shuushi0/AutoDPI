// Draws the QR code of a donation address as an SVG for the pages:
//   swiftc macos-app/tools/make-qr.swift -o make-qr && ./make-qr ADDRESS OUT.svg
// (scripts/gen-donate-qr.sh runs it for the addresses in internal/donate.)
//
// The code is macOS's own (Core Image), drawn black on white with the usual
// four-module quiet zone, so it scans in the dark theme too. Before writing,
// the code is read back with Core Image's detector: an SVG that does not say
// exactly ADDRESS is never written.
import AppKit
import CoreImage

let args = CommandLine.arguments
guard args.count == 3, !args[1].isEmpty else {
    FileHandle.standardError.write("usage: make-qr ADDRESS OUT.svg\n".data(using: .utf8)!)
    exit(2)
}
let address = args[1], out = args[2]

func fail(_ s: String) -> Never {
    FileHandle.standardError.write("make-qr: \(s)\n".data(using: .utf8)!)
    exit(1)
}

// One pixel per module.
guard let gen = CIFilter(name: "CIQRCodeGenerator") else { fail("no CIQRCodeGenerator") }
gen.setValue(address.data(using: .utf8), forKey: "inputMessage")
gen.setValue("M", forKey: "inputCorrectionLevel")
guard let img = gen.outputImage,
      let cg = CIContext().createCGImage(img, from: img.extent) else { fail("no image") }
let rep = NSBitmapImageRep(cgImage: cg)
func dark(_ x: Int, _ y: Int) -> Bool { (rep.colorAt(x: x, y: y)?.brightnessComponent ?? 1) < 0.5 }

// The generator adds its own margin: keep only the modules.
var minX = Int.max, minY = Int.max, maxX = -1, maxY = -1
for y in 0..<rep.pixelsHigh { for x in 0..<rep.pixelsWide where dark(x, y) {
    minX = min(minX, x); maxX = max(maxX, x); minY = min(minY, y); maxY = max(maxY, y)
} }
guard maxX >= 0, maxX - minX == maxY - minY else { fail("odd module grid") }
let n = maxX - minX + 1, q = 4, size = n + 2 * q

// Read it back before anything is written.
let scale = 8
let check = NSImage(size: NSSize(width: size * scale, height: size * scale))
check.lockFocus()
NSColor.white.setFill()
NSRect(x: 0, y: 0, width: size * scale, height: size * scale).fill()
NSColor.black.setFill()
for y in 0..<n { for x in 0..<n where dark(minX + x, minY + y) {
    NSRect(x: (q + x) * scale, y: (size - q - y - 1) * scale, width: scale, height: scale).fill()
} }
check.unlockFocus()
guard let tiff = check.tiffRepresentation, let ci = CIImage(data: tiff),
      let det = CIDetector(ofType: CIDetectorTypeQRCode, context: nil, options: [CIDetectorAccuracy: CIDetectorAccuracyHigh]),
      let read = (det.features(in: ci).first as? CIQRCodeFeature)?.messageString else { fail("the code does not read back") }
guard read == address else { fail("the code reads back as \(read), not \(address)") }

var d = ""
for y in 0..<n { for x in 0..<n where dark(minX + x, minY + y) { d += "M\(q + x) \(q + y)h1v1h-1z" } }
let svg = """
<svg xmlns="http://www.w3.org/2000/svg" class="qr" viewBox="0 0 \(size) \(size)" shape-rendering="crispEdges" data-addr="\(address)" role="img" aria-label="QR"><rect width="\(size)" height="\(size)" fill="#fff"/><path fill="#000" d="\(d)"/></svg>

"""
do { try svg.write(toFile: out, atomically: true, encoding: .utf8) } catch { fail("\(error)") }
print("\(out): \(n)x\(n) modules, reads back as the address")
