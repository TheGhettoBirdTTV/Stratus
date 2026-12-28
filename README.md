# Strata

Private messages, calls, files, shared tasks, meetings and a crypto wallet, straight between people's own devices.
There is no Strata server, no account and no phone number. Everything travels through Tor, so nobody you talk to learns your IP address.
When there is no internet, messages hop over Bluetooth from one nearby device to the next.

For **Android, iPhone, Mac and Windows**, and all of them talk to each other.

## Download

<p align="center">
  <a href="https://github.com/magwiredavid-gif/Stratus/releases/latest/download/Strata-android.apk"><img src="docs/buttons/android.svg" alt="Download Strata for Android" width="270"></a>
  <a href="https://github.com/magwiredavid-gif/Stratus/releases/latest/download/Strata-windows-setup.exe"><img src="docs/buttons/windows.svg" alt="Download Strata for Windows" width="270"></a>
  <br>
  <a href="https://github.com/magwiredavid-gif/Stratus/releases/latest/download/Strata-mac.dmg"><img src="docs/buttons/mac.svg" alt="Download Strata for Mac" width="270"></a>
  <a href="#iphone"><img src="docs/buttons/iphone.svg" alt="Strata for iPhone: extra steps needed" width="270"></a>
</p>

![Strata's screens](docs/screens.png)

> **Early software.** Nobody outside the project has audited it. Don't rely on it where a failure could put someone in danger.
> The wallet uses **test coins only** in this version. Never send real money to its addresses.

## Installing

| Device | After you download |
|---|---|
| **Android** 8 or newer | Open the file and tap **Install**. The first time, Android asks you to allow installing from your browser |
| **Windows** 10 or 11 | Open the file. Strata installs and starts by itself. If Windows says it protected your PC, choose **More info**, then **Run anyway** |
| **Mac**, Apple or Intel chip | Open the file, drag Strata to Applications and open it. When macOS blocks it, go to **System Settings, Privacy & Security** and choose **Open Anyway** |
| **iPhone**, iOS 17 or newer | Not directly installable yet. See [below](#iphone) |

Windows and macOS warn because these builds are not signed with paid developer certificates. `SHA256SUMS.txt` on the [Releases page](https://github.com/magwiredavid-gif/Stratus/releases) lets you check your download.

### iPhone

Apple only allows apps that are signed with an Apple account, so there is no one-tap download yet. [Download Strata-ios-unsigned.ipa](https://github.com/magwiredavid-gif/Stratus/releases/latest/download/Strata-ios-unsigned.ipa), which has to be signed before an iPhone accepts it:

- **To try it yourself:** open the project in Xcode with your own Apple ID (steps under [Building](#building)), or use a sideloading tool you trust. With a free Apple ID, Apple makes you repeat this every 7 days.
- **To give it to others:** an Apple Developer Program membership allows TestFlight or the App Store.

## What it does

- **Messages, voice messages, photos and files** up to 100 MB, to one person or groups of up to 16
- **Bluetooth backup:** with no internet, messages travel through nearby devices that run Strata, up to seven hops. [How it works](#bluetooth-backup)
- **Voice calls**, one to one and in groups
- **Tasks:** a group's admin adds them with deadlines, anyone in the group can finish them, and everyone is notified and reminded
- **Calendar and meetings:** invite a group or one person, see who is coming, start the call from the meeting
- **Wallet** for Bitcoin, Ethereum and Solana, with payments and requests inside chats (test coins for now)
- **Up to five separate identities** on one device, which nobody can link by their connection
- **Support Strata:** send the developer a gift from inside the app

The [user guide](docs/GUIDE.md) covers all of it, including what Strata does not protect against.

## How the versions differ

| | Android | iPhone | Mac and Windows |
|---|---|---|---|
| Reachable in the background | Yes | **No.** iOS stops the app about half a minute after you leave it. Messages and calls arrive only while it is open | Yes, while signed in. Closing the window keeps it running |
| Bluetooth backup in the background | Yes. On Android 8 to 11, mostly while the app is open | Slower, and only while iOS keeps the app in memory. Two iPhones that are both in the background may not find each other | Yes, on computers with Bluetooth. Some Windows PCs can find others but not be found |
| Task and meeting reminders | Always | Always | While it is running |
| News of messages and new tasks | Yes | Only while open or just left | Yes |
| Wallet is unlocked by | Screen lock | Face ID, Touch ID or passcode | A wallet password you choose |
| Identity key | In the phone's key hardware, and never leaves it | In the app's files, locked by a key in the Keychain | In the app's files, locked by the Mac's Keychain or your Windows account |
| Blocks screenshots | Yes | Hidden in the app switcher only | Yes |

An identity lives on one device. There is no syncing: Strata on your phone and on your computer are two different people to your contacts.

## Bluetooth backup

![No internet, a chat over Bluetooth, and the setting](docs/bluetooth.png)

It is on by default in every version, and can be turned off under **Profile and settings**.

- **Your own messages use it only when there is no internet**, or when a contact without internet reaches you that way. When the internet returns, Strata goes back to it.
- **Every device helps all the time**, also while it is online. It passes on sealed packets for others, which it cannot read, and it cannot tell who they are for. This takes some battery.
- **There must be an unbroken chain of devices** between you and the other person at that moment, each within Bluetooth range of the next (very roughly 10 to 30 metres indoors). Nobody in between stores a message for later. Yours waits on your own device until there is a way through.
- **Contacts recognise each other after connecting once over the internet with version 0.9 or later.** Someone who has made their invite before can also be added on the spot, with no internet.
- **Calls and files over 1 MB wait for the internet.** So does the wallet.
- **What people nearby can notice:** that some device here runs Strata. Not whose, except that your contacts, and anyone who holds your current invite, can recognise yours.

> The radio code is new and has been tested only with simulated Bluetooth and on build machines that have none. Try it between your own devices before you count on it.

## Wallet fees

Strata takes a service fee out of the amount sent, and shows it before you confirm. The network's own fee is paid on top by the sender.

| Payment | Fee | Payment | Fee |
|---|---|---|---|
| up to $10 | 0.75% | up to $5,000 | 0.30% |
| up to $100 | 0.65% | up to $10,000 | 0.20% |
| up to $500 | 0.50% | over $10,000 | 0.10% |
| up to $1,000 | 0.40% | | |

Gifts through **Support Strata** carry no service fee. Exceptions are in the [guide](docs/GUIDE.md#wallet-test-coins-only-in-this-build).

## Security in short

- **Connections:** TLS 1.3 with a post-quantum key exchange (X25519 with ML-KEM-768) and AES-256-GCM. Anything weaker is refused. Contacts are pinned by their key, not by certificate authorities.
- **Reachability:** each identity is a Tor onion service. No ports to open, and no address to give away.
- **Bluetooth:** the same encrypted connections, carried hop by hop. Addresses are random and change, and devices recognise their contacts by codes that mean nothing to anyone else.
- **Consent:** an invite only lets someone ask. You decide who gets in, and can compare safety codes.
- **At rest:** everything is encrypted with AES-256-GCM under a key held by the system.
- **Screens:** the interface can load only files from inside the app. The wallet's keys live in a separate page that the interface cannot reach.
- **Your internet provider** can see that you use Tor, but not that it is Strata or who you talk to.

Found a security problem? Please use **Security, Report a vulnerability** on this repository if it is offered, rather than a public issue.

## Building

| Folder | What it is |
|---|---|
| `assets/ui` | The screens, shared by every version |
| `wallet` | The wallet engine, bundled into `assets/vault` |
| `native/net/transport` | Encrypted connections over Tor and the Bluetooth mesh (Go), shared by every version |
| `native/net/core` | Contacts, groups, messages, calls, tasks: the core for iPhone, Mac and Windows (Go) |
| `src` | The Android app, with its own Java version of that core |
| `desktop` | The Mac and Windows app (Electron). `desktop/ble` is its Bluetooth radio; the Mac shares `ios/Strata/BLE.swift` |
| `ios` | The iPhone app (Swift) |
| `test`, `ci` | Tests |

**Android**, on Ubuntu: follow the comments in `build.sh`. You need your own signing key, and an app signed with a different key does not install over another.

**Mac and Windows**, on the system you build for, with Go and Node:

```sh
ci/desktop-parts.sh mac-arm64     # or mac-x64, or win-x64 in Git Bash
cd desktop && npm ci && npx electron-builder --mac --arm64
```

**iPhone**, on a Mac with Xcode and Go:

```sh
brew install xcodegen && cd ios && ./prepare.sh && xcodegen && open Strata.xcodeproj
```

Then choose your team under Signing & Capabilities, change the bundle identifier to one of your own, and run it on your iPhone.

### Tests

- `./test.sh` runs the cores over a private Tor network. `test/ui.sh DIR` drives the real screens; with `GO=0,2` in front, two of the four people use the Go core and two the Android one, so every message format is checked between them. Bluetooth is played by `test/air.py`, which decides who is in range of whom.
- GitHub builds each version on its own system. It runs two copies of the desktop app against each other, and the iPhone app in the Simulator against a desktop, all over the real Tor network.

## Licence

[Apache 2.0](LICENSE). Tor, the fonts and the libraries used are under their own licences, listed in `assets/licenses.txt`.
