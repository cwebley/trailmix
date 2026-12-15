import Foundation

@main
struct MenuModelChecks {
    static func main() throws {
        let json = #"{"Label":"recording 00:01:20 warning","Summary":"recording · transcription: degraded","Failure":"","Delivery":"","Notice":"","Navigation":"","Details":["Capture clock: 80s","microphone: buffers","system: no buffers"],"Stop":7,"History":{"Recent":[{"ID":"a","Label":"PRIVATE"}],"Upcoming":null,"Status":"Partial history"}}"#
        let snapshot = try JSONDecoder().decode(MenuSnapshot.self, from: Data(json.utf8))
        precondition(!snapshot.Label.contains("PRIVATE") && snapshot.History.Recent?.first?.ID == "a")
        let a = MenuSnapshot.History.Row(ID: "aaaaaaaa1", Label: "Today Review [aaaaaaaa]")
        let b = MenuSnapshot.History.Row(ID: "bbbbbbbb2", Label: "Today Review [bbbbbbbb]")
        let single = MenuSnapshot.History(Recent: [a], Upcoming: nil, Status: "")
        precondition(single.title(for: a) == "Today Review")
        let tied = MenuSnapshot.History(Recent: [a], Upcoming: [b], Status: "")
        precondition(tied.title(for: a) == a.Label && tied.title(for: b) == b.Label)
        let collision = MenuSnapshot.History.Row(ID: "aaaaaaaa2", Label: a.Label)
        let similar = MenuSnapshot.History(Recent: [a, collision], Upcoming: nil, Status: "")
        precondition(similar.title(for: a) != similar.title(for: collision))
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
