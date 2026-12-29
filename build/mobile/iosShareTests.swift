import Foundation

@main
enum ShareTests {
  static func main() throws {
    precondition(ShareTransfer.namedText("note.TXT"))
    precondition(ShareTransfer.document("note.txt", bytes: 201_000))
    precondition(ShareTransfer.document("records.JSON", bytes: 4 << 20))
    precondition(!ShareTransfer.document("records.json", bytes: (4 << 20) + 1))
    precondition(!ShareTransfer.document("empty.txt", bytes: 0))
    precondition(!ShareTransfer.document("a/b.txt", bytes: 5))
    precondition(!ShareTransfer.document(String(repeating: "鲸", count: 88) + ".txt", bytes: 5))
    var m = ShareInbox.Manifest()
    precondition(ShareTransfer.kind(m) == nil)
    m.text = String(repeating: "🌊", count: 100_000)
    precondition(ShareTransfer.kind(m) == "text")
    m.text! += "a"
    precondition(ShareTransfer.kind(m) == nil)
    m.text = "说明"
    m.files = [.init(name: "note.txt", mime: "text/plain")]
    precondition(ShareTransfer.kind(m) == "documents")
    m.files.append(.init(name: "image-2.jpg", mime: "image/jpeg"))
    precondition(ShareTransfer.kind(m) == "mixed")
    let data = try JSONEncoder().encode(m)
    m.files.removeFirst()
    precondition(ShareTransfer.kind(m) == "photos")
    m.skipped.append(.init(name: nil, reason: "too_large"))
    precondition(ShareTransfer.kind(m) == nil)
    m.skipped = []
    m.files = Array(repeating: m.files[0], count: 10)
    precondition(ShareTransfer.kind(m) == nil)
    try data.write(to: URL(fileURLWithPath: CommandLine.arguments[1]))
  }
}
