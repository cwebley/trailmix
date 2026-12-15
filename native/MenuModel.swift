import Foundation

struct MenuSnapshot: Decodable {
    struct History: Decodable {
        struct Row: Decodable { let ID, Label: String }
        let Recent, Upcoming: [Row]?
        let Status: String

        func title(for row: Row) -> String {
            func compact(_ meeting: Row) -> String {
                let suffix = " [\(meeting.ID.prefix(8))]"
                return meeting.Label.hasSuffix(suffix) ? String(meeting.Label.dropLast(suffix.count)) : meeting.Label
            }
            let title = compact(row)
            let duplicates = ((Recent ?? []) + (Upcoming ?? [])).filter {
                $0.ID != row.ID && compact($0) == title
            }
            if duplicates.contains(where: { $0.Label == row.Label }) { return "\(title) [\(row.ID)]" }
            return duplicates.isEmpty ? title : row.Label
        }
    }
    let Label, Summary, Failure, Delivery, Notice, Navigation: String
    let Details: [String]
    let Stop: UInt64
    let History: History
}

// Pin the action when tracking begins. A replacement must never inherit
// the highlighted item, even if its phase and elapsed seconds look identical.
struct MenuSelection {
    private var pinned: UInt64 = 0
    mutating func begin(_ serial: UInt64) { pinned = serial }
    mutating func update(_ serial: UInt64) -> UInt64? {
        if pinned != serial { pinned = 0 }
        return pinned == 0 ? nil : pinned
    }

    enum Action: String, CaseIterable {
        case stop = "Stop recording"
        case open = "Open notes"
        case hide = "Hide for one minute"
        case quit = "Quit TrailMix Menu"

        // Standard menu navigation and Return for all actions. No key
        // equivalent for Stop, and no global shortcut registration.
        var key: String { self == .quit ? "q" : "" }
    }
}
