import Foundation

@main
struct MenuModelChecks {
    static func main() throws {
        let json = #"{"Label":"recording 00:01:20 warning","Summary":"recording · transcription: degraded","Failure":"","Delivery":"","Notice":"","Navigation":"","Details":["Capture clock: 80s","microphone: buffers","system: no buffers"],"Stop":7,"History":{"Recent":[{"ID":"a","Label":"PRIVATE"}],"Upcoming":null,"Status":"Partial history"}}"#
        let snapshot = try JSONDecoder().decode(MenuSnapshot.self, from: Data(json.utf8))
        precondition(!snapshot.Label.contains("PRIVATE") && snapshot.History.Recent?.first?.ID == "a")
        var selection = MenuSelection()
        selection.begin(snapshot.Stop)
        precondition(selection.update(7) == 7)
        precondition(selection.update(8) == nil)
        precondition(selection.update(7) == nil)
        selection.begin(8)
        precondition(selection.update(0) == nil)
        precondition(selection.update(8) == nil)
        selection.begin(0)
        precondition(selection.update(9) == nil)
        let actions = MenuSelection.Action.allCases
        precondition(Set(actions.map(\.rawValue)).count == 4)
        precondition(actions.allSatisfy { !$0.rawValue.isEmpty })
        precondition(actions.filter { !$0.key.isEmpty } == [.quit])
    }
}
