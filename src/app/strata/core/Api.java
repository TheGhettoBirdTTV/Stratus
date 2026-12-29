package app.strata.core;

import app.strata.core.Model.*;
import java.util.*;

/** Everything the screens can see or do, as JSON. Shared by the app and by the tests that drive the real screens. */
public final class Api {
    /** What only the phone can do. */
    public interface Refused { void because(String text); }

    public interface Platform {
        void withMic(Runnable then);
        boolean muted();
        boolean speaker();
        void setMuted(boolean on);
        void setSpeaker(boolean on);
        /** Loudness 0-100 of a peer, or of our own microphone for null. */
        int level(String fp);
        void share(String text);
        void copy(String text);
        void icon(String name);
        void look(String background, boolean light);
        void askCamera();
        void askMic();
        /** Offers the installed app itself to someone nearby or through another app. */
        void shareApp();
        /** Asks for the permission Bluetooth needs, if it is missing. */
        void askBluetooth();
        /** Puts a new version of the app in place. It was checked. */
        void install(String path);
        /** Lets the user choose where to put a decrypted copy. */
        void save(String blob, String name, String mime);
        boolean locked();
        /** Asks for the phone's PIN, pattern, password or fingerprint. */
        void confirm(String why, Runnable yes, Refused no);
        /** One of our own sounds, to be heard before it is chosen. */
        byte[] tune(String name) throws java.io.IOException;
        /** Runs something in the wallet engine, which belongs to this identity alone, and calls walletDone. */
        void engine(Profiles.Profile who, String job, String op, String args, String phrase);
        /** Runs a script in the page. */
        void push(String script);
    }

    private static final String[] LOOKS = {"garnet", "agate", "sulfur"};
    private final Profiles profiles;
    private final Platform phone;

    public Api(Profiles profiles, Platform phone) { this.profiles = profiles; this.phone = phone; }

    /** Whoever is on screen. */
    private Node node() { return profiles.current().node; }

