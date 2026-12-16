import AppKit

private final class PickerContent: NSView {
    override var isFlipped: Bool { true }
}

private final class MeetingLine: NSView {
    let title = NSTextField(labelWithString: "")
    let date = NSTextField(labelWithString: "")

    override init(frame: NSRect) {
        super.init(frame: frame)
        title.font = .systemFont(ofSize: 14, weight: .medium)
        title.lineBreakMode = .byTruncatingTail
        date.font = .monospacedDigitSystemFont(ofSize: 12, weight: .regular)
        date.textColor = .secondaryLabelColor
        addSubview(title)
        addSubview(date)
    }

    required init?(coder: NSCoder) { fatalError() }

    func show(_ row: PickerSnapshot.Row, hint: String, selected: Bool) {
        let display = row.display
        title.stringValue = display.title
        date.stringValue = [hint, display.date].filter { !$0.isEmpty }.joined(separator: "   ")
        let width = date.fittingSize.width
        date.frame = NSRect(x: bounds.width - width - 10, y: 9, width: width, height: 17)
        title.frame = NSRect(x: 10, y: 8, width: bounds.width - width - 32, height: 19)
        isHidden = false
        needsDisplay = true
        highlighted = selected
    }

    private var highlighted = false
    override func draw(_ dirtyRect: NSRect) {
        if highlighted {
            NSColor.controlAccentColor.withAlphaComponent(0.22).setFill()
            NSBezierPath(roundedRect: bounds, xRadius: 7, yRadius: 7).fill()
        }
    }
}

@main @MainActor
final class Picker: NSPanel, NSWindowDelegate, NSSearchFieldDelegate {
    private static let width: CGFloat = 660
    private static let maxHeight: CGFloat = 520
    private let search = NSSearchField()
    private let status = NSTextField(labelWithString: "")
    private let message = NSTextField(labelWithString: "")
    private let actions = NSTextField(labelWithString: "")
    private let rows = (0..<PickerModel.capacity).map { _ in MeetingLine(frame: .zero) }
    private let headings = (0..<2).map { _ in NSTextField(labelWithString: "") }
    private let detail = NSTextField(labelWithString: "")
    private let divider = NSBox()
    private let form = (0..<6).map { _ in NSTextField() }
    private let prompt = NSTextField(wrappingLabelWithString: "")
    private let result = NSTextField(wrappingLabelWithString: "")
    private var preparing = false
    private var model = PickerModel()
    private var awaitingFocus: ContinuousClock.Instant?
    private var lastUse = ContinuousClock.now
    private var snapshot: PickerSnapshot?

    static func main() {
        guard CommandLine.arguments.count == 1, PickerStart() == 1 else { exit(1) }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let panel = Picker(contentRect: NSRect(x: 0, y: 0, width: width, height: maxHeight),
                           styleMask: [.titled, .fullSizeContentView], backing: .buffered, defer: false)
        panel.setup()
        withExtendedLifetime(panel) { app.run() }
    }

    override var canBecomeKey: Bool { true }

