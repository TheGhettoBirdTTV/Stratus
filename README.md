# Strata

Private messages, calls, files, shared tasks, meetings and a crypto wallet, straight between people's own devices.
There is no Strata server, no account and no phone number. Everything travels through Tor, so the people you talk to do not see your IP address.
When there is no internet, messages hop over Bluetooth from one nearby device to the next, as far as there are devices.

For **Android, iPhone, Mac, Windows and Linux**, and all of them talk to each other.

## Download

<p align="center">
  <a href="https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-android.apk"><img src="docs/buttons/android.svg" alt="Download Strata for Android" width="270"></a>
  <a href="https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-windows-setup.exe"><img src="docs/buttons/windows.svg" alt="Download Strata for Windows" width="270"></a>
  <br>
  <a href="https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-mac.dmg"><img src="docs/buttons/mac.svg" alt="Download Strata for Mac" width="270"></a>
  <a href="#iphone"><img src="docs/buttons/iphone.svg" alt="Strata for iPhone: extra steps needed" width="270"></a>
  <br>
  <a href="https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux.deb"><img src="docs/buttons/linux.svg" alt="Download Strata for Linux: Ubuntu, Debian, Mint" width="270"></a>
  <br>
  Other Linux: [AppImage](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux.AppImage), [ARM .deb](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux-arm64.deb), [ARM AppImage](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux-arm64.AppImage)
</p>

