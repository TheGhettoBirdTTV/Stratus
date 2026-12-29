# Strata user guide

This describes the Android app. The others work the same way, except where [the README](../README.md#how-the-versions-differ) says so.

## First use
1. Install `Strata.apk`. It updates 0.2 and later in place and keeps contacts and chats. (From 0.1, uninstall first.)
   Tasks and meetings need 0.8 on everyone's phone; people with an older version get them once they update.
   Money in a chat needs 0.7 on both phones. Text and calls work with 0.3, but attachments only reach people who have 0.4 or later.
2. Type a name and wait for the connection bar to finish. The first time can take a minute or so.
3. **Add someone**: they scan your code, or you send them the invite. Only one of you needs to do this;
   the other gets a request to accept.
4. Tap a name in a chat to compare safety codes. Do it **in person or on a call where you know the voice**, not in the chat that carried the
   invite: whoever could swap the invite on its way could swap the code too.

## How it connects
- Each phone runs Tor and is reached at its own private onion address. Everything, calls included, goes through Tor, so
  routers and carrier networks do not get in the way and **the people you talk to do not see your IP address**.
  Version 0.2's direct calls, address lookup servers and Wi-Fi discovery are removed, not just switched off.
- The cost is a delay on calls, usually noticeable, that varies with the Tor network.
- It cannot connect where Tor itself is blocked. Bridges are not supported.
- There is no push service. The other phone must be on with Strata running; messages wait on yours until then.

## Bluetooth network

- With no internet at all, the chat list says **No internet** and Strata looks for people nearby. Chats then say **Connected over Bluetooth**.
- Messages, voice messages, photos up to 1 MB, tasks and meetings work. Calls, larger files and the wallet wait for the internet.
- It reaches further than your own Bluetooth: through any number of devices running Strata, also strangers'. They pass on
  sealed packets and cannot read them or tell who they are for. Only the person a message is for can open it. Yours does the same for others, all the time.
- There has to be a complete chain of devices at that moment. Nobody in between keeps a message for later; it waits on your phone.
- **0.10 does not talk Bluetooth with older versions**, which stop after seven hops. Update everyone.
- The further away someone is, and the more devices take part, the longer a message takes. Bluetooth is slow, and everyone shares it.
- Your contacts recognise your device once you have connected over the internet with version 0.9 or later at both ends. A new person can also scan your
  invite with no internet, if your Strata has been online at least once.
- Only the identity on screen takes part, so that nobody nearby can tell that two identities share a device.
- Strata also switches when a Wi-Fi is connected but leads nowhere. Noticing that can take a few minutes.
- Every device helps carry, so there is no switch for it in Strata. To stop it, switch off Bluetooth on the device or take the permission away from Strata.
- **Permissions:** Android 12 and newer ask for "Nearby devices". Android 8 to 11 guard Bluetooth with the location permission, and location must be
  switched on for it to work; Strata never reads your location. iPhone, Mac, Windows and Linux ask for Bluetooth or have a switch for it in their settings.

## App lock (Mac, Windows and Linux)

- Under **Profile and settings, App lock** you can set a password. Strata then asks for it when it starts, and locks by itself when nobody uses the
  computer for a while (five minutes unless you change it), when the computer locks or sleeps, and when you choose **Lock now**.
- While locked it still receives messages and rings for calls, but shows nothing else.
- The password also protects Strata's files: without it, the key to them cannot be opened, not even by other programs in your account.
  It **cannot be reset**. The wallet's password is a separate one.
- Phones have no lock of their own in Strata. Use the phone's screen lock.

## AI assistant (Mac, Windows and Linux)

[The README](../README.md#ai-assistant) says what it is and what to consider first. It is off until you switch it on.

1. **Profile and settings, AI assistant**: switch it on. It belongs to the identity on screen; your others are not affected.
2. Under **Chats it may see**, choose for each chat whether it can read, or read and reply. The same choice is in each chat's own details.
3. To have it **answer by itself**, install [Claude Code](https://code.claude.com/docs) or [Codex](https://developers.openai.com/codex), sign in there once, and choose it here. Your plan's limits
   with them apply. It waits about three seconds before it answers, and stays silent if you answer first. In a group it only speaks when someone writes `@ai` or `@` and your name.
4. **Take calls too** makes it pick up after about six seconds if you do not. During a call, **Take over** gives it to you.
5. Or press **Connect Claude** or **Connect ChatGPT**, restart that app, and tell it what to do, such as "Wait for messages in Strata and answer them until I am back". It works for as long as that
   conversation goes on. Those apps may ask you before each action; you can allow Strata's tools there for good. Before Strata changes their settings file it keeps a copy next to it, ending in `.before-strata`.

- It sends at most 20 messages in ten minutes to one chat, and never answers another AI that marks its messages as Strata does.
- On Linux it speaks with `espeak-ng`, which the `.deb` brings along. With the AppImage, install it yourself.
- It goes on while Strata is locked. Quit Strata, or switch the assistant off, to stop it.

## Sounds

**Profile and settings, Sounds** has eight sounds for messages and reminders and eight ringtones. Tap one to hear it. They apply to every identity on the
device, so that a sound never tells which one it is for. On Android and iPhone, silent mode and the volume keys apply as usual. On a computer, Strata plays them
itself, so a "do not disturb" mode does not stop them; choose **The computer's own** or **No sound** if you want that.

## If something cannot be saved

If your device is full, Strata says **Not saved** at the top until it works again, and keeps trying. Meanwhile nothing is half done: a message that cannot be stored is
not confirmed, so it waits with its sender; your own message is not sent; a new invite is not made. Blocking someone holds at once, but if Strata restarts before it could
be saved, it may be gone, and the warning says so.

## On Linux

- **Your key** is kept in the desktop's keyring (GNOME Keyring or KWallet). A desktop without one makes you choose a password for Strata, which it
  asks for at each start. It cannot be reset.
- **Closing the window** keeps Strata running, so that people can reach you. Quit with **Ctrl+Q** in the window, or from its icon in the panel or menu.
  Some desktops, such as plain GNOME, do not show panel icons.
- **Start when I sign in** is in the menu of the panel icon.
- **Bluetooth** needs BlueZ, which nearly every desktop has. If Bluetooth is off, Strata can switch it on for you.
- **Screenshots and screen sharing** can show Strata. Linux gives apps no way to prevent it.
- **To remove it:** `sudo apt remove strata`, or delete the AppImage and `~/.local/share/applications/strata.desktop`. Your data stays in `~/.config/Strata`
  until you delete that too.

## Updates

- Strata looks for a new version when it starts and every few hours. **Settings, Updates** shows what it found, and **Check for updates** looks now.
- **Mac and Windows:** the new version is fetched by itself and installed when you quit Strata. **Restart** installs it at once. If Strata is locked with a password,
  you give the password after the restart. Never during a call.
- **Linux:** the same with the AppImage. The `.deb` is installed when you choose **Restart** and give your computer's password.
- **Android:** fetched by itself on Wi-Fi. Tap **Install**, and the first time allow Strata to install apps. On Android 12 or newer it can then update on its own while you are not using it.
- **iPhone:** Strata tells you, and opens the download page. Apple does not let it do more.
- If Strata cannot check, it tries again by itself. Nothing is installed that it could not verify.

## Several identities
- Tap your stone, then **Add an identity**: up to five, each with its own key, address, invite, contacts, chats, files and look.
  Switch the same way. All of them stay reachable; a dot shows when another one has something new.
- Someone who knows two of them sees two unrelated people. Each uses separate Tor circuits, so they cannot be matched by
  their connection. What can still give you away: both going on and offline at the same moments (they share a phone), one
  being busy during the other's call, your voice, or using the same name or photos.
- They share one Tor program and one network connection. Someone watching your internet connection closely enough might still connect them.
- The phone's lock screen never says which identity a call is for. Anyone who can unlock the phone and open Strata sees them all.
- **Erase** deletes an identity's keys, chats and files from this phone, and its address. Nobody is told. If it is interrupted or a file cannot be deleted, Strata says so
  and finishes at the next start. It cannot promise that a storage chip keeps no old copy; without the keys, those are unreadable.

## Groups
- A group can have up to 100 people. Whoever makes it is its **owner**, and can make others **admins**: tap the group's name, then a person.
- **Admins** can add people (who have accepted them) and remove them, and give the group tasks. **Only the owner** can appoint or remove admins, or hand the group over.
  Two admins can make changes at the same moment without undoing each other.
- **You are asked first.** When someone adds you, the group shows as an invitation with who is in it. Until you join, it does not ring, notify or fetch anything, and people in
  it whom you do not know cannot connect to you. They cannot see whether you joined except by you being there.
- Anyone can leave at any time. If the owner leaves, an admin takes over, or whoever has been there longest.
- New people see only what is said after they join. Removed people keep what they already have and get nothing more.
- Changes come from the phone of whoever made them, so someone who is offline learns of them when both are next connected. Until then
  their phone may still send to a person who was removed.
- **In a big group** your phone sends each message to everyone separately, and keeps a connection to everyone who is online. With many people that takes minutes, data and
  battery, and a large file goes out once for each of them. Up to 16 people can talk in a call at once.
- Everyone should have 0.10: older versions refuse groups of more than 16 and take changes only from the owner.

## Tasks
- In a group, the **admins** add tasks (**+**, then **Task**), with a deadline if wanted, and can change or delete them.
  **Any member** can finish or reopen one; the chat says who did.
- Everyone in the group gets a notification for a new task, a changed deadline and a finished task, and reminders a day before,
  an hour before and when the deadline passes. Finished tasks stop reminding.
- New members get the existing tasks, without old notifications.

## Calendar and meetings
- The calendar button on the first screen shows meetings and deadlines from all chats of the current identity, and private entries
  that never leave the phone. The number on it counts what is overdue or on today.
- Anyone can call a meeting in a group or with one person. People answer **Going** or **Not going**; if the time moves they are asked
  again. Whoever called it, or an admin of the group, can change or cancel it. From 15 minutes before, it offers to start the call.
- Reminders come an hour and ten minutes before, except to people who are not going. Times show in each phone's own time zone.
- Each phone makes its own reminders, so they work without a connection. News of a change needs both phones connected, like messages.
- Notifications never show names or titles. Some phones delay alarms from apps they put to sleep; exclude Strata from battery saving.

## Pictures
Each identity can have one. Only people who have accepted each other see them, never people who merely share a group, and
hidden photo details are removed. The frame around a picture is the person's own stone, drawn from their key.

## Giving someone the app
**Add someone**, then **Share the app**, sends your installed copy (the same signed file) through any app that accepts it.

## Voice messages, photos and files
- **Voice messages:** tap the microphone, talk, tap send. Up to 5 minutes, about 180 KB a minute.
- **Photos:** redrawn at up to 2048 pixels before sending, which removes location, time and camera details.
- **Files:** up to 100 MB, sent exactly as they are, details inside included.
- Photos and voice messages from your contacts download by themselves. Files, and anything from people in a group who are not your contacts, wait for a tap. A broken download carries on where it stopped.
- They go straight from the sender's phone, so **both phones must be connected** while something downloads, and Tor is
  slow: expect minutes for big files. Transfers wait during calls.
- Deleting removes the copy on your phone only, not theirs.
- A copy you **save** is a normal file outside Strata. Windows and macOS are told that it came from the internet, and check it when you open it.

## Wallet
Tap your stone, then **Wallet**. Each identity can have its own, for Bitcoin, Ethereum and Solana.
- **These are real coins.** You put them in yourself: choose **Receive** and send to that address from an exchange or another wallet. Send only the coin it names, on its own
  network. Tokens, and Ethereum on other networks such as Base or Arbitrum, do not show up. Try a small amount first.
- **Nobody independent has checked this wallet.** Keep only what you could afford to lose in it. Payments cannot be undone, by anyone.
- Wallets made before 0.9.2 held test coins, which were worth nothing and are no longer shown. The same recovery phrase now opens real addresses. A phrase that you used
  carelessly for test coins should not hold real ones: remove that wallet and make a new one.
- Write the 12-word recovery phrase on paper. It is the only way back if the phone is lost, and works in other standard wallets.
- The phrase is locked by a key in Android's key store (backed by hardware where the phone has it, which Strata does not check), usable for one minute after the phone's screen lock is passed.
  Every payment asks for the lock, and that question names the amount, the address and the total. **Read it there:** it comes from the part that signs, not from the screens. Removing the screen lock destroys that key; restore from the phrase.
- **In a chat**, tap **+**, then **Money**, to offer or ask for an amount. Addresses are only shared when their owner agrees.
  A "Says they paid you" card is only a claim: your balance is the proof.
- Prices, balances and payments go through Tor to public servers (listed in `native/net/transport/http.go`). They see wallet addresses but
  not your IP address. All payments on these networks are public for good.

**Service fee.** Taken out of the amount sent, by its value in US dollars, and shown before confirming:

| Amount | Fee | | Amount | Fee |
|---|---|---|---|---|
| up to $10 | 0.75% | | up to $5,000 | 0.30% |
| up to $100 | 0.65% | | up to $10,000 | 0.20% |
| up to $500 | 0.50% | | over $10,000 | 0.10% |
| up to $1,000 | 0.40% | | | |

- The rate applies to the whole amount. If no price can be fetched, nothing can be sent.
- The network's own fee is on top. Ethereum needs a second small transaction for the service fee, and the sender pays for both.
- Bitcoin does not carry outputs under 294 satoshi, so when the fee is smaller (payments under about $40, depending on the price) none is taken.
- Solana refuses a first payment to an empty address if it is tiny. Until the fee address holds a little SOL, small fees are not taken.
- **Support Strata** (under your stone) shows the developer's addresses. Payments to them carry no service fee.
- If a payment ends "unclear", choose **Try sending it again** on that payment: it is the same signed transaction and cannot pay twice.

## Deleting chats
Hold a chat in the list, or tap the name inside it, then **Delete chat**. The messages, photos and files go; the person or
group stays under **Everyone you know**, and the chat comes back when either of you says something new.
To cut someone off, use **Block and delete** or **Leave group**. Blocking ends direct messages and calls. If you are both in a group, you still see each other's
messages there until you leave it or, as an admin, remove them. Someone who still has your current invite can also tell when your device is nearby over Bluetooth; tick
**Make a new invite too** to end that. If you blocked someone before 0.9.2 while sharing a group, Strata has changed your Bluetooth code once more by itself.

## Security design
- **Connections:** mutual TLS 1.3 from Go's standard library, restricted to the X25519 + ML-KEM-768 post-quantum
  hybrid key exchange and AES-256-GCM. Anything weaker is refused. No certificate authorities: contacts are pinned by key.
  Go has no official setting for the cipher in TLS 1.3, so Strata narrows a list inside the library, and refuses the connection if anything else was agreed. That list is shared
  by the whole program, so the wallet's HTTPS uses AES-256-GCM too where a server offers TLS 1.3. If a new version of Go changes this, connections fail instead of weakening.
- **The wallet's servers** are checked by certificate authorities, as in a browser, or are onion addresses. That is separate from how people are checked.
- **Over Bluetooth**, a device answers only callers that know its contact code or invite, using Encrypted Client Hello, a standard part of TLS (RFC 9849).
- **Identity:** an ECDSA P-256 key made in the Android Keystore, which does not give it out. Whether hardware backs it depends on the phone, and Strata does not check. Its signatures are not post-quantum, so a
  future quantum computer could impersonate someone but not decrypt recorded traffic.
- **Requests:** an invite carries a secret. A stranger with it can only ask to connect: one short request, no messages or
  calls, on a connection that closes after 30 seconds. Declined and blocked people cannot ask again. A new invite kills the old one, but your onion address stays
  the same: someone who had it can still try to connect, and is turned away. Connections that say nothing make room for others, so they cannot keep people out.
- **Forward secrecy:** new keys per connection. Strata also aims to replace each connection about once an hour, on a best-effort basis: a call puts it off until it is over, and so does a
  device that cannot connect again.
- **Screens:** drawn in a web view that is refused all network access and only runs files inside the app. Message text is never
  treated as code. Over the lock screen the app hands out the current call and nothing else.
- **Updates:** the list of a release's files is signed (RSA-3072, PSS, SHA-256) with the key that has always signed the Android app, and every Strata has its public half built in. A file is only used if its size
  and SHA-256 are on that list, and only a higher version is accepted. The check goes through Tor on circuits of its own. GitHub sees that someone asks for Strata, not who. Someone who controls GitHub or the way there
  can keep an update from you, but not give you a false one.
- **Attachments:** travel inside the same encrypted connection, only to the people in that chat, and are stored in separately sealed
  32 KB pieces. Photos are identified by content, not by what the sender claims, and names are cleaned of tricks.
- **On the phone:** messages, contacts and attachments have one AES-256-GCM layer under a Keystore-wrapped key. Tor's own files, the Tor address keys among them, and the list of
  identities are only protected by the system's own storage encryption. Someone who steals an address key could take over your address, and see who tries to reach you,
  but not read messages or pass as you.
- **On a computer:** the finished app refuses debuggers, scripts from other programs and changed program files. A program with full control of your account can still harm it.
- **Why not 256 layers:** version 0.1's layers all came from one secret, so they added cost and home-made protocol code
  but no real strength. They are gone.

## What it does not protect against

- **People within Bluetooth range** can tell that a device here runs Strata, and roughly how much it sends. They cannot tell whose it is or what it says.
  Your contacts can, and so can anyone who holds your current invite; **Make a new invite** ends that for the old one, and blocking someone changes the codes.
  Someone nearby can also disturb the radio or flood it. If being noticed is a danger, switch off Bluetooth on the device: Strata itself always takes part.
- It has **not been independently audited**. Do not rely on it where a failure could endanger someone.
- Someone who can watch large parts of the internet at once may connect people by timing, in spite of Tor.
- A compromised or unlocked device, or a swapped invite if you skip the safety code.
- Your internet provider or Wi-Fi owner can tell that you use Tor, but not that it is Strata or who you talk to.

## Limits
Voice calls only, no video. Groups up to 100; a group message goes from the sender to each member, so both must be
online at some point together. Staying connected uses extra battery and some data.

