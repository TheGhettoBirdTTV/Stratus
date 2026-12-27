import AVFoundation

/// Sound for calls: 16 kHz, 20 ms at a time, with the system's echo cancellation.
final class Sound {
    private var engine: AVAudioEngine?
    private let player = AVAudioPlayerNode()
    private let format = AVAudioFormat(commonFormat: .pcmFormatFloat32, sampleRate: 16000, channels: 1, interleaved: false)!
    private var queued = 0
    private var left: [Int16] = []
    private var chime: Timer?

    func talk() {
        ring(false)
        guard engine == nil else { return }
        let s = AVAudioSession.sharedInstance(), e = AVAudioEngine()
        do {
            try s.setCategory(.playAndRecord, mode: .voiceChat, options: [.allowBluetoothHFP])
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

    func ring(_ on: Bool) {
        chime?.invalidate()
        chime = nil
        guard on else { return }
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
