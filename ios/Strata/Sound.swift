import AVFoundation
import UserNotifications

/// The sounds people can choose for news and calls (assets/ui/*.wav).
enum Tunes {
    static func file(_ name: String) -> URL? {
        guard name.range(of: "^(tone|ring)-[a-z]{1,20}$", options: .regularExpression) != nil else { return nil }
        let f = Bundle.main.bundleURL.appendingPathComponent("ui").appendingPathComponent(name + ".wav")
        return FileManager.default.fileExists(atPath: f.path) ? f : nil
    }

    /// iOS finds a notification's sound only in this folder.
    static func notification(_ name: String) -> UNNotificationSound? {
        if name == "none" { return nil }
        guard let from = file(name) else { return .default }
        let dir = FileManager.default.urls(for: .libraryDirectory, in: .userDomainMask)[0].appendingPathComponent("Sounds"), to = dir.appendingPathComponent(name + ".wav")
        if !FileManager.default.fileExists(atPath: to.path) {
            try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
            try? FileManager.default.copyItem(at: from, to: to)
        }
        return UNNotificationSound(named: UNNotificationSoundName(name + ".wav"))
    }
}

/// Sound for calls: 16 kHz, 20 ms at a time, with the system's echo cancellation.
final class Sound {
    private var engine: AVAudioEngine?
    private let player = AVAudioPlayerNode()
    private let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16000, channels: 1, interleaved: false)!
    private var queued = 0
    private var left: [Int16] = []
    private var chime: Timer?
    private var song: AVAudioPlayer?

    func talk() {
        ring(false)
        guard engine == nil else { return }
        let s = AVAudioSession.sharedInstance(), e = AVAudioEngine()
        do {
            try s.setCategory(.playAndRecord, mode: .voiceChat, options: [.allowBluetooth])
            try s.setActive(true)
            try e.inputNode.setVoiceProcessingEnabled(true)
            e.attach(player)
            e.connect(player, to: e.mainMixerNode, format: format)
            let from = e.inputNode.outputFormat(forBus: 0)
            guard from.sampleRate > 0, let change = AVAudioConverter(from: from, to: format) else { return }
            e.inputNode.installTap(onBus: 0, bufferSize: AVAudioFrameCount(from.sampleRate / 50), format: from) { [weak self] b, _ in self?.captured(b, change) }
            try e.start()
            player.play()
            engine = e
        } catch { NSLog("strata: sound failed: %@", "\(error)") }
    }

    private func captured(_ b: AVAudioPCMBuffer, _ change: AVAudioConverter) {
        guard let out = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: AVAudioFrameCount(Double(b.frameLength) * 16000 / b.format.sampleRate) + 32) else { return }
        var given = false
        change.convert(to: out, error: nil) { _, status in
            if given { status.pointee = .noDataNow; return nil }
            given = true
            status.pointee = .haveData
            return b
        }
        guard let p = out.floatChannelData?[0] else { return }
        let new = (0..<Int(out.frameLength)).map { Int16(max(-1, min(1, p[$0])) * 32767) }
        DispatchQueue.main.async {
            self.left += new
            while self.left.count >= 320 {
                let frame = Array(self.left.prefix(320))
                self.left.removeFirst(320)
                Core.shared.tell(["t": "mic", "a": frame.withUnsafeBytes { Data($0) }.base64EncodedString()])
            }
        }
    }

    func play(_ data: Data) {
        guard engine != nil, queued < 12, let b = AVAudioPCMBuffer(pcmFormat: format, frameCapacity: 320) else { return }  // never let delay build up
        b.frameLength = 320
        data.withUnsafeBytes { raw in
            let s = raw.bindMemory(to: Int16.self)
            for i in 0..<min(320, s.count) { b.floatChannelData![0][i] = Float(s[i]) / 32768 }
        }
        queued += 1
        player.scheduleBuffer(b) { DispatchQueue.main.async { self.queued -= 1 } }
    }

    func speaker(_ on: Bool) { try? AVAudioSession.sharedInstance().overrideOutputAudioPort(on ? .speaker : .none) }

    func ring(_ on: Bool, _ name: String = "") {
        chime?.invalidate()
        chime = nil
        song?.stop()
        song = nil
        guard on, name != "none" else { return }
        if !name.isEmpty, let f = Tunes.file(name), let p = try? AVAudioPlayer(contentsOf: f) {
            try? AVAudioSession.sharedInstance().setCategory(.soloAmbient)  // the silent switch applies to it
            try? AVAudioSession.sharedInstance().setActive(true)
            p.numberOfLoops = -1
            p.play()
            song = p
            return
        }
        AudioServicesPlayAlertSound(1005)
        chime = Timer.scheduledTimer(withTimeInterval: 2.5, repeats: true) { _ in AudioServicesPlayAlertSound(1005) }
    }

    func stop() {
        ring(false)
        guard let e = engine else { return }
        e.inputNode.removeTap(onBus: 0)
        player.stop()
        e.stop()
        e.detach(player)
        engine = nil
        queued = 0
        left = []
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }
}
