import Foundation

struct PickerSnapshot: Decodable {
    struct Row: Decodable, Equatable {
        let ID, Label, Revision: String
    }
    struct History: Decodable {
        let Recent, Upcoming: [Row]?
        let Status: String
    }
    let Status, Navigation: String
    let Activity: UInt64
    let History: History
}

struct PickerModel {
    typealias Row = PickerSnapshot.Row
    enum Key { case up, down, enter, escape, open }
    enum Effect: Equatable { case focusFilter, dismiss, open(Row) }
    private(set) var rows: [Row] = []
    private(set) var selected: String?
    private(set) var inspected: Row?
    private var snapshot: PickerSnapshot?
    private var query = ""

    mutating func activate() -> Effect {
        self = PickerModel()
        return .focusFilter
    }

    mutating func refresh(_ next: PickerSnapshot) {
        if next.Activity != snapshot?.Activity { inspected = nil }
        snapshot = next
        rebuild()
    }

    mutating func filter(_ text: String) {
        query = text
        inspected = nil
        rebuild()
    }

    private mutating func rebuild() {
        let history = snapshot?.History
        let all = (history?.Upcoming ?? []) + (history?.Recent ?? [])
        rows = all.filter { query.isEmpty || ($0.Label + " " + $0.ID).localizedCaseInsensitiveContains(query) }
        if let inspected, !rows.contains(inspected) { self.inspected = nil }
        if !rows.contains(where: { $0.ID == selected }) { selected = rows.first?.ID }
    }

    var index: Int { rows.firstIndex { $0.ID == selected } ?? 0 }
    func group(_ row: Row) -> String {
        snapshot?.History.Upcoming?.contains(row) == true ? "Upcoming" : "History"
    }

    mutating func press(_ key: Key, repeated: Bool = false) -> Effect? {
        if key == .escape { self = PickerModel(); return .dismiss }
        guard !rows.isEmpty else { return nil }
        switch key {
        case .up, .down:
            inspected = nil
            selected = rows[max(0, min(rows.count - 1, index + (key == .up ? -1 : 1)))].ID
        case .enter:
            if !repeated { inspected = rows[index] }
        case .open:
            if !repeated, let inspected, inspected == rows[index] {
                self.inspected = nil
                return .open(inspected)
            }
        case .escape: break
        }
        return nil
    }
}
