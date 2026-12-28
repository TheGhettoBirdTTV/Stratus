# Strata user guide

This describes the Android app. The others work the same way, except where [the README](../README.md#how-the-versions-differ) says so.

## First use
1. Install `Strata.apk`. It updates 0.2 and later in place and keeps contacts and chats. (From 0.1, uninstall first.)
   Tasks and meetings need 0.8 on everyone's phone; people with an older version get them once they update.
   Money in a chat needs 0.7 on both phones. Text and calls work with 0.3, but attachments only reach people who have 0.4 or later.
2. Type a name and wait for the connection bar to finish. The first time can take a minute or so.
3. **Add someone**: they scan your code, or you send them the invite. Only one of you needs to do this;
   the other gets a request to accept.
4. Tap a name in a chat to compare safety codes.

## How it connects
- Each phone runs Tor and is reached at its own private onion address. Everything, calls included, goes through Tor, so
  routers and carrier networks do not get in the way and **nobody you talk to can learn your IP address**.
  Version 0.2's direct calls, address lookup servers and Wi-Fi discovery are removed, not just switched off.
- The cost is a delay on calls, usually noticeable, that varies with the Tor network.
- It cannot connect where Tor itself is blocked. Bridges are not supported.
- There is no push service. The other phone must be on with Strata running; messages wait on yours until then.

## Bluetooth backup

- With no internet at all, the chat list says **No internet** and Strata looks for people nearby. Chats then say **Connected over Bluetooth**.
- Messages, voice messages, photos up to 1 MB, tasks and meetings work. Calls, larger files and the wallet wait for the internet.
- It reaches further than your own Bluetooth: up to seven hops, through any devices running Strata, also strangers'. They pass on
  sealed packets and cannot read them or tell who they are for. Yours does the same for others, by default and also while you are online.
- There has to be a complete chain of devices at that moment. Nobody in between keeps a message for later; it waits on your phone.
- Your contacts recognise your device once you have connected over the internet with version 0.9 or later at both ends. A new person can also scan your
  invite with no internet, if your Strata has been online at least once.
- Only the identity on screen takes part, so that nobody nearby can tell that two identities share a device.
- Strata also switches when a Wi-Fi is connected but leads nowhere. Noticing that can take a few minutes.
- Turn it off under **Profile and settings, Bluetooth backup**. That also stops your device from helping others.
- **Permissions:** Android 12 and newer ask for "Nearby devices". Android 8 to 11 guard Bluetooth with the location permission, and location must be
  switched on for it to work; Strata never reads your location. iPhone, Mac and Windows ask for Bluetooth or have a switch for it in their settings.

## Several identities
- Tap your stone, then **Add an identity**: up to five, each with its own key, address, invite, contacts, chats, files and look.
  Switch the same way. All of them stay reachable; a dot shows when another one has something new.
- Someone who knows two of them sees two unrelated people. Each uses separate Tor circuits, so they cannot be matched by
  their connection. What can still give you away: both going on and offline at the same moments (they share a phone), one
  being busy during the other's call, your voice, or using the same name or photos.
- The phone's lock screen never says which identity a call is for. Anyone who can unlock the phone and open Strata sees them all.
- **Erase** destroys an identity's keys, chats and files on this phone, and its address. Nobody is told.

## Groups
- Whoever makes a group is its admin, and can add people (who have accepted them), remove people, or make someone else admin:
  tap the group's name, then a person. There is one admin at a time.
- Anyone can leave at any time. If the admin leaves, whoever has been there longest takes over.
- New people see only what is said after they join. Removed people keep what they already have and get nothing more.
- Changes come from the admin's phone, so someone who is offline learns of them when both are next connected. Until then
  their phone may still send to a person who was removed.

## Tasks
- In a group, the **admin** adds tasks (**+**, then **Task**), with a deadline if wanted, and can change or delete them.
  **Any member** can finish or reopen one; the chat says who did.
- Everyone in the group gets a notification for a new task, a changed deadline and a finished task, and reminders a day before,
  an hour before and when the deadline passes. Finished tasks stop reminding.
- If the admin changes, the tasks go with the role. New members get the existing tasks, without old notifications.

## Calendar and meetings
- The calendar button on the first screen shows meetings and deadlines from all chats of the current identity, and private entries
  that never leave the phone. The number on it counts what is overdue or on today.
- Anyone can call a meeting in a group or with one person. People answer **Going** or **Not going**; if the time moves they are asked
  again. Whoever called it, or the group's admin, can change or cancel it. From 15 minutes before, it offers to start the call.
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
- Photos and voice messages download by themselves; files wait for a tap. A broken download carries on where it stopped.
- They go straight from the sender's phone, so **both phones must be connected** while something downloads, and Tor is
  slow: expect minutes for big files. Transfers wait during calls.
- Deleting removes the copy on your phone only, not theirs.

## Wallet (test coins only in this build)
Tap your stone, then **Wallet**. Each identity can have its own, for Bitcoin, Ethereum and Solana.
- **This build only uses test networks** (Bitcoin signet, Ethereum Sepolia, Solana devnet). Never send real coins to its addresses.
- Write the 12-word recovery phrase on paper. It is the only way back if the phone is lost, and works in other standard wallets.
- The phrase is locked by a hardware-backed key where the phone has one, usable for one minute after the phone's screen lock is passed.
  Every payment asks for the lock. Removing the screen lock destroys that key; restore from the phrase.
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

**Real coins.** `cd wallet && npm install && REAL=1 node build.mjs` builds an engine that accepts the real networks; `NET` in `assets/ui/wallet.js`
and the "test coins" wording there must change with it. Before that: live test-network trials, an independent security review and legal advice.

## Deleting chats
Hold a chat in the list, or tap the name inside it, then **Delete chat**. The messages, photos and files go; the person or
group stays under **Everyone you know**, and the chat comes back when either of you says something new.
To cut someone off, use **Block and delete** or **Leave group**.

## Security design
- **Connections:** mutual TLS 1.3 from Go's standard library, restricted to the X25519 + ML-KEM-768 post-quantum
  hybrid key exchange and AES-256-GCM. Anything weaker is refused. No certificate authorities: contacts are pinned by key.
- **Identity:** an ECDSA P-256 key that never leaves the Android Keystore. Its signatures are not post-quantum, so a
  future quantum computer could impersonate someone but not decrypt recorded traffic.
- **Requests:** an invite carries a secret. A stranger with it can only ask to connect: one short request, no messages or
  calls, on a connection that closes after 30 seconds. Declined and blocked people cannot ask again. A new invite kills the old one.
- **Forward secrecy:** new keys per connection, replaced hourly outside calls.
- **Screens:** drawn in a web view that is refused all network access and only runs files inside the app. Message text is never
  treated as code. Over the lock screen the app hands out the current call and nothing else.
- **Attachments:** travel inside the same encrypted connection, only to the people in that chat, and are stored in separately sealed
  32 KB pieces. Photos are identified by content, not by what the sender claims, and names are cleaned of tricks.
- **On the phone:** one AES-256-GCM layer under a Keystore-wrapped key. The Tor address key is only protected by
  Android's own storage encryption; stealing it would not let anyone read messages or pass as you.
- **Why not 256 layers:** version 0.1's layers all came from one secret, so they added cost and home-made protocol code
  but no real strength. They are gone.

## What it does not protect against

- **People within Bluetooth range** can tell that a device here runs Strata, and roughly how much it sends. They cannot tell whose it is or what it says.
  Your contacts can, and so can anyone who holds your current invite; **Make a new invite** ends that for the old one, and blocking someone changes the codes.
  Someone nearby can also disturb the radio or flood it. If being noticed is a danger, turn the backup off.
- It has **not been independently audited**. Do not rely on it where a failure could endanger someone.
- A compromised or unlocked phone, or a swapped invite if you skip the safety code.
- Your internet provider or Wi-Fi owner can tell that you use Tor, but not that it is Strata or who you talk to.

## Limits
Voice calls only, no video. Groups up to 16; a group message goes from the sender to each member, so both must be
online at some point together. Staying connected uses extra battery and some data.

