import AVFoundation
import Network
import UIKit
import UserNotifications
import WebKit

@main
final class AppDelegate: UIResponder, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    var window: UIWindow?
    let screen = Screen()
    private var work = UIBackgroundTaskIdentifier.invalid
    private let cover = UIView()

    func application(_ app: UIApplication, didFinishLaunchingWithOptions o: [UIApplication.LaunchOptionsKey: Any]?) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        window = UIWindow(frame: UIScreen.main.bounds)
        window?.rootViewController = screen
        window?.makeKeyAndVisible()
        cover.backgroundColor = UIColor(named: "Launch")
        return true
    }

    func application(_ app: UIApplication, open url: URL, options: [UIApplication.OpenURLOptionsKey: Any] = [:]) -> Bool { screen.invited(url.absoluteString); return true }

    // What is on screen stays out of the app switcher's pictures.
    func applicationWillResignActive(_ app: UIApplication) { cover.frame = window?.bounds ?? .zero; window?.addSubview(cover) }
    func applicationDidBecomeActive(_ app: UIApplication) { cover.removeFromSuperview() }

    // iOS allows about half a minute more, enough to finish sending. Then it stops us until the app is opened again.
    func applicationDidEnterBackground(_ app: UIApplication) {
        work = app.beginBackgroundTask { app.endBackgroundTask(self.work); self.work = .invalid }
    }
    func applicationWillEnterForeground(_ app: UIApplication) {
        if work != .invalid { app.endBackgroundTask(work); work = .invalid }
        Core.shared.tell(["t": "wake"])
        UNUserNotificationCenter.current().removeAllDeliveredNotifications()
    }

    func userNotificationCenter(_ c: UNUserNotificationCenter, willPresent n: UNNotification, withCompletionHandler done: @escaping (UNNotificationPresentationOptions) -> Void) { done([.banner, .sound]) }
    func userNotificationCenter(_ c: UNUserNotificationCenter, didReceive r: UNNotificationResponse, withCompletionHandler done: @escaping () -> Void) {
        if r.notification.request.content.userInfo["calendar"] != nil { screen.calendar() }
        done()
    }
}

/// Shows assets/ui in a web view that can reach nothing but files inside the app, and does what only the phone can.
final class Screen: UIViewController, WKUIDelegate, WKNavigationDelegate, WKScriptMessageHandler, WKURLSchemeHandler {
    @objc private dynamic var web: WKWebView!
    private var vault: WKWebView?
    private var vaultOwner = "", vaultReady = false, vaultQueue: [String] = []
    private var ready = false, invite: String?, wantsCalendar = false, light = false
    private let sound = Sound()
    private let ble = BLE { line in DispatchQueue.main.async { Core.shared.tell(["t": "radio", "a": line]) } }
    private let paths = NWPathMonitor()
    private var online = true
    private static let types = ["html": "text/html", "css": "text/css", "js": "text/javascript", "svg": "image/svg+xml", "woff2": "font/woff2"]

    override var preferredStatusBarStyle: UIStatusBarStyle { light ? .darkContent : .lightContent }

