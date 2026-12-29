import Foundation

#if canImport(UIKit)
import CoreGraphics
import ImageIO
import UniformTypeIdentifiers
#endif

// Only the type and a fresh UUID are visible before the host confirms a read.
// Files on disk use positions in the manifest, never a sender-provided path.
enum ShareTransfer {
  static func namedText(_ name: String) -> Bool {
    ["txt", "md", "csv", "json"].contains((name as NSString).pathExtension.lowercased())
  }

  static func document(_ name: String, bytes: Int) -> Bool {
    let ext = (name as NSString).pathExtension.lowercased()
    return bytes > 0 && bytes <= 200 << 20 && (ext != "json" || bytes <= 4 << 20)
      && name.utf8.count <= 255 && !name.hasPrefix(".")
      && name.rangeOfCharacter(from: CharacterSet(charactersIn: "/\\:*?\"<>|").union(.controlCharacters)) == nil
      && (namedText(name) || ["pdf", "docx", "xlsx", "pptx"].contains(ext))
  }

  static func kind(_ manifest: ShareInbox.Manifest) -> String? {
    guard manifest.skipped.isEmpty, manifest.files.count <= 9,
      (manifest.text?.utf16.count ?? 0) <= 200_000 else { return nil }
    if manifest.files.isEmpty { return (manifest.text ?? "").isEmpty ? nil : "text" }
    let images = manifest.files.filter { $0.mime == "image/jpeg" || $0.mime == "image/png" }.count
    if images == 0 { return "documents" }
    return images == manifest.files.count ? "photos" : "mixed"
  }

  #if canImport(UIKit)
  static func stage(_ url: URL, name: String, type: String?, in folder: URL, index: Int) throws -> ShareInbox.Manifest.File {
    let attrs = try url.resourceValues(forKeys: [.isRegularFileKey, .isSymbolicLinkKey])
    guard attrs.isRegularFile == true, attrs.isSymbolicLink == false else { throw CocoaError(.fileReadUnknown) }
    let target = folder.appendingPathComponent("part-\(index)")
    let content = type.flatMap { UTType($0) } ?? UTType(filenameExtension: url.pathExtension)
    if content?.conforms(to: .image) == true || UTType(filenameExtension: (name as NSString).pathExtension)?.conforms(to: .image) == true {
      return try image(url, to: target, index: index)
    }
    guard let size = try url.resourceValues(forKeys: [.fileSizeKey]).fileSize, document(name, bytes: size)
    else { throw CocoaError(.fileReadUnsupportedScheme) }
    try FileManager.default.copyItem(at: url, to: target)
    return .init(name: name, mime: content?.preferredMIMEType)
  }

  private static func image(_ url: URL, to target: URL, index: Int) throws -> ShareInbox.Manifest.File {
    let opts: [CFString: Any] = [
      kCGImageSourceCreateThumbnailFromImageAlways: true,
      kCGImageSourceCreateThumbnailWithTransform: true,
      kCGImageSourceThumbnailMaxPixelSize: 2560,
    ]
    guard let source = CGImageSourceCreateWithURL(url as CFURL, nil),
      let frame = CGImageSourceCreateThumbnailAtIndex(source, 0, opts as CFDictionary)
    else { throw CocoaError(.fileReadCorruptFile) }
    let alpha = frame.alphaInfo
    let png = alpha == .first || alpha == .last || alpha == .premultipliedFirst || alpha == .premultipliedLast
    let type = png ? UTType.png : UTType.jpeg
    guard let dst = CGImageDestinationCreateWithURL(target as CFURL, type.identifier as CFString, 1, nil)
    else { throw CocoaError(.fileWriteUnknown) }
    // Passing the decoded frame instead of copying the source strips location metadata.
    let options: [CFString: Any] = png ? [:] : [kCGImageDestinationLossyCompressionQuality: 0.88]
    CGImageDestinationAddImage(dst, frame, options as CFDictionary)
    guard CGImageDestinationFinalize(dst),
      let size = try target.resourceValues(forKeys: [.fileSizeKey]).fileSize, size <= 20 << 20
    else { throw CocoaError(.fileWriteUnknown) }
    return .init(name: "image-\(index + 1)." + (png ? "png" : "jpg"), mime: type.preferredMIMEType)
  }
  #endif
}