![Strata's screens](docs/screens.png)

> **Early software.** It has not had an independent security audit. Don't rely on it where a failure could put someone in danger.
> The wallet holds **real money**, and nobody independent has checked that either. Keep only small amounts in it, and write down its recovery phrase first.

## Installing

| Device | After you download |
|---|---|
| **Android** 8 or newer | Open the file and tap **Install**. The first time, Android asks you to allow installing from your browser |
| **Windows** 10 or 11 | Open the file. Strata installs and starts by itself. Windows warns about it first, see below |
| **Mac**, Apple or Intel chip | Open the file and drag Strata to Applications. macOS stops it the first time, see below. After an update the Keychain asks once about Strata's key: that is expected, because the builds have no Apple certificate |
| **Linux**: Ubuntu 22.04, Debian 12, Mint 21 or newer | Open the `.deb` and choose **Install**. If nothing offers to, run `sudo apt install ./Strata-linux.deb` in the folder it is in |
| **Other Linux** | Use the AppImage: [AppImage](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux.AppImage), [ARM .deb](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux-arm64.deb), [ARM AppImage](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-linux-arm64.AppImage). Allow it to run (**Properties, Executable as program**, or `chmod +x`) and open it. It adds itself to the menu. On Ubuntu 24.04 and newer take the `.deb` instead, because there an AppImage has to run without the browser engine's extra protection |
| **iPhone**, iOS 17 or newer | Not directly installable yet. See [below](#iphone) |

### Updates

From 0.11 on, Strata keeps itself up to date. It looks for a new version when it starts and every few hours, through Tor. **Settings, Updates** shows what it found and has a button to check now.

| Device | What happens |
|---|---|
| **Windows** and **Mac** | Strata fetches the new version by itself and installs it when you quit, or at once if you choose **Restart**. On a Mac, the Keychain then asks once whether Strata may use its own key |
| **Linux** | The same with the AppImage. The `.deb` needs your password, so it waits for you to choose **Restart** |
| **Android** | Fetched by itself on Wi-Fi; over mobile data you choose **Download**. Android asks before it installs. On Android 12 or newer, once you have allowed Strata to install apps, it can update without asking |
| **iPhone** | Apple does not let an app install anything, so Strata only tells you. [AltStore and SideStore](#iphone) can offer the update |

**Coming from 0.10 or older?** Those versions cannot update themselves, so install 0.11 by hand once, over the old one. Your chats stay. The same goes for 0.11.0 on a Mac, where the old one does not end after an update.

An update is only accepted if its list of files is signed with the key that has always signed the Android app. That key is not on GitHub, so someone who took over this page could not push anything to people who already have Strata.

### The warnings from Windows and macOS

Both warn about Strata because its builds are not signed with paid developer certificates, so your computer cannot tell who made them. The warning is right to be there, and it looks the same for a harmful file. Before you decide to go on:

1. Make sure you downloaded from this page.
2. Compare the file with `SHA256SUMS.txt` on the [Releases page](https://github.com/TheGhettoBirdTTV/Stratus/releases): `certutil -hashfile Strata-windows-setup.exe SHA256` on Windows, `shasum -a 256 Strata-mac.dmg` on a Mac.
3. From 0.9.2 on, you can also check that GitHub built it from the source here: `gh attestation verify FILE --repo TheGhettoBirdTTV/Stratus`.

If anything does not match, delete the file. If it does and you still want Strata, Apple explains [how to open an app from an unknown developer](https://support.apple.com/guide/mac-help/mh40616/mac).

### iPhone

Apple only allows apps that are signed with an Apple account, so there is no one-tap download yet. [Download Strata-ios-unsigned.ipa](https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/Strata-ios-unsigned.ipa), which has to be signed before an iPhone accepts it:

- **To try it yourself:** open the project in Xcode with your own Apple ID (steps under [Building](#building)), or use a sideloading tool you trust. With a free Apple ID, Apple makes you repeat this every 7 days.
- **With AltStore or SideStore:** add the source `https://github.com/TheGhettoBirdTTV/Stratus/releases/latest/download/altstore.json`. It then offers each new version. This has not been tried on a real iPhone yet.
- **To give it to others:** an Apple Developer Program membership allows TestFlight or the App Store.

## What it does

- **Messages, voice messages, photos and files** up to 100 MB, to one person or groups of up to 100, which can have several admins
- **Bluetooth network:** with no internet, messages travel through nearby devices that run Strata, across any number of them. Every device helps carry. [How it works](#bluetooth-network)
- **Voice calls**, one to one and in groups, with up to 16 people talking
- **An AI assistant, if you want one:** on Mac, Windows and Linux, let Claude or ChatGPT read and answer chats you choose, and take calls. [How it works](#ai-assistant)
- **Tasks:** a group's admins add them with deadlines, anyone in the group can finish them, and everyone is notified and reminded
- **Calendar and meetings:** invite a group or one person, see who is coming, start the call from the meeting
- **Wallet** for Bitcoin, Ethereum and Solana, with payments and requests inside chats. Real coins, which you put in yourself
- **Up to five separate identities** on one device, each with its own key, address and Tor circuits
- **Your own sounds:** eight for messages and eight ringtones, all made for Strata
- **App lock** on Mac, Windows and Linux
- **Support Strata:** send the developer a gift from inside the app

The [user guide](docs/GUIDE.md) covers all of it, including what Strata does not protect against.

## How the versions differ

| | Android | iPhone | Mac, Windows and Linux |
|---|---|---|---|
| Reachable in the background | Yes | **No.** iOS stops the app about half a minute after you leave it. Messages and calls arrive only while it is open | Yes, while signed in. Closing the window keeps it running |
| Bluetooth network in the background | Yes. On Android 8 to 11, mostly while the app is open | Slower, and only while iOS keeps the app in memory. Two iPhones that are both in the background may not find each other | Yes, on computers with Bluetooth. Some Windows PCs can find others but not be found. On Linux only one device at a time can connect to yours, besides the three it connects to |
| AI assistant | No | No | Yes, if you switch it on |
| Task and meeting reminders | Always | Always | While it is running |
| News of messages and new tasks | Yes | Only while open or just left | Yes |
| Wallet is unlocked by | Screen lock | Face ID, Touch ID or passcode | A wallet password you choose |
| Identity key | In Android's key store, which does not hand it out. Most phones back that with key hardware; Strata does not check whether yours does | In the app's files, locked by a key in the Keychain | In the app's files, locked by the Mac's Keychain, your Windows account or your Linux keyring. A Linux desktop without a keyring gets a password that Strata asks for at each start |
| App lock | The phone's own | The phone's own | A password, if you set one under **Profile and settings**. Locks when nobody is there, or when the computer locks |
| Files you save from others | Normal files | Normal files | Marked as coming from the internet, so that Windows and macOS check them. Linux has no such mark |
| Blocks screenshots | Yes | Hidden in the app switcher only | Yes, but **not on Linux**, which has no way to |

An identity lives on one device. There is no syncing: Strata on your phone and on your computer are two different people to your contacts.

## Bluetooth network

![No internet, a chat over Bluetooth, and the setting](docs/bluetooth.png)

Every device with Strata is part of it, whether or not its owner knows the people whose messages it carries. The more devices there are, the further it reaches when the internet is gone. There is no limit to the number of hops.

- **Your own messages use it only when there is no internet**, or when a contact without internet reaches you that way. When the internet returns, Strata goes back to it.
- **Every device helps all the time**, also while it is online. It passes on sealed packets for others, which it cannot read, and it cannot tell who they are for. Only the person a message is for can open it: it is the same end-to-end encryption as over the internet. This takes some battery.
- **There is no switch for it in Strata.** To stop it, switch off Bluetooth on the device, or do not allow Strata to use it.
- **There must be an unbroken chain of devices** between you and the other person at that moment, each within Bluetooth range of the next (very roughly 10 to 30 metres indoors). Nobody in between stores a message for later. Yours waits on your own device until there is a way through.
- **Contacts recognise each other after connecting once over the internet with version 0.9 or later.** Someone who has made their invite before can also be added on the spot, with no internet.
- **Calls and files over 1 MB wait for the internet.** So does the wallet.
- **What people nearby can notice:** that some device here runs Strata. Not whose, except that your contacts, and anyone who holds your current invite, can recognise yours. A device shows who it is only to a caller that proves it has your contact code or your invite.
- **A big network slows down before it breaks.** Bluetooth is slow, a few kilobytes a second for everything that passes through one device. The more devices there are, the less often each announces itself, and half of the capacity is kept for messages. In a crowd, expect texts to get through, slowly.
- **Version 0.10 does not talk Bluetooth with older versions**, which stop after seven hops. Over the internet they work together.

> Tested with up to 41 simulated devices in a row, not with a real crowd. The Linux radio is tested through the real Linux Bluetooth system with virtual adapters, the others only with simulated Bluetooth and on build machines that have none. Try it between your own devices before you count on it.

## AI assistant

On Mac, Windows and Linux you can let Claude or ChatGPT act for you, with the account you already have there. It is **off until you switch it on** under **Profile and settings, AI assistant**, and then sees only the chats you choose. There are two ways to use it, and you can combine them:

- **By itself, in the background.** Strata asks Claude Code or Codex (ChatGPT's program) on your computer whenever someone writes in a chat where it may reply, or calls, and passes on the answer. No window has to be open. The program it asks gets no tools: it cannot read your files, run anything or browse.
- **From their apps.** **Connect Claude** and **Connect ChatGPT** add Strata to the Claude app, Claude Code, and the ChatGPT desktop app or Codex, as a local [MCP](https://modelcontextprotocol.io) server with nine tools: list chats, read, send, wait for news, and start, answer, hear, speak in and end calls. Any other program that speaks MCP can use the same command. ChatGPT on the web cannot reach it.

**In calls** your computer writes down what people say with a small speech model that comes with Strata, and reads out the answers with its own voice. No sound is sent to anyone else. The model understands English. An answer takes a few seconds, as the AI has to be asked each time. You can take over at any moment.

**What to know before you switch it on:**

- What the assistant reads or hears goes, as text, to Anthropic or OpenAI, under their rules. The people you talk to did not choose that. So everything it writes starts with `[AI]`, and in a call it says what it is first. Neither can be turned off.
- People may try to trick it. It has your notes and the chats you chose, so do not put anything there that others may not learn.
- While it is on, other programs in your own account on this computer could reach the chats you chose, too.

## Wallet fees


Strata takes a service fee out of the amount sent, and shows it before you confirm. The network's own fee is paid on top by the sender.

| Payment | Fee | Payment | Fee |
|---|---|---|---|
| up to $10 | 0.75% | up to $5,000 | 0.30% |
| up to $100 | 0.65% | up to $10,000 | 0.20% |
| up to $500 | 0.50% | over $10,000 | 0.10% |
| up to $1,000 | 0.40% | | |

Gifts through **Support Strata** carry no service fee. Exceptions are in the [guide](docs/GUIDE.md#wallet).

## Security in short

- **Connections between people:** TLS 1.3 with a hybrid key exchange (X25519 with ML-KEM-768, a post-quantum method) and AES-256-GCM. Anything weaker is refused. Contacts are pinned by their key, not by certificate authorities. The keys that *prove who someone is* are ordinary P-256 ones, which a future quantum computer could forge; it could not read traffic recorded today.
- **The wallet's connections** are something else: ordinary HTTPS to public servers, or their onion addresses, checked by certificate authorities as in a browser. They go through Tor too.
- **Reachability:** each identity is a Tor onion service. No ports to open, and no address to give away.
- **Bluetooth:** the same encrypted connections, carried hop by hop. Addresses are random and change, and devices recognise their contacts by codes that mean nothing to anyone else.
- **Consent:** an invite only lets someone ask. You decide who gets in and which groups you join. Compare safety codes in person or on a call, not over the chat that carried the invite.
- **On your device:** messages, contacts and attachments are encrypted with AES-256-GCM under a key held by the system. Tor's own files (your onion addresses' keys among them) and the list of which identities exist are **not** encrypted by Strata; only the system's own storage encryption protects them. On a computer, turn on BitLocker, FileVault or disk encryption.
- **Receipts:** "delivered" means the message is stored at the other end, not just that it arrived.
- **Screens:** the interface can load only files from inside the app. The wallet's keys live in a separate page that the interface cannot reach, and when you confirm a payment, the amount and address come from there.
- **What it cannot promise:** Tor makes you hard to trace, not impossible. Someone who can watch large parts of the internet, or who controls your device, can still learn a lot. Erasing removes keys and files, but a storage chip may keep old copies for a while.
- **Your internet provider** can see that you use Tor, but not that it is Strata or who you talk to.

Found a security problem? Please use **Security, Report a vulnerability** on this repository if it is offered, rather than a public issue.

## Building

| Folder | What it is |
|---|---|
| `assets/ui` | The screens, shared by every version |
| `wallet` | The wallet engine, bundled into `assets/vault` |
| `native/net/transport` | Encrypted connections over Tor and the Bluetooth mesh (Go), shared by every version |
| `native/net/core` | Contacts, groups, messages, calls, tasks: the core for iPhone, Mac, Windows and Linux (Go). `ai.go` and `engine.go` are the AI assistant |
| `native/net/mcp` | How Claude, ChatGPT and other programs reach it |
| `src` | The Android app, with its own Java version of that core |
| `desktop` | The Mac, Windows and Linux app (Electron). `desktop/ble` is its Bluetooth radio, one for each system; the Mac shares `ios/Strata/BLE.swift` |
| `ios` | The iPhone app (Swift) |
| `test`, `ci` | Tests |

**Android**, on Ubuntu: follow the comments in `build.sh`. You need your own signing key, and an app signed with a different key does not install over another.

**Mac, Windows and Linux**, on the system you build for, with Go and Node:

```sh
ci/desktop-parts.sh mac-arm64     # or mac-x64, linux-x64, linux-arm64, or win-x64 in Git Bash
cd desktop && npm ci && npx electron-builder --mac --arm64    # or --linux --x64, and so on
```

**iPhone**, on a Mac with Xcode and Go:

```sh
brew install xcodegen && cd ios && ./prepare.sh && xcodegen && open Strata.xcodeproj
```

Then choose your team under Signing & Capabilities, change the bundle identifier to one of your own, and run it on your iPhone.

### Tests

- `native/net/core/groups_test.go` and `test/GroupsTest.java` play hundreds of random histories in which several admins act at once and news arrives in any order, and check that everyone ends up with the same group.
- `test/desktop.sh DIR test-ai.mjs` connects a program to the AI assistant over MCP and has it answer messages and a real call between two copies. No test asks a real AI.
- `./test.sh` runs the cores over a private Tor network. `test/ui.sh DIR` drives the real screens; with `GO=0,2` in front, two of the four people use the Go core and two the Android one, so every message format is checked between them. Bluetooth is played by `test/air.py`, which decides who is in range of whom.
- `test/SaveTest.java` and `native/net/core/commit_test.go` check what happens when a device cannot store something, and who learns what about whom.
- `cd wallet && npm install && node build.mjs && node test.mjs` pays with every coin on simulated chains that apply the real networks' rules. No test moves real money.
- `native/net/transport/update_test.go` plays a GitHub that sends wrong, changed, older, incomplete and redirected updates. `desktop/test-update.mjs` replaces a real installed copy. After a release, the **Update check** workflow lets old copies on Mac, Windows and Linux find and install it over the real Tor network.
- GitHub builds each version on its own system. It installs the finished desktop app and tries to misuse it (`desktop/test-hardened.mjs`). Then it runs two copies against each other, and the iPhone app in the Simulator against a desktop, over the real Tor network. The finished app refuses the tools that tests use, so those runs use a copy built without that refusal (`ci/testable.sh`).

### Publishing

A release is only published if all tests pass and `ci/verify-apk.sh` agrees that the Android app is signed by the approved key and was built from the same source. The owner approves a key by setting the repository variable `APK_SIGNER_SHA256`; without it, nothing is published.

Then the owner runs `ci/sign-update.sh VERSION` on the computer that has the signing key. It checks every published file against the record of the build that made it, and signs the list into `release/update.txt`. Once that is on `main`, GitHub checks it again and attaches it to the release. **Only then do people's apps learn about the release.** What they are told about it is in `docs/WHATSNEW.txt`.

Whoever has the signing key can send an update to everyone, and without it nobody can. Keep it off GitHub, and keep a copy somewhere safe.

## Licence

[Apache 2.0](LICENSE). Tor, the fonts and the libraries used are under their own licences, listed in `assets/licenses.txt`.
