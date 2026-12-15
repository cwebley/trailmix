import AppKit

@main @MainActor
final class Picker: NSPanel, NSWindowDelegate, NSTextFieldDelegate {
    private let search = NSTextField()
    private let status = NSTextField(labelWithString: "")
    private let message = NSTextField(labelWithString: "")
    private let actions = NSTextField(labelWithString: "")
    private let labels = (0..<9).map { _ in NSTextField(labelWithString: "") }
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
        let panel = Picker(contentRect: NSRect(x: 0, y: 0, width: 800, height: 516),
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
        search.placeholderString = "Filter by title, date or meeting ID"
        search.delegate = self
        for (i, field) in ([status, search] + labels + [actions, message]).enumerated() {
            field.frame = NSRect(x: 20, y: 462 - i * 31, width: 760, height: 25)
            field.font = .systemFont(ofSize: 14)
            field.lineBreakMode = .byTruncatingTail
            contentView?.addSubview(field)
        }
        let hints = ["Title", "Date, YYYY-MM-DD", "Time, HH:MM", "Zone, e.g. America/New_York",
                     "Duration, e.g. 45m", "Agenda, optional"]
        for (i, field) in form.enumerated() {
            field.placeholderString = hints[i]
            field.delegate = self
            field.frame = labels[i].frame
            field.nextKeyView = form[(i + 1) % form.count]
            field.isHidden = true
            contentView?.addSubview(field)
        }
        prompt.frame = NSRect(x: 20, y: 135, width: 760, height: 265)
        result.frame = NSRect(x: 20, y: 8, width: 760, height: 74)
        for field in [prompt, result] {
            field.font = .systemFont(ofSize: 14)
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
        status.stringValue = "Recorder: \(snapshot.Status)     \(snapshot.History.Status)"
        message.stringValue = snapshot.Delivery + "   " + snapshot.Navigation
        result.stringValue = snapshot.Result
        let stopping = model.stopTarget != nil
        let reviewing = stopping || snapshot.Ticket != 0
        search.isEnabled = !preparing && !reviewing
        for field in form { field.isHidden = !preparing || reviewing }
        prompt.isHidden = !reviewing
        prompt.stringValue = stopping ? "Stop this writer?\n" + snapshot.Status : snapshot.Prompt
        let stop = snapshot.Stop != 0 ? "   ⌘S: Stop" : ""
        for field in labels { field.isHidden = reviewing || preparing }
        if reviewing {
            actions.stringValue = "⌘Y: Confirm     Esc: Cancel" + (stopping ? "" : stop)
            return
        }
        if preparing {
            actions.stringValue = "Tab: Next field     ⌘P: Review preparation     Esc: Cancel" + stop
            return
        }
        let first = max(0, min(model.rows.count - labels.count, model.index - 4))
        for (i, field) in labels.enumerated() {
            let pos = first + i
            guard pos < model.rows.count else {
                field.stringValue = i == 0 && snapshot.History.Status.isEmpty ? (search.stringValue.isEmpty ? "No meetings" : "No matches") : ""
                field.drawsBackground = false
                field.textColor = .secondaryLabelColor
                continue
            }
            let row = model.rows[pos]
            field.stringValue = "\(model.group(row))   \(row.ID)   \(row.Label)"
            field.drawsBackground = pos == model.index
            field.backgroundColor = .selectedContentBackgroundColor
            field.textColor = pos == model.index ? .alternateSelectedControlTextColor : .labelColor
        }
        actions.stringValue = model.inspected == nil ? "↑ ↓ Select   Return: Inspect" : "⌘O: Open"
        if snapshot.Actions {
            if model.inspected != nil { actions.stringValue += "   ⌘R: Record this meeting" }
            actions.stringValue += snapshot.Pending ? "   ⌘P: Retry Prepare" : "   ⌘P: Prepare"
            actions.stringValue += "   ⌘K: Quick recording" + stop
        }
        actions.stringValue += "   Esc: Dismiss"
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
        if isKeyWindow && event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command {
            switch event.charactersIgnoringModifiers {
            case "q": NSApp.terminate(nil); return true
            case "o" where !preparing && !reviewing:
                send(.init(Kind: "cancel"))
                apply(model.press(.open, repeated: event.isARepeat)); return true
            case "p" where snapshot?.Actions == true && !reviewing:
                guard !event.isARepeat else { return true }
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
        if isKeyWindow && event.type == .keyDown && (search.currentEditor() as? NSTextView)?.hasMarkedText() != true {
            let keys: [UInt16: PickerModel.Key] = [125: .down, 126: .up, 36: .enter, 76: .enter, 53: .escape]
            if let key = keys[event.keyCode], key == .escape || (!preparing && !reviewing) {
                send(.init(Kind: "cancel"))
                apply(model.press(key, repeated: event.isARepeat)); return
            }
        }
        super.sendEvent(event)
    }

    func controlTextDidChange(_ notification: Notification) {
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
