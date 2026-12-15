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
        precondition(picker.rows == [b])
        precondition(picker.press(.enter) == nil)
        precondition(picker.press(.escape) == .dismiss && picker.press(.open) == nil)
        precondition(picker.activate() == .focusFilter)
        update([a,b])
        precondition(picker.rows.count == 2 && picker.selected == a.ID)
        precondition(picker.press(.enter) == nil && picker.press(.open) == .open(a))
        precondition(picker.press(.open) == nil)
        picker.filter("nothing")
        precondition(picker.press(.enter) == nil && picker.press(.open) == nil)
    }
}
