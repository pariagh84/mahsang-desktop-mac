import AppKit

// Fits square artwork into the macOS rounded-square icon shape.
// usage: icon.swift <artwork> <output.png>
let art = NSImage(contentsOfFile: CommandLine.arguments[1])!
let rep = NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 1024, pixelsHigh: 1024,
                           bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                           colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0)!
NSGraphicsContext.current = NSGraphicsContext(bitmapImageRep: rep)
NSGraphicsContext.current!.imageInterpolation = .high
let box = NSRect(x: 100, y: 100, width: 824, height: 824)
NSBezierPath(roundedRect: box, xRadius: 185, yRadius: 185).addClip()
art.draw(in: box)
try! rep.representation(using: .png, properties: [:])!.write(to: URL(fileURLWithPath: CommandLine.arguments[2]))