    public String call(String method, String a, String b) {
        try {
            // Over the lock screen there is only the call.
            if (phone.locked() && !Arrays.asList("state", "levels", "answer", "hangup", "mute", "speaker", "look").contains(method)) return "{}";
            switch (method) {
                case "state": return state();
                case "chat": return chat(a);
                case "levels": return levels();
                case "name": node().setName(a); break;
                case "send": if (!b.trim().isEmpty()) node().sendText(a, b.trim()); break;
                case "read": node().markRead(a); break;
                case "invite": return obj("text", node().invite());
                case "resetInvite": node().invite(); node().resetInvite(); return obj("text", node().invite());
                case "readInvite": return person(node().readInvite(a));
                case "add": return obj("id", node().addContact(a).fp);
                case "accept": node().acceptRequest(a); break;
                case "decline": node().declineRequest(a); break;
                case "group": return obj("id", node().createGroup(a, Arrays.asList(b.split(","))).id);
                case "remove": node().remove(a, b.equals("fresh")); break;
                case "saveAgain": node().saveAgain(); break;
                case "verify": node().setVerified(a, "1".equals(b)); break;
                case "startCall": {
                    final String chat = a;
                    final Node n = node();
                    if (profiles.onCall() != null) throw new IllegalStateException("Finish your other call first.");
                    n.canCall(chat);
                    phone.withMic(new Runnable() { public void run() { try { n.startCall(chat); } catch (IllegalStateException e) { /* a call came in first */ } } });
                    break;
                }
                case "answer":
                    if (profiles.onCall() != null && profiles.onCall().node.callFull()) throw new IllegalStateException("This call is full. Up to 16 people can talk at once.");
                    phone.withMic(new Runnable() { public void run() { Profiles.Profile p = profiles.onCall(); if (p != null) p.node.answer(); } }); break;
                case "hangup": { Profiles.Profile p = profiles.onCall(); if (p != null) p.node.hangUp(); break; }
                case "update": {
                    Updates u = profiles.updates();
                    if (u == null) break;
                    if (a.equals("install")) phone.install(u.ready()); else u.look(true);
                    break;
                }
                case "switch": profiles.switchTo(a); break;
                case "newIdentity": {
                    String icon = node().setting("icon"), tone = node().setting("tone"), ring = node().setting("ring");
                    int n = profiles.all().size();
                    Profiles.Profile p = profiles.add(a);
                    // A different look by default, so it is obvious who you are being.
                    p.node.setSettings("look", LOOKS[n % LOOKS.length], "icon", icon, "tone", tone, "ring", ring);
                    break;
                }
                case "erase": profiles.erase(a); break;
                case "mute": phone.setMuted("1".equals(a)); break;
                case "speaker": phone.setSpeaker("1".equals(a)); break;
                case "share": phone.share(a); break;
                case "copy": phone.copy(a); break;
                case "set":
                    if (a.equals("wallet") || hidden(a)) break;
                    if (a.equals("bluetooth")) {
                        phone.askBluetooth();  // there is no switch: everyone helps carry. This only asks the phone to allow it.
                        break;
                    }
                    if (a.equals("tone") || a.equals("ring")) {
                        if (!b.isEmpty() && !b.equals("none") && !tune(b)) throw new IllegalArgumentException("Unknown sound");
                        for (Profiles.Profile p : profiles.all()) p.node.setSetting(a, b);
                        break;
                    }
                    if (!a.equals("icon")) { node().setSetting(a, b); break; }
                    for (Profiles.Profile p : profiles.all()) p.node.setSetting(a, b);
                    phone.icon(b);
                    break;
                case "tune": return tune(a) ? obj("data", Base64.getEncoder().encodeToString(phone.tune(a))) : "{}";
                case "look": phone.look(a, "1".equals(b)); break;
                case "camera": phone.askCamera(); break;
                case "mic":
                    if (profiles.onCall() != null) throw new IllegalStateException("Finish your call first.");
                    phone.askMic();
                    break;
                case "begin": return obj("blob", node().beginFile());
                case "bytes": node().addToFile(a, Base64.getDecoder().decode(b)); break;
                case "discard": node().discardFile(a); break;
                case "sendFile": {  // blob, kind, name, type, width, height, milliseconds, waveform, thumbnail, caption
                    String[] f = b.split("\n", 10);
                    node().sendFile(a, f[0], f[1], f[2], f[3], Integer.parseInt(f[4]), Integer.parseInt(f[5]), Integer.parseInt(f[6]),
                            Crypto.unhex(f[7]), Base64.getDecoder().decode(f[8]), f[9].trim());
                    break;
                }
                case "download": node().download(a, "1".equals(b)); break;
                case "join": node().join(a); break;
                case "groupAdd": node().addToGroup(a, Arrays.asList(b.split(","))); break;
                case "groupRemove": node().removeFromGroup(a, b); break;
                case "groupAdmin": node().setAdmin(a, b, true); break;
                case "groupMember": node().setAdmin(a, b, false); break;
                case "groupOwner": node().makeOwner(a, b); break;
                case "picture": node().setFace(a.isEmpty() ? null : Base64.getDecoder().decode(a)); break;
                case "get":
                    if (hidden(a)) throw new IllegalArgumentException("Unknown action");
                    return obj("value", node().setting(a));
                case "wallet": wallet(a, b); break;
                case "plans": return obj("plans", plans(a.isEmpty() ? null : a));
                case "plan": {  // chat, then: id or nothing, "meeting" or "task", time, minutes, title, notes
                    String[] f = b.split("\n", 6);
                    return obj("id", node().savePlan(f[0], a, f[1].equals("meeting"), f[4], f[5], Long.parseLong(f[2]), Integer.parseInt(f[3])));
                }
                case "planMark": node().markPlan(a, Integer.parseInt(b)); break;
                case "planDelete": node().deletePlan(a); break;
                case "shareApp": phone.shareApp(); break;
                case "deleteChat": node().deleteChat(a); break;
                case "delete": node().deleteMessage(a, b); break;
                case "save": {
                    Attachment f = node().file(a);
                    if (f == null || !f.done()) throw new IllegalStateException("That file is not here yet.");
                    phone.save(a, saveName(f), f.mime);
                    break;
                }
                case "sound": return sound(a);
                default: throw new IllegalArgumentException("Unknown action");
            }
            return "{}";
        } catch (Node.Unsaved e) {
            return obj("error", unsaved(method, a));
        } catch (IllegalArgumentException | IllegalStateException e) {
            return obj("error", e.getMessage());
        } catch (java.io.IOException e) {
            return obj("error", "That could not be read.");
        } catch (Exception e) {
            return obj("error", "That did not work. Try again.");
        }
    }

