// The Mac's Bluetooth radio as a program: lines in, lines out. See ios/Strata/BLE.swift, which it shares with the iPhone.
//   swiftc -O ios/Strata/BLE.swift desktop/ble/main.swift -o strata-ble -Xlinker -sectcreate -Xlinker __TEXT -Xlinker __info_plist -Xlinker desktop/ble/Info.plist
import Foundation

setvbuf(stdout, nil, _IOLBF, 0)
let out = DispatchQueue(label: "strata.out")
let ble = BLE { line in out.async { print(line) } }
Thread.detachNewThread {
    while let line = readLine() { ble.hear(line) }
    exit(0)  // Strata has quit
}
dispatchMain()
