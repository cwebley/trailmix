import Foundation

struct PickerSnapshot: Decodable {
    struct Row: Decodable, Equatable {
        let ID, Label, Revision: String
        var Prepared = false

        // The full catalog separates schedule and title with two spaces.
        // Keep exceptional labels (including unresolved reservations) intact.
        var display: (title: String, date: String) {
            guard let split = Label.range(of: "  "),
                  Label.prefix(10).wholeMatch(of: /[0-9]{4}-[0-9]{2}-[0-9]{2}/) != nil
            else { return (Label, "") }
            let title = String(Label[split.upperBound...])
            return (title.isEmpty ? "Untitled meeting" : title, String(Label[..<split.lowerBound]))
        }
    }
    struct History: Decodable {
        let Recent, Upcoming: [Row]?
        let Status: String
    }
    let Status, Navigation: String
    let Activity: UInt64
    let History: History
    var Actions = false
    var Pending = false
    var Busy = false
    var Stop: UInt64 = 0
    var Ticket: UInt64 = 0
    var Prompt = ""
    var Result = ""
    var Delivery = ""
}

struct PickerModel {
    typealias Row = PickerSnapshot.Row
    enum Key { case up, down, enter, escape, open }
    enum Effect: Equatable { case focusFilter, dismiss, open(Row) }
    private(set) var rows: [Row] = []
    private(set) var selected: String?
    private(set) var inspected: Row?
    private(set) var stopTarget: UInt64?
    private var snapshot: PickerSnapshot?

    struct Request: Encodable, Equatable {
        let Kind: String
        var ID = "", Revision = ""
        var Ticket: UInt64 = 0
        var Title = "", Date = "", Clock = "", Zone = "", Duration = "", Agenda = ""
    }

    var canStart: Bool {
        guard let s = snapshot else { return false }
        return s.Actions && !s.Busy && s.Stop == 0 && (s.Status == "idle" || s.Status == "unknown")
    }

    var canRecord: Bool { canStart && inspected?.Prepared == true }

    mutating func action(_ key: String, repeated: Bool) -> Request? {
        guard !repeated, let s = snapshot, s.Actions else { return nil }
        if key == "s", s.Stop != 0 {
            stopTarget = s.Stop
            return Request(Kind: "cancel")
        }
        if let target = stopTarget {
            guard key == "y" else { return nil }
            stopTarget = nil
            return Request(Kind: "stop", Ticket: target)
        }
        if key == "y", s.Ticket != 0 { return Request(Kind: "confirm", Ticket: s.Ticket) }
        guard s.Ticket == 0, canStart else { return nil }
        if key == "k" { return Request(Kind: "quick") }
        if key == "r", canRecord, let inspected, inspected.ID == selected {
            return Request(Kind: "record", ID: inspected.ID, Revision: inspected.Revision)
        }
        return nil
    }
    private var query = ""

    mutating func activate() -> Effect {
        self = PickerModel()
        return .focusFilter
    }

    mutating func refresh(_ next: PickerSnapshot) {
        if next.Activity != snapshot?.Activity { inspected = nil }
        if stopTarget != next.Stop { stopTarget = nil }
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
    // Keep tied rows distinguishable even if the title is truncated.
    func identifierHint(_ row: Row) -> String {
        let peers = rows.filter { $0.ID != row.ID && $0.Label == row.Label }
        guard !peers.isEmpty else { return "" }
        let prefix = row.ID.prefix(8)
        return peers.contains { $0.ID.prefix(8) == prefix } ? row.ID : String(prefix)
    }

    static let capacity = 8
    var visibleRows: ArraySlice<Row> {
        let start = max(0, min(rows.count - Self.capacity, index - Self.capacity / 2))
        return rows[start...].prefix(Self.capacity)
    }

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