    private static boolean tune(String name) { return name.matches("(tone|ring)-[a-z]{1,20}"); }

    /** Never shown to the screens. */
    private static boolean hidden(String key) { return key.startsWith("mesh") || key.startsWith("ask:") || key.startsWith("resigned:"); }

    private String unsaved(String method, String a) {
        switch (method) {
            case "resetInvite": return "That did not work: the change could not be saved, so your old invite still works. Try again.";
            case "remove": return node().isBlocked(a) ? Node.STILL_BLOCKED : Node.NOT_SAVED;
            case "decline": return Node.STILL_BLOCKED;
            case "send": case "sendFile": return "That could not be saved, so it was not sent. This phone may be full.";
            case "saveAgain": return "It still cannot be saved. Make some space on this phone and try again.";
            case "verify": return "That could not be saved, so they are still shown as before. Try again.";
            case "accept": return "That could not be saved, so they are not a contact yet. Try again.";
            default: return Node.NOT_SAVED;
        }
    }

    // ---- the wallet. The page asks; the phrase never reaches it except to be shown on request. ----

    private static final List<String> OPEN = Arrays.asList("overview", "address", "check", "price", "quote", "broadcast", "status", "support");
    private final Map<String, Profiles.Profile> jobs = new java.util.concurrent.ConcurrentHashMap<String, Profiles.Profile>();
    private final Map<String, String> jobOps = new java.util.concurrent.ConcurrentHashMap<String, String>();

    private void wallet(final String job, String request) {
        final int cut = request.indexOf('\n');
        final String op = cut < 0 ? request : request.substring(0, cut), args = cut < 0 ? "{}" : request.substring(cut + 1);
        final Profiles.Profile p = profiles.current();
        jobs.put(job, p);
        jobOps.put(job, op);
        if (OPEN.contains(op)) { phone.engine(p, job, op, args, ""); return; }
        boolean fresh = op.equals("create") || op.equals("restore"), have = !p.node.setting("wallet").isEmpty();
        if (!fresh && !Arrays.asList("sign", "reveal", "forget").contains(op)) throw new IllegalArgumentException("Unknown action");
        if (fresh && have) throw new IllegalStateException("This identity already has a wallet.");
        if (!fresh && !have) throw new IllegalStateException("This identity has no wallet yet.");
        String[] q = quoted;
        String detail = "";
        if (op.equals("sign")) {
            // What the phone asks about comes from the engine that signs, not from the screens. Never ask without saying what for.
            if (q == null || jobs.get(job) != quotedFor || q[0].isEmpty() || q[1].isEmpty() || !q[0].equals(field(args, "id"))) { finish(job, obj("error", "That took a while and the numbers may have changed. Start the payment again.")); return; }
            detail = q[1];
        }
        phone.confirm(op.equals("sign") ? detail : op.equals("reveal") ? "Show the recovery phrase" : op.equals("forget") ? "Remove this wallet" : "Protect your wallet",
                new Runnable() { public void run() {
                    try {
                        if (op.equals("create") || op.equals("restore")) phone.engine(p, job, op, args, "");
                        else if (op.equals("sign")) phone.engine(p, job, op, args, p.vault.getPhrase());
                        else if (op.equals("reveal")) finish(job, obj("phrase", p.vault.getPhrase()));
                        else {
                            p.node.setSettings("wallet", "", "walletBtc", "", "walletLog", "", "walletSafe", "");
                            try { p.vault.forgetPhrase(); finish(job, "{}"); }
                            catch (Exception e) { finish(job, obj("error", "The wallet is gone from Strata, but its file could not be deleted from this phone.")); }
                        }
                    } catch (Node.Unsaved e) { finish(job, obj("error", Node.NOT_SAVED));
                    } catch (Exception e) { finish(job, obj("error", "The wallet's key could not be used. If you changed or removed this phone's screen lock, restore the wallet from its recovery phrase.")); }
                } }, new Refused() { public void because(String text) { finish(job, obj("error", text)); } });
    }

    /** The last payment the engine worked out, which is the only one it will sign: its number, and what it does in words. */
    private volatile String[] quoted;
    private volatile Profiles.Profile quotedFor;

    private static String field(String json, String name) {
        java.util.regex.Matcher m = java.util.regex.Pattern.compile("\"" + name + "\":\"([^\"\\\\]*)\"").matcher(json);
        return m.find() ? m.group(1) : "";
    }

