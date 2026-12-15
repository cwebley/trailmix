import AppKit

@main @MainActor
final class TrailMixMenu: NSObject, NSMenuDelegate {
    private let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.variableLength)
    private let menu = NSMenu()
    private let idleIcon = NSImage(systemSymbolName: "waveform", accessibilityDescription: "TrailMix idle")
    private var selection = MenuSelection()
    private var sleeping = false
    private var tracking = false
    private var info: [NSMenuItem] = []
    private var stopItem = NSMenuItem()
    private var history: [NSMenuItem] = []

    static func main() {
        let cli = Bundle.main.bundleURL.deletingLastPathComponent().appendingPathComponent("trailmix").path
        guard CommandLine.arguments.count == 1,
              cli.withCString({ TMStart(UnsafeMutablePointer(mutating: $0)) }) == 1 else {
            FileHandle.standardError.write(Data("TrailMix Menu already running or home unavailable.\n".utf8))
            exit(1)
        }
        let app = NSApplication.shared
        app.setActivationPolicy(.accessory)
        let observer = TrailMixMenu()
        observer.setup()
        withExtendedLifetime(observer) { app.run() }
    }

    private func row(_ title: String, _ action: Selector? = nil, key: String = "") -> NSMenuItem {
        let row = NSMenuItem(title: title, action: action, keyEquivalent: key)
        row.target = self
        row.isEnabled = action != nil
        menu.addItem(row)
        return row
    }

    private func setup() {
        menu.autoenablesItems = false
        menu.delegate = self
        info = (0..<8).map { _ in row("") }
        stopItem = row(MenuSelection.Action.stop.rawValue, #selector(stopRecording))
        for heading in ["Recent", "Upcoming"] {
            menu.addItem(.separator())
            _ = row(heading)
            history += (0..<3).map { _ in row("", #selector(openNotes)) }
        }
        info.append(row(""))
        menu.addItem(.separator())
        _ = row(MenuSelection.Action.hide.rawValue, #selector(hideBriefly))
        _ = row(MenuSelection.Action.quit.rawValue, #selector(quit), key: MenuSelection.Action.quit.key)
        item.isVisible = true // A temporary hide never survives restart.
        item.menu = menu
        let center = NSWorkspace.shared.notificationCenter
        center.addObserver(self, selector: #selector(sleep), name: NSWorkspace.willSleepNotification, object: nil)
        center.addObserver(self, selector: #selector(wake), name: NSWorkspace.didWakeNotification, object: nil)
        // Keep status and expiry running during menu tracking.
        RunLoop.main.add(Timer(timeInterval: 0.25, target: self, selector: #selector(tick), userInfo: nil, repeats: true), forMode: .common)
        tick()
    }

    func menuWillOpen(_ menu: NSMenu) { tracking = true; refresh(expand: true) }
    func menuDidClose(_ menu: NSMenu) { tracking = false }
    @objc private func tick() { if !sleeping { refresh(expand: false) } }

    private func refresh(expand: Bool) {
        let raw = TMTick(expand ? 1 : 0)!
        defer { free(raw) }
        guard let view = try? JSONDecoder().decode(MenuSnapshot.self, from: Data(bytes: raw, count: strlen(raw))) else {
            invalidate()
            return
        }
        let icon = view.Label == "idle" ? idleIcon : nil
        item.button?.image = icon
        item.button?.title = icon == nil ? view.Label : ""
        item.button?.setAccessibilityLabel("TrailMix " + view.Label)
        guard tracking else { return }
        if expand { selection.begin(view.Stop) }
        let token = selection.update(view.Stop)
        stopItem.representedObject = token
        stopItem.isEnabled = token != nil
        var lines = [view.Summary] + view.Details + [view.Failure, view.Delivery, view.Notice, view.Navigation, view.History.Status]
        lines.removeAll(where: \.isEmpty)
        for (i, line) in info.enumerated() {
            line.title = i < lines.count ? lines[i] : ""
            line.isHidden = line.title.isEmpty
        }
        for (i, entry) in history.enumerated() {
            let group = (i < 3 ? view.History.Recent : view.History.Upcoming) ?? []
            let meeting = i % 3 < group.count ? group[i % 3] : nil
            entry.isHidden = meeting == nil && i % 3 != 0
            entry.isEnabled = meeting != nil
            entry.title = meeting.map { view.History.title(for: $0) } ?? "None listed"
            entry.toolTip = meeting.map { MenuSelection.Action.open.rawValue + ": " + $0.Label }
            entry.setAccessibilityLabel(entry.toolTip ?? entry.title)
            entry.representedObject = meeting?.ID
        }
    }

    @objc private func stopRecording(_ sender: NSMenuItem) {
        if let token = sender.representedObject as? UInt64 { TMStop(token) }
    }
    @objc private func openNotes(_ sender: NSMenuItem) {
        if let id = sender.representedObject as? String {
            id.withCString { TMOpen(UnsafeMutablePointer(mutating: $0)) }
        }
    }
    private func invalidate() {
        TMReset()
        selection.begin(0)
        menu.cancelTracking()
        item.button?.image = nil
        item.button?.title = "unknown"
        item.button?.setAccessibilityLabel("TrailMix unknown")
    }
    @objc private func sleep() { sleeping = true; invalidate() }
    @objc private func wake() { sleeping = false; invalidate(); tick() }
    @objc private func hideBriefly() {
        item.isVisible = false
        Task { try? await Task.sleep(for: .seconds(60)); item.isVisible = true }
    }
    @objc private func quit() { NSApp.terminate(nil) }
}
