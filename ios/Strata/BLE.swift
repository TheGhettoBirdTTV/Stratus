import CoreBluetooth
import Foundation

/// The Bluetooth radio of the iPhone and the Mac, and nothing more: it finds other copies of Strata, connects to them, and
/// carries bytes in order. What they mean is decided in native/net/transport/mesh.go. It is told "on", "off",
/// "send LINK HEX" and "close LINK", and says "up LINK MTU", "data LINK HEX", "down LINK" and "state WORD".
///
/// Every device does both halves: it can be found and connected to (even link numbers), and it looks for others and
/// connects to them (odd). Neither system lets the found half hang up, so it says goodbye instead, with a single byte;
/// the mesh never sends one that short.
final class BLE: NSObject, CBCentralManagerDelegate, CBPeripheralDelegate, CBPeripheralManagerDelegate {
    // The same in src/app/strata/android/Radio.java and desktop/ble/windows.cpp.
    static let service = CBUUID(string: "5b1e7a30-6c0f-4e0b-9d55-57a7a3e1c0de"), pipe = CBUUID(string: "5b1e7a31-6c0f-4e0b-9d55-57a7a3e1c0de")
    private static let maxOut = 3, maxIn = 4, maxQueue = 512, setup = 20.0, retry = 30.0, duplicate = 300.0

    private final class Link {
        var id = 0, up = false, waits = 0, waiting = false, queue: [Data] = []
        let peer: CBPeripheral?, central: CBCentral?
        var pipe: CBCharacteristic?
        init(_ p: CBPeripheral?, _ c: CBCentral?) { peer = p; central = c }
        var key: UUID { peer?.identifier ?? central!.identifier }
    }

    private let say: (String) -> Void
    private let queue = DispatchQueue(label: "strata.radio")
    private var looker: CBCentralManager?, found: CBPeripheralManager?, own: CBMutableCharacteristic?
    private var out: [UUID: Link] = [:], into: [UUID: Link] = [:], rest: [UUID: Date] = [:]
    private var wanted = false, nextId = 0, state = "", tick: DispatchSourceTimer?

    init(say: @escaping (String) -> Void) { self.say = say }

    func hear(_ line: String) { queue.async { self.obey(line.split(separator: " ").map(String.init)) } }

    private func obey(_ f: [String]) {
        guard let what = f.first else { return }
        if what == "on" || what == "off" { halt(); wanted = what == "on"; if wanted { start() } else { state = "" }; return }
        guard f.count > 1, let id = Int(f[1]), let l = (id % 2 == 1 ? out : into).values.first(where: { $0.up && $0.id == id }) else { return }
        if what == "close" { drop(l, BLE.duplicate) }
        if what == "send", f.count == 3, let d = Data(hex: f[2]) {
            if l.queue.count >= BLE.maxQueue { drop(l, BLE.retry); return }  // it has stopped listening
            l.queue.append(d)
            pump(l)
        }
    }

    // ---- on and off ----

    private func start() {
        #if targetEnvironment(simulator)
        tell("none")
        #else
        // The first of these is what makes the system ask for permission.
        if looker == nil { looker = CBCentralManager(delegate: self, queue: queue, options: [CBCentralManagerOptionShowPowerAlertKey: false]) } else { look() }
        if found == nil { found = CBPeripheralManager(delegate: self, queue: queue, options: [CBPeripheralManagerOptionShowPowerAlertKey: false]) } else { show() }
        report()
        let t = DispatchSource.makeTimerSource(queue: queue)
        t.schedule(deadline: .now() + 20, repeating: 20)
        t.setEventHandler { [weak self] in self?.look() }  // each device is reported once per search, so begin again
        t.resume()
        tick = t
        #endif
    }

    private func halt() {
        tick?.cancel()
        tick = nil
        for l in Array(out.values) + Array(into.values) { drop(l, 0) }
        rest = [:]
        if looker?.state == .poweredOn { looker?.stopScan() }
        if found?.state == .poweredOn { found?.stopAdvertising(); found?.removeAllServices() }
        own = nil
    }