    override func viewDidLoad() {
        super.viewDidLoad()
        view.backgroundColor = UIColor(named: "Launch")
        Core.shared.heard = { [weak self] in self?.heard($0) }
        if let problem = Core.shared.start() {
            let l = UILabel(frame: view.bounds.insetBy(dx: 30, dy: 60))
            l.numberOfLines = 0
            l.textColor = .white
            l.text = "Strata could not start.\n\n" + problem
            view.addSubview(l)
            return
        }
        paths.pathUpdateHandler = { [weak self] p in DispatchQueue.main.async {
            guard let self = self, self.online != (p.status == .satisfied) else { return }
            self.online = p.status == .satisfied
            Core.shared.tell(["t": "online", "a": self.online ? "1" : "0"])
        } }
        paths.start(queue: .main)
        // A web page can only wait for an answer from outside in prompt(), so that is what carries Native.call.
        web = page("window.Native = { call: function (m, a, b) { return prompt('strata', JSON.stringify([m, a, b])); } };")
        web.translatesAutoresizingMaskIntoConstraints = false
        view.addSubview(web)
        NSLayoutConstraint.activate([web.topAnchor.constraint(equalTo: view.safeAreaLayoutGuide.topAnchor), web.leadingAnchor.constraint(equalTo: view.leadingAnchor),
            web.trailingAnchor.constraint(equalTo: view.trailingAnchor), web.bottomAnchor.constraint(equalTo: view.keyboardLayoutGuide.topAnchor)])
        web.load(URLRequest(url: URL(string: "strata-ui://app/index.html")!))
        UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in }
    }

    private func page(_ script: String) -> WKWebView {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent()
        c.setURLSchemeHandler(self, forURLScheme: "strata-ui")
        c.allowsInlineMediaPlayback = true
        c.mediaTypesRequiringUserActionForPlayback = []
        c.userContentController.addUserScript(WKUserScript(source: script, injectionTime: .atDocumentStart, forMainFrameOnly: true))
        let w = WKWebView(frame: .zero, configuration: c)
        w.uiDelegate = self
        w.navigationDelegate = self
        w.isOpaque = false
        w.backgroundColor = .clear
        w.scrollView.isScrollEnabled = false
        w.scrollView.contentInsetAdjustmentBehavior = .never
        w.allowsLinkPreview = false
        #if DEBUG
        w.isInspectable = true
        #endif
        return w
    }

    // ---- files for the pages ----

    func webView(_ w: WKWebView, start task: WKURLSchemeTask) {
        let url = task.request.url!, path = String(url.path.dropFirst())
        let isVault = url.host == "vault"
        guard isVault == (w === vault) else { refuse(task); return }
        if !isVault, ["blob/", "thumb/", "face/"].contains(where: path.hasPrefix) {
            alive.insert(ObjectIdentifier(task))
            Core.shared.ask(["t": "picture", "a": path]) { [weak self] m in
                guard let self = self, self.alive.remove(ObjectIdentifier(task)) != nil else { return }
                if let kind = m["kind"] as? String, !kind.isEmpty, let d = Data(base64Encoded: m["a"] as? String ?? "") { self.give(task, kind, d) } else { self.refuse(task) }
            }
            return
        }
        guard path.range(of: "^[a-z0-9.-]+$", options: .regularExpression) != nil, let type = Screen.types[(path as NSString).pathExtension],
              let d = try? Data(contentsOf: Bundle.main.bundleURL.appendingPathComponent(isVault ? "vault" : "ui").appendingPathComponent(path)) else { refuse(task); return }
        give(task, type, d)
    }
    private var alive = Set<ObjectIdentifier>()
    func webView(_ w: WKWebView, stop task: WKURLSchemeTask) { alive.remove(ObjectIdentifier(task)) }
    private func give(_ t: WKURLSchemeTask, _ type: String, _ d: Data, _ status: Int = 200) {
        t.didReceive(HTTPURLResponse(url: t.request.url!, statusCode: status, httpVersion: "HTTP/1.1", headerFields: ["Content-Type": type, "Content-Length": "\(d.count)"])!)
        t.didReceive(d)
        t.didFinish()
    }
    private func refuse(_ t: WKURLSchemeTask) { give(t, "text/plain", Data(), 404) }

    func webView(_ w: WKWebView, decidePolicyFor a: WKNavigationAction, decisionHandler: @escaping (WKNavigationActionPolicy) -> Void) { decisionHandler(a.request.url?.scheme == "strata-ui" ? .allow : .cancel) }

    func webView(_ w: WKWebView, didFinish n: WKNavigation!) {
        if w === vault { vaultReady = true; vaultQueue.forEach { w.evaluateJavaScript($0) }; vaultQueue = []; return }
        ready = true
        openWaiting()
        #if DEBUG
        Smoke.run(self)
        #endif
    }

    func webView(_ w: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?, initiatedByFrame f: WKFrameInfo, completionHandler: @escaping (String?) -> Void) {
        guard w === web, prompt == "strata", let d = defaultText?.data(using: .utf8), let q = (try? JSONSerialization.jsonObject(with: d)) as? [String], q.count == 3 else { completionHandler("{}"); return }
        if q[0] == "tune" {
            let d = Tunes.file(q[1]).flatMap { try? Data(contentsOf: $0) }
            completionHandler(d.map { "{\"data\":\"\($0.base64EncodedString())\"}" } ?? "{}")
            return
        }
        Core.shared.ask(["t": "call", "m": q[0], "a": q[1], "b": q[2]]) { completionHandler($0["a"] as? String ?? "{}") }
    }

    func webView(_ w: WKWebView, requestMediaCapturePermissionFor o: WKSecurityOrigin, initiatedByFrame f: WKFrameInfo, type: WKMediaCaptureType, decisionHandler: @escaping (WKPermissionDecision) -> Void) { decisionHandler(w === web && o.protocol == "strata-ui" ? .grant : .deny) }

    // If iOS throws the page away to save memory, draw it again.
    func webViewWebContentProcessDidTerminate(_ w: WKWebView) { if w === vault { vault?.removeFromSuperview(); vault = nil } else { ready = false; w.reload() } }

    // ---- what the core asks for ----

    func run(_ script: String) { if ready { web.evaluateJavaScript(script + ";0") } }
    private func say(_ text: String) { run("app.say(\(literal(text)))") }
    private func literal(_ s: String) -> String { String(data: try! JSONSerialization.data(withJSONObject: s, options: .fragmentsAllowed), encoding: .utf8)!.replacingOccurrences(of: "\u{2028}", with: "\\u2028").replacingOccurrences(of: "\u{2029}", with: "\\u2029") }
    func invited(_ s: String) { invite = s; openWaiting() }
    func calendar() { wantsCalendar = true; openWaiting() }
    private func openWaiting() {
        guard ready else { return }
        if let i = invite { run("app.open(\(literal(i)))"); invite = nil }
        if wantsCalendar { run("app.calendar()"); wantsCalendar = false }
    }

    private func heard(_ m: [String: Any]) {
        let text = m["text"] as? String ?? ""
        switch m["t"] as! String {
        case "changed":
            run("app.changed()")
            UNUserNotificationCenter.current().setBadgeCount(m["unread"] as? Int ?? 0)
        case "line":
            run("app.changed()")
            if m["talking"] as? Bool == true { sound.talk() } else if m["ringing"] as? Bool == true { sound.stop(); sound.ring(true, m["ring"] as? String ?? ""); if UIApplication.shared.applicationState != .active { notify("Incoming call", "Open Strata to answer", false) } } else { sound.stop() }
            UIDevice.current.isProximityMonitoringEnabled = m["talking"] as? Bool == true
        case "play": if let d = Data(base64Encoded: m["a"] as? String ?? "") { sound.play(d) }
        case "radio": ble.hear(m["a"] as? String ?? "")
        case "askBluetooth": UIApplication.shared.open(URL(string: UIApplication.openSettingsURLString)!)
        case "speaker": sound.speaker(m["on"] as? Bool == true)
        case "news": if UIApplication.shared.applicationState != .active { notify(m["title"] as? String ?? "", text, m["calendar"] != nil, tune: m["sound"] as? String ?? "") }
        case "reminders": plan(m["list"] as? [[String: Any]] ?? [], m["sound"] as? String ?? "")
        case "push": run(m["script"] as? String ?? "")
        case "copy": UIPasteboard.general.string = text
        case "share": offer([text])
        case "shareApp": offer([URL(string: "https://github.com/TheGhettoBirdTTV/Stratus/releases")!])
        // Apple lets no app install anything, so this can only say that there is a new version, and show where it is.
        case "updateReady": if UIApplication.shared.applicationState != .active { notify("There is a new version of Strata", "Open Strata to see how to get it", false) }
        case "install": UIApplication.shared.open(URL(string: "https://github.com/TheGhettoBirdTTV/Stratus/releases/latest")!)
        case "look":
            view.backgroundColor = color(m["color"] as? String ?? "")
            light = m["light"] as? Bool == true
            setNeedsStatusBarAppearanceUpdate()
        case "icon":
            let n = m["name"] as? String ?? "", new = n == "geode" ? nil : n
            if ["geode", "pebble", "overlap"].contains(n), UIApplication.shared.alternateIconName != new { UIApplication.shared.setAlternateIconName(new) }
        case "camera", "mic":
            let t = m["t"] as! String
            AVCaptureDevice.requestAccess(for: t == "mic" ? .audio : .video) { yes in DispatchQueue.main.async { self.run("app.\(t)(\(yes))") } }
        case "withMic":
            let id = m["id"] as? String ?? ""
            AVCaptureDevice.requestAccess(for: .audio) { yes in DispatchQueue.main.async {
                Core.shared.tell(["t": "answer", "id": id, "a": yes ? "1" : ""])
                if !yes { self.say("Strata needs the microphone for calls. You can allow it in your iPhone's settings.") }
            } }
        case "save": save(m)
        case "confirm":
            let id = m["id"] as? String ?? ""
            Keys.wallet(m["who"] as? String ?? "", why: (m["detail"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? m["why"] as? String ?? "", fresh: m["fresh"] as? Bool == true) { Core.shared.tell(["t": "answer", "id": id, "a": $0, "b": $1]) }
        case "engine": engine(m)
        default: break
        }
    }

    private func color(_ s: String) -> UIColor {
        guard s.count == 7, let v = Int(s.dropFirst(), radix: 16) else { return .black }
        return UIColor(red: CGFloat(v >> 16) / 255, green: CGFloat(v >> 8 & 255) / 255, blue: CGFloat(v & 255) / 255, alpha: 1)
    }

    private func offer(_ items: [Any], then: @escaping () -> Void = {}) {
        let a = UIActivityViewController(activityItems: items, applicationActivities: nil)
        a.popoverPresentationController?.sourceView = view
        a.popoverPresentationController?.sourceRect = CGRect(x: view.bounds.midX, y: view.bounds.maxY - 80, width: 1, height: 1)
        a.completionWithItemsHandler = { _, _, _, _ in then() }
        present(a, animated: true)
    }

    private func save(_ m: [String: Any]) {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let to = dir.appendingPathComponent(m["name"] as? String ?? "file")
        Core.shared.ask(["t": "save", "who": m["who"] ?? "", "a": m["blob"] ?? "", "b": to.path]) { r in
            guard r["ok"] as? Bool == true else { try? FileManager.default.removeItem(at: dir); self.say("It could not be saved."); return }
            self.offer([to]) { try? FileManager.default.removeItem(at: dir) }
        }
    }

    // ---- notifications: they never say who or what ----

    private func notify(_ title: String, _ text: String, _ calendar: Bool, at: Date? = nil, id: String = UUID().uuidString, tune: String = "") {
        let c = UNMutableNotificationContent()
        c.title = title
        c.body = text
        c.sound = Tunes.notification(tune)
        if calendar { c.userInfo = ["calendar": 1] }
        let when = at.map { UNTimeIntervalNotificationTrigger(timeInterval: max(1, $0.timeIntervalSinceNow), repeats: false) }
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: id, content: c, trigger: when))
    }

    /// iOS shows these by itself, so they arrive even when Strata is not running. It keeps 64 at most; the soonest matter.
    private func plan(_ list: [[String: Any]], _ tune: String) {
        UNUserNotificationCenter.current().removeAllPendingNotificationRequests()
        for (i, r) in list.sorted(by: { ($0["at"] as? Double ?? 0) < ($1["at"] as? Double ?? 0) }).prefix(60).enumerated() {
            notify(r["text"] as? String ?? "", "Open Strata to see it", true, at: Date(timeIntervalSince1970: (r["at"] as? Double ?? 0) / 1000), id: "plan\(i)", tune: tune)
        }
    }

    // ---- the wallet: its engine has a page of its own, which the screens cannot reach ----

    private func engine(_ m: [String: Any]) {
        let who = m["who"] as? String ?? ""
        if vault != nil, vaultOwner != who { vault?.removeFromSuperview(); vault = nil }
        if vault == nil {
            let v = page("window.Vault = { http: function (i, u, m, b) { webkit.messageHandlers.vault.postMessage(['http', i, u, m, b || '']); }, done: function (i, r, p) { webkit.messageHandlers.vault.postMessage(['done', i, r, p || '']); } };")
            v.configuration.userContentController.add(self, name: "vault")
            vault = v
            vaultOwner = who
            vaultReady = false
            vaultQueue = []
            v.frame = CGRect(x: 0, y: 0, width: 1, height: 1)
            v.alpha = 0.01  // pages that are not in a window are put to sleep
            view.insertSubview(v, at: 0)
            v.load(URLRequest(url: URL(string: "strata-ui://vault/index.html")!))
        }
        inVault("vault.run(" + ["id", "op", "args", "phrase"].map { literal(m[$0] as? String ?? "") }.joined(separator: ",") + ")")
    }
    private func inVault(_ s: String) { if vaultReady { vault?.evaluateJavaScript(s + ";0") } else { vaultQueue.append(s + ";0") } }

    func userContentController(_ c: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.webView === vault, let q = message.body as? [String], q.count >= 4 else { return }
        if q[0] == "done" { Core.shared.tell(["t": "engineDone", "id": q[1], "a": q[2], "b": q[3]]); return }
        let from = vault
        Core.shared.ask(["t": "http", "who": vaultOwner, "m": q[3], "a": q[2], "b": q.count > 4 ? q[4] : ""]) { r in
            if from === self.vault { self.inVault("vault.answer(\(self.literal(q[1])),\(r["status"] as? Int ?? 0),\(self.literal(r["a"] as? String ?? "")))") }
        }
    }
}
