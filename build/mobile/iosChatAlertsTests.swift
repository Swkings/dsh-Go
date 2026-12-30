import Foundation

@main
enum ChatAlertTests {
  static func main() {
    let kinds = ChatAlertKind.allCases
    precondition(kinds.map(\.rawValue) == ["approval", "question", "completed", "stopped", "failed"])
    precondition(kinds.map(\.title) == ["Approval", "Question", "Done", "Stopped", "Failed"])
    precondition(kinds.map(\.relevance) == [1, 1, 0.5, 0.5, 0.85])
    precondition(ChatAlertKind(rawValue: "allowed-once") == nil)

    let key = String(repeating: "0123456789abcdef", count: 4)
    let id = ChatAlertRoutes.prefix + key
    var routes = ChatAlertRoutes()
    for bad in [key, "timer." + key, "chat." + key, ChatAlertRoutes.prefix,
                ChatAlertRoutes.prefix + key.uppercased(), id + "0", String(id.dropLast()),
                ChatAlertRoutes.prefix + String(repeating: "é", count: 32)] {
      precondition(routes.claim(bad, delivered: 1) == nil)
    }
    precondition(routes.claim(id, delivered: 1) == key)
    precondition(routes.claim(id, delivered: 1) == nil)
    precondition(routes.claim(id, delivered: 2) == key)
    let other = String(key.reversed())
    precondition(routes.claim(ChatAlertRoutes.prefix + other, delivered: 2) == other)
  }
}
