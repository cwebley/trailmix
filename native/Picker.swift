import AppKit

@main @MainActor
final class Picker: NSPanel, NSWindowDelegate, NSTextFieldDelegate {
    private let search = NSTextField()
    private let status = NSTextField(labelWithString: "")
    private let message = NSTextField(labelWithString: "")
    private let actions = NSTextField(labelWithString: "")
    private let labels = (0..<9).map { _ in NSTextField(labelWithString: "") }
    private var model = PickerModel()
    private var awaitingFocus: ContinuousClock.Instant?
    private var lastUse = ContinuousClock.now
    private var snapshot: PickerSnapshot?

    static func main() {
        guard CommandLine.arguments.count == 1, PickerStart() == 1 else { exit(1) }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let panel = Picker(contentRect: NSRect(x: 0, y: 0, width: 800, height: 440),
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
            field.frame = NSRect(x: 20, y: 386 - i * 31, width: 760, height: 25)
            field.font = .systemFont(ofSize: 14)
            field.lineBreakMode = .byTruncatingTail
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
            if now - lastUse > .seconds(60) { NSApp.terminate(nil) }
            return
        }
        lastUse = now
        let raw = PickerTick()!
        defer { free(raw) }
        guard let next = try? JSONDecoder().decode(PickerSnapshot.self, from: Data(bytes: raw, count: strlen(raw))) else {
            dismissPicker()
            return
        }
        snapshot = next
        model.refresh(next)
        render()
    }

    private func render() {
        guard let snapshot else { return }
        status.stringValue = "Recorder: \(snapshot.Status)     \(snapshot.History.Status)"
        message.stringValue = snapshot.Navigation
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
        actions.stringValue = (model.inspected == nil ? "↑ ↓ Select     Return: Inspect actions" : "⌘O: Open selected notes") + "     Esc: Dismiss     ⌘Q: Quit picker"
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

    override func performKeyEquivalent(with event: NSEvent) -> Bool {
        if isKeyWindow && event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command {
            switch event.charactersIgnoringModifiers {
            case "q": NSApp.terminate(nil); return true
            case "o": apply(model.press(.open, repeated: event.isARepeat)); return true
            default: break
            }
        }
        return super.performKeyEquivalent(with: event)
    }

    override func sendEvent(_ event: NSEvent) {
        if isKeyWindow && event.type == .keyDown && (search.currentEditor() as? NSTextView)?.hasMarkedText() != true {
            let keys: [UInt16: PickerModel.Key] = [125: .down, 126: .up, 36: .enter, 76: .enter, 53: .escape]
            if let key = keys[event.keyCode] { apply(model.press(key, repeated: event.isARepeat)); return }
        }
        super.sendEvent(event)
    }

    func controlTextDidChange(_ notification: Notification) { model.filter(search.stringValue); render() }
    func windowDidResignKey(_ notification: Notification) { dismissPicker() }
    @objc private func dismissPicker() {
        if awaitingFocus != nil { PickerAck(0); awaitingFocus = nil }
        orderOut(nil)
        model = PickerModel()
        snapshot = nil
        PickerReset()
    }
}