    private func report() {
        guard wanted, let s = looker?.state else { return }
        switch s {
        case .poweredOn: tell("on")
        case .poweredOff: tell("off")
        case .unauthorized: tell("denied")
        case .unsupported: tell("none")
        default: break
        }
    }
    private func tell(_ s: String) { if s != state { state = s; say("state " + s) } }

    func centralManagerDidUpdateState(_ c: CBCentralManager) {
        if c.state != .poweredOn { for l in Array(out.values) { drop(l, 0) } }
        report()
        look()
    }
    func peripheralManagerDidUpdateState(_ p: CBPeripheralManager) {
        if p.state != .poweredOn { for l in Array(into.values) { drop(l, 0) }; own = nil }
        show()
    }

    // ---- being found ----

    private func show() {
        guard wanted, let p = found, p.state == .poweredOn, own == nil else { return }
        let c = CBMutableCharacteristic(type: BLE.pipe, properties: [.write, .writeWithoutResponse, .notify], value: nil, permissions: .writeable)
        let s = CBMutableService(type: BLE.service, primary: true)
        s.characteristics = [c]
        own = c
        p.removeAllServices()
        p.add(s)
        p.startAdvertising([CBAdvertisementDataServiceUUIDsKey: [BLE.service]])
    }

    func peripheralManager(_ p: CBPeripheralManager, central c: CBCentral, didSubscribeTo x: CBCharacteristic) {
        if let old = into[c.identifier] { drop(old, 0, quietly: true) }
        let l = Link(nil, c)
        into[l.key] = l
        if into.count > BLE.maxIn { goodbye(c); into[l.key] = nil; return }
        up(l, c.maximumUpdateValueLength)
    }
    func peripheralManager(_ p: CBPeripheralManager, central c: CBCentral, didUnsubscribeFrom x: CBCharacteristic) { if let l = into[c.identifier] { drop(l, 0, quietly: true) } }
    func peripheralManager(_ p: CBPeripheralManager, didReceiveWrite requests: [CBATTRequest]) {
        for r in requests {
            guard let d = r.value, !d.isEmpty else { continue }
            if let l = into[r.central.identifier] { say("data \(l.id) \(d.hex)") } else { goodbye(r.central) }
        }
        if let r = requests.first { p.respond(to: r, withResult: .success) }
    }
    func peripheralManagerIsReady(toUpdateSubscribers p: CBPeripheralManager) { for l in Array(into.values) { pump(l) } }
    private func goodbye(_ c: CBCentral) { if let o = own { _ = found?.updateValue(Data([0]), for: o, onSubscribedCentrals: [c]) } }

    // ---- looking ----

    private func look() {
        guard wanted, let c = looker, c.state == .poweredOn else { return }
        c.stopScan()
        if out.count < BLE.maxOut { c.scanForPeripherals(withServices: [BLE.service]) }  // naming the service is what allows this in the background
    }

    func centralManager(_ c: CBCentralManager, didDiscover p: CBPeripheral, advertisementData: [String: Any], rssi: NSNumber) {
        let now = Date()
        rest = rest.filter { $0.value > now }
        guard wanted, out[p.identifier] == nil, into[p.identifier] == nil, rest[p.identifier] == nil, out.count < BLE.maxOut, !out.values.contains(where: { !$0.up }) else { return }
        let l = Link(p, nil)
        out[l.key] = l
        p.delegate = self
        c.connect(p)
        queue.asyncAfter(deadline: .now() + BLE.setup) { [weak self, weak l] in if let l = l, !l.up { self?.drop(l, BLE.retry) } }
    }
    private func link(_ p: CBPeripheral) -> Link? { out[p.identifier] }
    private func failed(_ p: CBPeripheral) { if let l = link(p) { drop(l, BLE.retry) } }

