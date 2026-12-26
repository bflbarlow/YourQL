// Renders build/darwin/dmg-background.png — the DMG window background.
// One-off / reproducible: `swift scripts/make-dmg-background.swift`
// Layout matches the icon positions in sign-notarize-macos.sh
// (660x420 window; app icon left, Applications link right).
import AppKit
import CoreText

let logicalW: CGFloat = 660
let logicalH: CGFloat = 420
let scale: CGFloat = 2          // render @2x, tag 144 dpi so Finder shows it 1:1
let w = Int(logicalW * scale)
let h = Int(logicalH * scale)

let cs = CGColorSpaceCreateDeviceRGB()
guard let ctx = CGContext(data: nil, width: w, height: h,
                          bitsPerComponent: 8, bytesPerRow: 0, space: cs,
                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue) else {
    fatalError("ctx")
}
ctx.scaleBy(x: scale, y: scale)

// top-left origin helper: we draw in bottom-left CG coords
func ty(_ top: CGFloat) -> CGFloat { logicalH - top }

// --- background: soft vertical gradient -------------------------------------
let grad = CGGradient(colorsSpace: cs,
    colors: [CGColor(red: 0.980, green: 0.980, blue: 0.988, alpha: 1),
             CGColor(red: 0.925, green: 0.925, blue: 0.940, alpha: 1)] as CFArray,
    locations: [0, 1])!
ctx.drawLinearGradient(grad,
    start: CGPoint(x: 0, y: logicalH), end: CGPoint(x: 0, y: 0), options: [])

// --- drag arrow between the two icons (centered at top y=200) ---------------
let midY = ty(200)
let leftX: CGFloat = 250
let rightX: CGFloat = 412
let shaftY = midY
let shaftH: CGFloat = 5
let headW: CGFloat = 26
let headH: CGFloat = 30
let arrow = CGMutablePath()
arrow.move(to: CGPoint(x: leftX, y: shaftY - shaftH / 2))
arrow.addLine(to: CGPoint(x: rightX - headW, y: shaftY - shaftH / 2))
arrow.addLine(to: CGPoint(x: rightX - headW, y: shaftY - headH / 2))
arrow.addLine(to: CGPoint(x: rightX, y: shaftY))
arrow.addLine(to: CGPoint(x: rightX - headW, y: shaftY + headH / 2))
arrow.addLine(to: CGPoint(x: rightX - headW, y: shaftY + shaftH / 2))
arrow.addLine(to: CGPoint(x: leftX, y: shaftY + shaftH / 2))
arrow.closeSubpath()
ctx.addPath(arrow)
ctx.setFillColor(CGColor(red: 0.62, green: 0.62, blue: 0.66, alpha: 1))
ctx.fillPath()

// --- caption ----------------------------------------------------------------
func draw(_ s: String, top: CGFloat, size: CGFloat, weight: NSFont.Weight, color: CGColor) {
    let font = NSFont.systemFont(ofSize: size, weight: weight)
    let attrs: [NSAttributedString.Key: Any] = [
        .font: font,
        .foregroundColor: NSColor(cgColor: color)!,
    ]
    let attr = NSAttributedString(string: s, attributes: attrs)
    let line = CTLineCreateWithAttributedString(attr)
    let bounds = CTLineGetBoundsWithOptions(line, .useOpticalBounds)
    ctx.textPosition = CGPoint(x: (logicalW - bounds.width) / 2, y: ty(top) - bounds.height / 2)
    CTLineDraw(line, ctx)
}

draw("Drag YourQL to Applications", top: 268, size: 15, weight: .medium,
     color: CGColor(red: 0.42, green: 0.42, blue: 0.46, alpha: 1))

// --- save with 144 dpi so 1320x840 displays as 660x420 points ---------------
guard let image = ctx.makeImage() else { fatalError("image") }
let rep = NSBitmapImageRep(cgImage: image)
rep.size = NSSize(width: logicalW, height: logicalH)
let png = rep.representation(using: .png, properties: [:])!
let out = "build/darwin/dmg-background.png"
try! png.write(to: URL(fileURLWithPath: out))
print("wrote \(out)  \(rep.pixelsWide)x\(rep.pixelsHigh)px = \(Int(rep.size.width))x\(Int(rep.size.height))pt")
