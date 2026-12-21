import AppKit

// Use an explicit sRGB bitmap so the build Mac's display scale and profile don't
// change Finder's 2x representation.
guard let image = NSImage(contentsOfFile: CommandLine.arguments[1]),
      let context = CGContext(data: nil, width: Int(image.size.width), height: Int(image.size.height),
                              bitsPerComponent: 8, bytesPerRow: 0, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                              bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
else {
    fatalError("Unable to load the Ktorium disk image background")
}
NSGraphicsContext.current = NSGraphicsContext(cgContext: context, flipped: false)
image.draw(in: CGRect(origin: .zero, size: image.size))
guard let bitmap = context.makeImage(),
      let png = NSBitmapImageRep(cgImage: bitmap).representation(using: .png, properties: [:])
else {
    fatalError("Unable to render the Ktorium disk image background")
}
try png.write(to: URL(fileURLWithPath: CommandLine.arguments[2]))