    func centralManager(_ c: CBCentralManager, didConnect p: CBPeripheral) { if link(p) == nil { c.cancelPeripheralConnection(p) } else { p.discoverServices([BLE.service]) } }
    func centralManager(_ c: CBCentralManager, didFailToConnect p: CBPeripheral, error: Error?) { failed(p) }
    func centralManager(_ c: CBCentralManager, didDisconnectPeripheral p: CBPeripheral, error: Error?) { failed(p) }
    func peripheral(_ p: CBPeripheral, didDiscoverServices error: Error?) {
        guard let s = p.services?.first(where: { $0.uuid == BLE.service }) else { failed(p); return }
        p.discoverCharacteristics([BLE.pipe], for: s)
    }
    func peripheral(_ p: CBPeripheral, didModifyServices gone: [CBService]) { if gone.contains(where: { $0.uuid == BLE.service }) { failed(p) } }
    func peripheral(_ p: CBPeripheral, didDiscoverCharacteristicsFor s: CBService, error: Error?) {
        guard let c = s.characteristics?.first(where: { $0.uuid == BLE.pipe }), let l = link(p) else { failed(p); return }
        l.pipe = c
        p.setNotifyValue(true, for: c)
    }
    func peripheral(_ p: CBPeripheral, didUpdateNotificationStateFor c: CBCharacteristic, error: Error?) {
        guard error == nil, c.isNotifying, let l = link(p) else { failed(p); return }
        up(l, p.maximumWriteValueLength(for: .withoutResponse))
    }
    func peripheral(_ p: CBPeripheral, didUpdateValueFor c: CBCharacteristic, error: Error?) {
        guard let d = c.value, !d.isEmpty, let l = link(p) else { return }
        if d.count == 1 { drop(l, BLE.duplicate) } else if l.up { say("data \(l.id) \(d.hex)") }
    }
    func peripheralIsReady(toSendWriteWithoutResponse p: CBPeripheral) { if let l = link(p) { pump(l) } }

    // ---- links ----

    private func up(_ l: Link, _ mtu: Int) {
        guard !l.up else { return }
        l.up = true
        nextId += 2
        l.id = l.peer != nil ? nextId - 1 : nextId
        say("up \(l.id) \(min(mtu, 509))")
    }

    private func drop(_ l: Link, _ pause: Double, quietly: Bool = false) {
        if let p = l.peer {
            guard out[l.key] === l else { return }
            out[l.key] = nil
            if looker?.state == .poweredOn { looker?.cancelPeripheralConnection(p) }
        } else {
            guard into[l.key] === l else { return }
            into[l.key] = nil
            if !quietly, l.up, let c = l.central { goodbye(c) }
        }
        l.queue = []
        // A second link to the same device was refused because this one existed. It may be needed now.
        if l.up, pause != BLE.duplicate { rest = [:] }
        if l.peer != nil, pause > 0 { rest[l.key] = Date().addingTimeInterval(pause) }
        if l.up { l.up = false; say("down \(l.id)") }
        if wanted, pause > 0 { look() }
    }

    private func pump(_ l: Link) {
        while l.up, let d = l.queue.first {
            if let p = l.peer, let c = l.pipe {
                // Some systems say "not now" until the first write, so do not believe it for more than a second.
                if !p.canSendWriteWithoutResponse, l.waits < 20 {
                    if !l.waiting { l.waiting = true; queue.asyncAfter(deadline: .now() + 0.05) { [weak self] in l.waiting = false; l.waits += 1; self?.pump(l) } }
                    return
                }
                l.waits = 0
                p.writeValue(d, for: c, type: .withoutResponse)
            } else if let c = l.central, let o = own, found?.updateValue(d, for: o, onSubscribedCentrals: [c]) != true { return }  // told when to go on
            l.queue.removeFirst()
        }
    }
}

extension Data {
    init?(hex s: String) {
        var b = [UInt8]()
        var i = s.startIndex
        while i < s.endIndex {
            guard let j = s.index(i, offsetBy: 2, limitedBy: s.endIndex), let v = UInt8(s[i..<j], radix: 16) else { return nil }
            b.append(v)
            i = j
        }
        self.init(b)
    }
    var hex: String {
        let digits = Array("0123456789abcdef".utf8)
        return String(decoding: flatMap { [digits[Int($0 >> 4)], digits[Int($0 & 15)]] }, as: UTF8.self)
    }
}