    /** From the engine. phrase is only set when one was just made or restored. */
    public void walletDone(String job, String result, String phrase) {
        Profiles.Profile p = jobs.get(job);
        if (p == null) return;
        if ("quote".equals(jobOps.get(job))) { quotedFor = p; quoted = new String[]{field(result, "id"), field(result, "prompt")}; }
        if (!phrase.isEmpty()) {
            String op = jobOps.get(job);
            if (!"create".equals(op) && !"restore".equals(op)) return;
            try {
                p.vault.putPhrase(phrase);
                if ("restore".equals(op)) p.node.setSettings("wallet", result, "walletSafe", "1"); else p.node.setSetting("wallet", result);
            } catch (Exception e) {
                try { p.vault.forgetPhrase(); } catch (Exception again) { /* locked with a key of its own */ }
                result = obj("error", "The wallet could not be stored safely, so it was not created."); }
        }
        finish(job, result);
    }

    private void finish(String job, String result) {
        Profiles.Profile p = jobs.remove(job);
        jobOps.remove(job);
        // Never into the screen of another identity that has been switched to meanwhile.
        if (p != null && p == profiles.current()) phone.push("app.wallet(" + string(job) + "," + string(result) + ")");
    }

    private static String saveName(Attachment f) {
        if (!f.name.isEmpty()) return f.name;
        String day = new java.text.SimpleDateFormat("yyyy-MM-dd HH.mm.ss", Locale.US).format(new Date());
        return f.kind.equals("voice") ? "Voice message " + day + (f.mime.equals("audio/mp4") ? ".m4a" : ".webm") : "Photo " + day + ".jpg";
    }

    /** Voice messages are small and handed over whole; the page decodes them itself. */
    private String sound(String blob) throws java.io.IOException {
        Attachment f = node().file(blob);
        java.io.InputStream in = f == null || !f.kind.equals("voice") || f.size > 8 << 20 ? null : node().openFile(blob);
        if (in == null) throw new IllegalStateException("That message is not here yet.");
        byte[] all = new byte[(int) f.size];
        new java.io.DataInputStream(in).readFully(all);
        return obj("data", Base64.getEncoder().encodeToString(all));
    }

    /** Answers the page's picture requests: "blob/NAME" and "thumb/NAME". Null means refuse. */
    public Picture picture(String path) {
        try {
            if (phone.locked()) return null;
            if (path.startsWith("face/")) {
                for (Profiles.Profile p : profiles.all()) {
                    byte[] b = p.node.face(path.substring(5));
                    if (b != null) return new Picture("image/jpeg", new java.io.ByteArrayInputStream(b));
                }
                return null;
            }
            boolean thumb = path.startsWith("thumb/");
            if (!thumb && !path.startsWith("blob/")) return null;
            String blob = path.substring(path.indexOf('/') + 1);
            Attachment f = node().file(blob);
            if (f == null || !f.kind.equals("image")) return null;
            if (thumb) {
                String type = Node.imageType(f.thumb);
                return type == null ? null : new Picture(type, new java.io.ByteArrayInputStream(f.thumb));
            }
            String type = Node.imageType(node().firstPiece(blob));
            java.io.InputStream in = node().openFile(blob);
            return type == null || in == null ? null : new Picture(type, in);
        } catch (java.io.IOException e) { return null; }
    }

    public static final class Picture {
        public final String type;
        public final java.io.InputStream data;
        Picture(String type, java.io.InputStream data) { this.type = type; this.data = data; }
    }

    private String attachment(Message m) {
        Attachment f = m.file;
        if (f == null) return "null";
        boolean mine = m.from.equals(node().myFp);
        long sum = 0;
        int started = 0;
        for (String p : new ArrayList<String>(f.missing)) if (node().sentTo(f, p) > 0) { sum += node().sentTo(f, p) * 100L / f.pieces(); started++; }
        return obj("blob", f.blob, "kind", f.kind, "name", f.name, "size", f.size, "w", f.w, "h", f.h, "ms", f.ms, "wave", Crypto.hex(f.wave),
                "thumb", Node.imageType(f.thumb) != null, "done", f.done(), "wanted", f.wanted, "held", !mine && node().held(m.from, f), "gone", f.gone,
                "part", mine ? (started == 0 ? 0L : sum / started) : f.got * 100L / f.pieces(), "missing", f.missing.size());
    }

