import Foundation

@main
struct PickerChecks {
    static func main() {
        typealias Row = PickerSnapshot.Row
        let a = Row(ID: String(repeating: "a", count: 32), Label: "2026-02-21 Planning", Revision: "1")
        let b = Row(ID: String(repeating: "a", count: 31) + "b", Label: a.Label, Revision: "2")
        var picker = PickerModel()
        func update(_ rows: [Row], writer: UInt64 = 1) {
            picker.refresh(.init(Status: "recording", Navigation: "", Activity: writer,
                                 History: .init(Recent: rows, Upcoming: nil, Status: "")))
        }
        precondition(picker.activate() == .focusFilter)
        update([a, b])
        let timed = Row(ID: "1", Label: "2026-02-21 09:00 -05:00  Design  review", Revision: "1")
        precondition(timed.display == ("Design  review", "2026-02-21 09:00 -05:00"))
        let warning = Row(ID: "2", Label: "Unresolved reservation. Check meetings show.  2026-02-21  Design", Revision: "1")
        precondition(warning.display == (warning.Label, ""))
        let many = (0..<16).map { Row(ID: String($0), Label: "2026-02-21  Meeting \($0)", Revision: "1") }
        update(many)
        for row in many {
            precondition(picker.visibleRows.count == 8 && picker.visibleRows.contains(row) && picker.selected == row.ID)
            _ = picker.press(.down)
        }
        picker.filter("Meeting 15")
        precondition(Array(picker.visibleRows) == [many[15]])
        picker.filter("missing")
        precondition(picker.visibleRows.isEmpty)
        picker.filter("")
        update([a, b])
        precondition(picker.identifierHint(a) == a.ID && picker.identifierHint(b) == b.ID)
        precondition(picker.selected == a.ID && picker.press(.open) == nil)
        precondition(picker.press(.down) == nil && picker.selected == b.ID)
        precondition(picker.press(.enter) == nil)
        update([b, a])
        precondition(picker.index == 0 && picker.inspected == b)
        for _ in 0..<10 {
            precondition(picker.press(.enter, repeated: true) == nil)
            precondition(picker.press(.open, repeated: true) == nil)
        }
        update([b, a], writer: 2)
        precondition(picker.press(.open) == nil)
        precondition(picker.press(.enter) == nil)
        update([Row(ID: b.ID, Label: b.Label, Revision: "changed"), a], writer: 2)
        precondition(picker.press(.open) == nil)
        precondition(picker.press(.enter) == nil)
        update([a])
        precondition(picker.press(.open) == nil && picker.selected == a.ID)
        update([a,b])
        picker.filter("PLANNING")
        precondition(picker.rows.count == 2)
        picker.filter(b.ID)
        precondition(picker.rows == [b] && picker.identifierHint(b).isEmpty)
        precondition(picker.press(.enter) == nil)
        precondition(picker.press(.escape) == .dismiss && picker.press(.open) == nil)
        precondition(picker.activate() == .focusFilter)
        update([a,b])
        precondition(picker.rows.count == 2 && picker.selected == a.ID)
        precondition(picker.press(.enter) == nil && picker.press(.open) == .open(a))
        precondition(picker.press(.open) == nil)
        var live = PickerSnapshot(Status: "recording", Navigation: "", Activity: 2,
                                  History: .init(Recent: [a], Upcoming: nil, Status: ""))
        picker.refresh(live)
        precondition(picker.action("k", repeated: false) == nil)
        precondition(picker.press(.enter) == nil && picker.press(.open) == .open(a))
        live.Actions = true
        live.Stop = 7
        picker.refresh(live)
        precondition(!picker.canStart && picker.action("k", repeated: false) == nil)
        var prepared = a
        prepared.Prepared = true
        var idle = PickerSnapshot(Status: "idle", Navigation: "", Activity: 3,
                                  History: .init(Recent: [b], Upcoming: [prepared], Status: ""), Actions: true)
        picker.refresh(idle)
        picker.filter(b.ID)
        precondition(picker.press(.enter) == nil && !picker.canRecord)
        precondition(picker.action("r", repeated: false) == nil && picker.press(.open) == .open(b))
        picker.filter(a.ID)
        precondition(picker.action("r", repeated: false) == nil)
        precondition(picker.press(.enter) == nil && picker.action("y", repeated: false) == nil)
        precondition(picker.action("r", repeated: false) == .init(Kind: "record", ID: a.ID, Revision: "1"))
        precondition(picker.action("k", repeated: false) == .init(Kind: "quick"))
        precondition(picker.press(.open) == .open(prepared))
        idle.Busy = true
        picker.refresh(idle)
        precondition(picker.press(.enter) == nil && !picker.canRecord)
        precondition(picker.action("k", repeated: false) == nil)
        live.Busy = true
        picker.refresh(live)
        for key in ["r", "k", "s", "y"] { precondition(picker.action(key, repeated: true) == nil) }
        precondition(picker.action("s", repeated: false)?.Kind == "cancel")
        live.Stop = 8
        picker.refresh(live)
        precondition(picker.action("y", repeated: false) == nil)
        precondition(picker.action("s", repeated: false)?.Kind == "cancel")
        precondition(picker.action("y", repeated: false) == .init(Kind: "stop", Ticket: 8))
        live.Busy = false
        live.Ticket = 12
        picker.refresh(live)
        precondition(picker.action("y", repeated: true) == nil)
        precondition(picker.action("y", repeated: false) == .init(Kind: "confirm", Ticket: 12))
        precondition(picker.activate() == .focusFilter && picker.action("y", repeated: false) == nil)
        picker.filter("nothing")
        precondition(picker.press(.enter) == nil && picker.press(.open) == nil)
    }
}
