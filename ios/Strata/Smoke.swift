#if DEBUG
import Foundation
import WebKit

/// Used by ci/ios-smoke.py only, and never part of a release: runs a script in the page and writes what it reports to a file.
enum Smoke {
    static func run(_ screen: Screen) {
        let e = ProcessInfo.processInfo.environment
        guard let script = e["STRATA_SMOKE"], let out = e["STRATA_SMOKE_OUT"] else { return }
        let c = Catcher(out)
        screen.webForTests.configuration.userContentController.add(c, name: "smoke")
        screen.webForTests.evaluateJavaScript(script + ";0")
    }
    final class Catcher: NSObject, WKScriptMessageHandler {
        let out: String
        init(_ out: String) { self.out = out }
        func userContentController(_ c: WKUserContentController, didReceive m: WKScriptMessage) {
            let line = "\(m.body)\n"
            if let f = FileHandle(forWritingAtPath: out) { f.seekToEndOfFile(); f.write(line.data(using: .utf8)!); f.closeFile() } else { try? line.write(toFile: out, atomically: true, encoding: .utf8) }
        }
    }
}
extension Screen { var webForTests: WKWebView { value(forKey: "web") as! WKWebView } }
#endif