    private func setup() {
        delegate = self
        isFloatingPanel = true
        hidesOnDeactivate = false
        collectionBehavior = [.moveToActiveSpace, .fullScreenAuxiliary]
        titleVisibility = .hidden
        titlebarAppearsTransparent = true
        contentView = PickerContent(frame: NSRect(origin: .zero, size: frame.size))
        search.placeholderString = "Search meetings by title, date or ID"
        search.delegate = self
        search.font = .systemFont(ofSize: 16)
        search.controlSize = .large
        divider.boxType = .separator
        for field in headings + [status, detail, actions, message] {
            field.font = .systemFont(ofSize: 12, weight: .medium)
            field.textColor = .secondaryLabelColor
        }
        for field in [prompt, result, actions, message, status] {
            field.maximumNumberOfLines = 0
            field.cell?.wraps = true
        }
        for view: NSView in [search, status, detail, prompt, result, actions, message, divider] {
            contentView?.addSubview(view)
        }
        for view in rows { contentView?.addSubview(view) }
        for view in headings { contentView?.addSubview(view) }
        let hints = ["Title", "Date, YYYY-MM-DD", "Time, HH:MM", "Zone, e.g. America/New_York",
                     "Duration, e.g. 45m", "Agenda, optional"]
        for (i, field) in form.enumerated() {
            field.placeholderString = hints[i]
            field.delegate = self
            field.font = .systemFont(ofSize: 14)
            field.nextKeyView = form[(i + 1) % form.count]
            field.isHidden = true
            contentView?.addSubview(field)
        }
        let center = NSWorkspace.shared.notificationCenter
        center.addObserver(self, selector: #selector(dismissPicker), name: NSWorkspace.willSleepNotification, object: nil)
        center.addObserver(self, selector: #selector(dismissPicker), name: NSWorkspace.didWakeNotification, object: nil)
        RunLoop.main.add(Timer(timeInterval: 0.15, target: self, selector: #selector(tick), userInfo: nil, repeats: true), forMode: .common)
    }

    @objc private func tick() {
        let now = ContinuousClock.now
        if PickerRaise() == 1 {
            snapshot = nil
            clearForm()
            search.abortEditing()
            search.stringValue = ""
            awaitingFocus = now
            setContentSize(NSSize(width: Self.width, height: Self.maxHeight))
            center()
            NSApp.activate(ignoringOtherApps: true)
            makeKeyAndOrderFront(nil)
            apply(model.activate())
        }
        if let since = awaitingFocus {
            if isKeyWindow && isVisible && search.currentEditor() != nil {
                PickerAck(1)
                awaitingFocus = nil
            } else if now - since > .seconds(1) {
                dismissPicker()
            } else if isKeyWindow { makeFirstResponder(search) }
        }
        guard isVisible else {
            if now - lastUse > .seconds(60) && PickerPending() == 0 { NSApp.terminate(nil) }
            return
        }
        lastUse = now
        let raw = PickerTick()!
        defer { free(raw) }
        guard let next = try? JSONDecoder().decode(PickerSnapshot.self, from: Data(bytes: raw, count: strlen(raw))) else {
            dismissPicker()
            return
        }
        let wasReviewing = reviewing
        snapshot = next
        model.refresh(next)
        render()
        if wasReviewing && !reviewing && !preparing { makeFirstResponder(search) }
    }

    private func render() {
        guard let snapshot else { return }
        let idle = snapshot.Status == "idle"
        status.stringValue = idle ? "Idle" : "Recorder: " + snapshot.Status
        status.textColor = idle ? .secondaryLabelColor : .labelColor
        message.stringValue = [snapshot.History.Status, snapshot.Delivery, snapshot.Navigation]
            .filter { !$0.isEmpty }.joined(separator: "   ")
        result.stringValue = snapshot.Result
        detail.stringValue = ""
        let stopping = model.stopTarget != nil
        let reviewing = stopping || snapshot.Ticket != 0
        search.isEnabled = !preparing && !reviewing
        for field in form { field.isHidden = !preparing || reviewing }
        prompt.isHidden = !reviewing
        prompt.stringValue = stopping ? "Stop this writer?\n" + snapshot.Status : snapshot.Prompt
        let stop = snapshot.Stop != 0 ? "   ⌘S: Stop" : ""
        for view in rows { view.isHidden = true }
        for view in headings { view.isHidden = true }

        // Lay out from the top so filtering never moves the search field.
        let width = Self.width - 40
        var y: CGFloat = 24
        func place(_ view: NSView, height: CGFloat, inset: CGFloat = 20) {
            view.frame = NSRect(x: inset, y: y, width: Self.width - 2 * inset, height: height)
            y += height
        }
        func text(_ field: NSTextField, gap: CGFloat = 8) {
            field.isHidden = field.stringValue.isEmpty
            guard !field.isHidden else { return }
            y += gap
            let limit = NSSize(width: width, height: .greatestFiniteMagnitude)
            place(field, height: ceil(field.cell?.cellSize(forBounds: NSRect(origin: .zero, size: limit)).height ?? 20))
        }
        search.frame = NSRect(x: 18, y: y, width: width - (idle ? 54 : 0), height: 32)
        status.alignment = idle ? .right : .left
        if idle { status.frame = NSRect(x: Self.width - 70, y: y + 8, width: 50, height: 18) }
        y += 32
        if !idle { text(status) }
        defer {
            text(detail)
            text(message)
            text(result)
            y += 12
            place(divider, height: 1, inset: 0)
            text(actions, gap: 11)
            let height = y + 13
            if frame.height != height {
                var next = frame
                next.origin.y = frame.maxY - height
                next.size.height = height
                setFrame(Self.fit(next, inside: screen?.visibleFrame), display: true)
            }
        }
        if reviewing {
            text(prompt, gap: 16)
            actions.stringValue = "⌘Y Confirm     Esc Cancel" + (stopping ? "" : stop)
            return
        }
        if preparing {
            for field in form { y += 8; place(field, height: 25) }
            actions.stringValue = (snapshot.Busy ? "Checking preparation" : "Tab Next field     ⌘P Review preparation") + "     Esc Cancel" + stop
            return
        }
        var previous = ""
        var headingIndex = 0
        for (i, row) in model.visibleRows.enumerated() {
            let group = model.group(row)
            if group != previous {
                let heading = headings[headingIndex]
                headingIndex += 1
                heading.stringValue = group
                heading.isHidden = false
                y += 13
                place(heading, height: 18)
                y += 4
                previous = group
            }
            place(rows[i], height: 34, inset: 12)
            rows[i].show(row, hint: model.identifierHint(row), selected: row.ID == model.selected)
        }
        if model.rows.isEmpty && snapshot.History.Status.isEmpty {
            detail.stringValue = search.stringValue.isEmpty ? "No meetings" : "No matches"
        } else if let inspected = model.inspected {
            detail.stringValue = "Meeting ID   " + inspected.ID
        }
        actions.stringValue = model.rows.isEmpty ? "" : "↑↓ Navigate     Return Inspect"
        if model.inspected != nil {
            actions.stringValue = snapshot.Navigation == "Opening notes" ? "" : "⌘O Open notes"
        }
        if snapshot.Actions {
            if model.canRecord { actions.stringValue += "   ⌘R: Record this meeting" }
            if !snapshot.Busy {
                actions.stringValue += snapshot.Pending ? "   ⌘P: Retry Prepare" : "   ⌘P: Prepare"
            }
            if model.canStart { actions.stringValue += "   ⌘K: Quick recording" }
            actions.stringValue += stop
        }
        actions.stringValue += "     Esc Dismiss"
    }

    static func fit(_ frame: NSRect, inside visible: NSRect?) -> NSRect {
        guard let visible, frame.minY < visible.minY else { return frame }
        var next = frame
        next.origin.y = min(visible.minY, visible.maxY - frame.height)
        return next
    }

    private func apply(_ effect: PickerModel.Effect?) {
        switch effect {
        case .focusFilter: makeFirstResponder(search)
        case .dismiss: dismissPicker()
        case .open(let row):
            row.ID.withCString { id in row.Revision.withCString { revision in
                PickerOpen(UnsafeMutablePointer(mutating: id), UnsafeMutablePointer(mutating: revision))
            }}
        case nil: break
        }
        render()
    }

    private func clearForm() {
        preparing = false
        for field in form { field.abortEditing(); field.stringValue = ""; field.isHidden = true }
        search.isEnabled = true
    }

    private func send(_ request: PickerModel.Request) {
        guard let data = try? JSONEncoder().encode(request) else { return }
        String(decoding: data, as: UTF8.self).withCString { PickerAction(UnsafeMutablePointer(mutating: $0)) }
    }

    private var reviewing: Bool { model.stopTarget != nil || (snapshot?.Ticket ?? 0) != 0 }

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if isVisible && isKeyWindow && event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command {
            switch event.charactersIgnoringModifiers {
            case "q": NSApp.terminate(nil); return true
            case "o" where !preparing && !reviewing:
                guard !event.isARepeat, snapshot?.Navigation != "Opening notes", model.inspected != nil else { return true }
                send(.init(Kind: "cancel"))
                apply(model.press(.open, repeated: event.isARepeat)); return true
            case "p" where snapshot?.Actions == true && !reviewing:
                guard !event.isARepeat, snapshot?.Busy == false else { return true }
                if snapshot?.Pending == true {
                    send(.init(Kind: "retry"))
                } else if preparing {
                    makeFirstResponder(nil)
                    send(.init(Kind: "prepare", Title: form[0].stringValue, Date: form[1].stringValue,
                               Clock: form[2].stringValue, Zone: form[3].stringValue,
                               Duration: form[4].stringValue, Agenda: form[5].stringValue))
                } else {
                    send(.init(Kind: "cancel"))
                    preparing = true
                    render()
                    makeFirstResponder(form[0])
                }
                return true
            case "k", "r", "s", "y":
                let key = event.charactersIgnoringModifiers ?? ""
                if preparing && key != "s" && key != "y" { return true }
                if let request = model.action(key, repeated: event.isARepeat) {
                    if request.Kind == "confirm" { clearForm() }
                    send(request)
                    render()
                    if !reviewing { makeFirstResponder(preparing ? form[0] : search) }
                }
                return true
            default: break
            }
        }
        return super.performKeyEquivalent(with: event)
    }

    override func sendEvent(_ event: NSEvent) {
        if isVisible && isKeyWindow && event.type == .keyDown && (firstResponder as? NSTextView)?.hasMarkedText() != true {
            let keys: [UInt16: PickerModel.Key] = [125: .down, 126: .up, 36: .enter, 76: .enter, 53: .escape]
            if let key = keys[event.keyCode], key == .escape || (!preparing && !reviewing) {
                if event.isARepeat && key == .enter { return }
                send(.init(Kind: "cancel"))
                apply(model.press(key, repeated: event.isARepeat)); return
            }
        }
        super.sendEvent(event)
    }

    func searchFieldDidEndSearching(_ sender: NSSearchField) {
        // The native clear button can end a search without a text-change notification.
        guard sender.stringValue.isEmpty, sender.isEnabled, snapshot != nil else { return }
        updateFilter()
    }

    func controlTextDidChange(_ notification: Notification) {
        updateFilter()
    }

    private func updateFilter() {
        send(.init(Kind: "cancel"))
        model.filter(search.stringValue)
        render()
    }
    func windowDidResignKey(_ notification: Notification) { dismissPicker() }
    @objc private func dismissPicker() {
        if awaitingFocus != nil { PickerAck(0); awaitingFocus = nil }
        orderOut(nil)
        clearForm()
        model = PickerModel()
        snapshot = nil
        PickerReset()
    }
}
