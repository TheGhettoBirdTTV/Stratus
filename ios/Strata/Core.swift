import Foundation
import LocalAuthentication
import Security

/// The core (native/net/core), running inside the app. Messages go both ways as small JSON objects.
final class Core {
    static let shared = Core()
    var heard: (([String: Any]) -> Void)?
    private var waiting: [String: ([String: Any]) -> Void] = [:]
    private var count = 0

    func start() -> String? {
        let dir = FileManager.default.urls(for: .applicationSupportDirectory, in: .userDomainMask)[0].appendingPathComponent("strata")
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true, attributes: [.protectionKey: FileProtectionType.completeUntilFirstUserAuthentication])
        var d = dir
        var keep = URLResourceValues()
        keep.isExcludedFromBackup = true  // its key never leaves this phone, so a copy would be useless
        try? d.setResourceValues(keep)
        guard let master = Keys.master() else { return "This iPhone's key store did not answer. Restart it and try again." }
        let problem = dir.path.withCString { p in master.withCString { m in (Bundle.main.object(forInfoDictionaryKey: "CFBundleShortVersionString") as? String ?? "").withCString { v in
            StrataStart(UnsafeMutablePointer(mutating: p), UnsafeMutablePointer(mutating: m), UnsafeMutablePointer(mutating: v)) { json, length in
                guard let json = json else { return }
                let data = Data(bytes: json, count: Int(length))
                DispatchQueue.main.async { Core.shared.receive(data) }
            }
        } } }
        guard let problem = problem else { return nil }
        defer { free(problem) }
        return String(cString: problem)
    }

    func tell(_ m: [String: Any]) {
        guard let d = try? JSONSerialization.data(withJSONObject: m) else { return }
        d.withUnsafeBytes { b in StrataSend(UnsafeMutablePointer(mutating: b.bindMemory(to: CChar.self).baseAddress!), Int32(d.count)) }
    }

    func ask(_ m: [String: Any], _ answer: @escaping ([String: Any]) -> Void) {
        count += 1
        var m = m
        m["id"] = "q\(count)"
        waiting["q\(count)"] = answer
        tell(m)
    }

    private func receive(_ data: Data) {
        guard let m = (try? JSONSerialization.jsonObject(with: data)) as? [String: Any], let t = m["t"] as? String else { return }
        if t == "reply" { if let id = m["id"] as? String { waiting.removeValue(forKey: id)?(m) } } else { heard?(m) }
    }
}

/// Two kinds of secret in the Keychain, neither of which ever leaves this phone: one opens Strata's own files, and one
/// for each wallet needs Face ID, Touch ID or the passcode every time.
enum Keys {
    private static func random() -> String {
        var b = [UInt8](repeating: 0, count: 32)
        guard SecRandomCopyBytes(kSecRandomDefault, 32, &b) == errSecSuccess else { fatalError("no randomness") }
        return b.map { String(format: "%02x", $0) }.joined()
    }

    static func master() -> String? {
        #if targetEnvironment(simulator)
        return String(repeating: "5a", count: 32)  // the Simulator is for tests and has no secure key store
        #else
        let find: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "strata", kSecAttrAccount as String: "master"]
        var out: CFTypeRef?
        let status = SecItemCopyMatching(find.merging([kSecReturnData as String: true]) { $1 } as CFDictionary, &out)
        if status == errSecSuccess, let d = out as? Data { return String(data: d, encoding: .utf8) }
        guard status == errSecItemNotFound else { return nil }
        let key = random()
        let add = find.merging([kSecValueData as String: Data(key.utf8), kSecAttrAccessible as String: kSecAttrAccessibleAfterFirstUnlockThisDeviceOnly]) { $1 }
        return SecItemAdd(add as CFDictionary, nil) == errSecSuccess ? key : nil
        #endif
    }

    /// done(secret, problem)
    static func wallet(_ who: String, why: String, fresh: Bool, done: @escaping (String, String) -> Void) {
        #if targetEnvironment(simulator)
        done("simulator", "")
        #else
        let find: [String: Any] = [kSecClass as String: kSecClassGenericPassword, kSecAttrService as String: "strata wallet", kSecAttrAccount as String: who]
        let context = LAContext()
        guard context.canEvaluatePolicy(.deviceOwnerAuthentication, error: nil) else { done("", "Set a passcode in your iPhone's settings first. It protects your coins."); return }
        context.evaluatePolicy(.deviceOwnerAuthentication, localizedReason: why) { yes, _ in
            DispatchQueue.global().async {
                func answer(_ a: String, _ b: String) { DispatchQueue.main.async { done(a, b) } }
                guard yes else { answer("", "Not confirmed, so nothing was done."); return }
                if fresh {
                    SecItemDelete(find as CFDictionary)
                    let key = random()
                    guard let lock = SecAccessControlCreateWithFlags(nil, kSecAttrAccessibleWhenPasscodeSetThisDeviceOnly, .userPresence, nil),
                          SecItemAdd(find.merging([kSecValueData as String: Data(key.utf8), kSecAttrAccessControl as String: lock, kSecUseAuthenticationContext as String: context]) { $1 } as CFDictionary, nil) == errSecSuccess
                    else { answer("", "The wallet could not be protected, so it was not created."); return }
                    answer(key, "")
                    return
                }
                var out: CFTypeRef?
                let status = SecItemCopyMatching(find.merging([kSecReturnData as String: true, kSecUseAuthenticationContext as String: context]) { $1 } as CFDictionary, &out)
                if status == errSecSuccess, let d = out as? Data, let s = String(data: d, encoding: .utf8) { answer(s, "") }
                else { answer("", "The wallet's key could not be used. If you removed this iPhone's passcode, restore the wallet from its recovery phrase.") }
            }
        }
        #endif
    }
}