    private static String preview(Message m) {
        if (m == null) return "";
        String t = m.text.length() > 120 ? m.text.substring(0, 120) : m.text;
        if (m.file == null) return t;
        String what = m.file.kind.equals("voice") ? "Voice message" : m.file.kind.equals("image") ? "Photo" : m.file.name;
        return t.isEmpty() ? what : m.file.kind.equals("image") ? "Photo: " + t : t;
    }

    private String state() {
        Profiles.Profile on = profiles.onCall();
        Call k = on == null ? null : on.node.call();
        List<Profiles.Profile> everyone = profiles.all();
        String call = "null";
        if (k != null) {
            Node n = on.node;
            List<String> joined = new ArrayList<String>();
            for (String f : new ArrayList<String>(k.joined)) joined.add(obj("fp", f, "pic", phone.locked() ? "" : n.faceOf(f), "name", n.title(f), "online", n.online(f)));
            // Which identity is being called stays off the lock screen.
            call = obj("id", k.id, "chat", k.chat, "pic", phone.locked() ? "" : n.faceOf(k.chat), "name", n.title(k.chat), "group", n.group(k.chat) != null, "ringing", k.ringing,
                    "connected", k.connected, "since", k.since, "joined", joined, "muted", phone.muted(), "speaker", phone.speaker(),
                    "as", everyone.size() > 1 && !phone.locked() ? n.name() : "");
        }
        if (phone.locked()) return obj("locked", true, "call", new Raw(call), "look", node().setting("look"));
        List<String> people = new ArrayList<String>();
        for (Profiles.Profile p : everyone) people.add(obj("id", p.id, "name", p.node.name(), "fp", p.node.myFp, "pic", p.node.myFace(), "unread", p.node.unreadTotal(), "current", p == profiles.current()));
        List<String> chats = new ArrayList<String>(), requests = new ArrayList<String>();
        for (Group g : node().groups()) chats.add(summary(g.id, g.name, g, null));
        for (Contact c : node().contacts()) if (c.direct) chats.add(summary(c.fp, c.name, null, c));
        for (Contact c : node().requests()) requests.add(person(c));
        return obj("locked", false, "name", node().name(), "fp", node().myFp, "pic", node().myFace(), "tor", node().torPercent(), "ready", node().ready(),
                "look", node().setting("look"), "tone", node().setting("tone"), "ring", node().setting("ring"), "wallet", !node().setting("wallet").isEmpty(), "icon", node().setting("icon"), "internet", node().hasNetwork(), "unsaved", node().unsaved(),
                "bluetooth", new Raw(obj("state", profiles.radioState(), "near", node().nearCount())), "chats", chats, "requests", requests, "identities", people, "identity", profiles.current().id, "call", new Raw(call), "update", new Raw(profiles.updates() == null ? "null" : profiles.updates().show()));
    }

    private static String person(Contact c) { return obj("fp", c.fp, "name", c.name); }

    private String summary(String id, String name, Group g, Contact c) {
        List<Message> h = node().history(id);
        String by = node().invitedBy(id);
        Message m = h.isEmpty() || by != null ? null : h.get(h.size() - 1);
        return obj("id", id, "by", by == null ? "" : by, "pic", node().faceOf(id), "name", name, "group", g != null, "out", g != null && g.out, "admin", g != null && g.creator.equals(node().myFp) && g.members.size() > 1, "size", g == null ? 0 : g.members.size(), "online", g == null && node().online(id), "nearby", node().isNearby(id),
                "accepted", c == null || c.accepted, "verified", c != null && c.verified, "unread", node().unread(id), "hidden", node().hidden(id),
                "text", by != null ? "Invited by " + by : preview(m), "time", m == null ? 0L : m.time,
                "mine", m != null && m.from.equals(node().myFp), "note", m != null && m.note, "from", m == null ? "" : node().title(m.from));
    }

    private String chat(String id) {
        Group g = node().group(id);
        Contact c = node().contact(id);
        if (g == null && (c == null || !c.direct)) throw new IllegalArgumentException("This chat is gone.");
        List<String> messages = new ArrayList<String>(), members = new ArrayList<String>();
        for (Message m : node().history(id)) {
            boolean mine = m.from.equals(node().myFp);
            messages.add(obj("id", m.id, "note", m.note, "pic", node().faceOf(m.from), "text", m.text, "time", m.time, "mine", mine, "from", m.from, "name", mine ? "" : node().title(m.from),
                    "waiting", m.waiting.size(), "file", new Raw(attachment(m))));
        }
        if (g != null) for (String f : g.members) {
            boolean me = f.equals(node().myFp);
            members.add(obj("fp", f, "pic", node().faceOf(f), "admin", g.admin(f), "owner", f.equals(g.creator), "name", me ? node().name() : node().title(f), "me", me, "known", me || node().contact(f) != null && node().contact(f).direct, "online", me || node().online(f)));
        }
        String by = node().invitedBy(id);
        return obj("id", id, "by", by == null ? "" : by, "pic", node().faceOf(id), "name", node().title(id), "group", g != null, "out", g != null && g.out, "admin", g != null && !g.out && g.admin(node().myFp), "owner", g != null && g.creator.equals(node().myFp), "members", members, "online", g == null && node().online(id), "nearby", node().isNearby(id),
                "accepted", c == null || c.accepted, "verified", c != null && c.verified, "plans", plans(id), "messages", messages);
    }

    private List<String> plans(String chat) {
        Node n = node();
        List<String> r = new ArrayList<String>();
        for (Plan p : n.plans(chat)) {
            String by = p.meeting ? null : n.doneBy(p);
            Group g = n.group(p.chat);
            List<String> yes = new ArrayList<String>(), no = new ArrayList<String>(), quiet = new ArrayList<String>();
            if (p.meeting && !p.chat.isEmpty())
                for (String f : g != null ? g.members : Arrays.asList(n.myFp, p.chat)) {
                    int c = n.coming(p, f);
                    (c > 0 ? yes : c < 0 ? no : quiet).add(string(f.equals(n.myFp) ? "You" : n.title(f)));
                }
            r.add(obj("id", p.id, "chat", p.chat, "where", p.chat.isEmpty() ? "" : n.title(p.chat), "group", g != null, "meeting", p.meeting, "title", p.title, "notes", p.notes, "at", p.at, "mins", p.mins,
                    "created", p.created, "owner", p.owner.equals(n.myFp) ? "You" : n.title(p.owner), "change", n.canChange(p), "done", by == null ? "" : by.equals(n.myFp) ? "You" : n.title(by), "doneAt", by == null ? 0L : n.doneAt(p),
                    "coming", yes, "away", no, "unsaid", quiet, "me", p.meeting ? n.coming(p, n.myFp) : 0));
        }
        return r;
    }

    private String levels() {
        Call k = profiles.call();
        List<String> l = new ArrayList<String>();
        if (k != null) for (String f : new ArrayList<String>(k.joined)) l.add(obj("fp", f, "level", phone.level(f)));
        return obj("me", phone.level(null), "peers", l);
    }

    // ---- JSON output ----

    private static final class Raw { final String s; Raw(String s) { this.s = s; } }

    /** Lists hold ready-made JSON; strings are escaped. */
    static String obj(Object... kv) {
        StringBuilder s = new StringBuilder("{");
        for (int i = 0; i < kv.length; i += 2) {
            if (i > 0) s.append(',');
            quote(s, (String) kv[i]);
            s.append(':');
            Object v = kv[i + 1];
            if (v instanceof String) quote(s, (String) v);
            else if (v instanceof Raw) s.append(((Raw) v).s);
            else if (v instanceof List) {
                s.append('[');
                String sep = "";
                for (Object o : (List<?>) v) { s.append(sep).append(o); sep = ","; }
                s.append(']');
            } else s.append(v);
        }
        return s.append('}').toString();
    }

    /** A JavaScript string literal. */
    public static String string(String v) { StringBuilder s = new StringBuilder(); quote(s, v); return s.toString(); }

    private static void quote(StringBuilder s, String v) {
        s.append('"');
        for (int i = 0; i < v.length(); i++) {
            char c = v.charAt(i);
            if (c == '"' || c == '\\') s.append('\\').append(c);
            else if (c < 32 || c == '<' || c == 0x2028 || c == 0x2029 || c == 0x7f) s.append(String.format("\\u%04x", (int) c));
            else s.append(c);
        }
        s.append('"');
    }
}
