package app.strata.core;

import java.util.*;

public final class Model {
    public static final class Contact {
        public byte[] key;
        public String fp, name, onion = "";
        byte[] secret = new byte[0];
        /** false when we only know this person through a group. */
        public boolean direct;
        /** They have added us too, so messages can flow. */
        public boolean accepted = true;
        /** The user compared safety codes. */
        public boolean verified;
        /** Their picture: where it is stored, and what they say its hash is. */
        public String face = "";
        byte[] faceHash = new byte[0];
        /** Until then we are trying hard to reach them: the user has just done something that needs it. */
        long eager;
        long nextDial, delay, nextNear;
    }

    public static final class Group {
        /** creator: the owner, who says who the admins are. At first that is whoever made the group. */
        public String id, name, creator;
        /** Above that of every change we know of, so a new change can say that it came later. */
        int version = 1;
        /** We were removed: the history stays, nothing more can be said. */
        public boolean out;
        public final List<String> members = new ArrayList<String>();
        /** Whom the owner has made admins as well. */
        List<String> admins = new ArrayList<String>();
        /** The version in which the owner last decided who is what. */
        int roles;
        /** The owners' decisions, signed: every change of owner, and the last one. */
        List<Decision> proof = new ArrayList<Decision>();
        /** The version in which each person came or went; those who went stay in here. */
        Map<String, Integer> marks = new HashMap<String, Integer>();

        /** From those who left lately, signed. */
        List<Bye> byes = new ArrayList<Bye>();

        public boolean admin(String fp) { return members.contains(fp) && (creator.equals(fp) || admins.contains(fp)); }
        int mark(String fp) { Integer v = marks.get(fp); return v == null ? 0 : v; }

        /** Who becomes the owner when the owner has gone. */
        String heir() { for (String f : admins) if (members.contains(f)) return f; return members.get(0); }

        void take(Decision d) {
            // Of those that left the owner as it was, only the last is needed to follow the chain.
            int k = proof.size() - 1;
            if (k >= 0 && Crypto.fingerprint(proof.get(k).key).equals(proof.get(k).owner)) proof.remove(k);
            proof.add(d);
            if (proof.size() > Decision.MAX) proof.remove(0);
            creator = d.owner; admins = new ArrayList<String>(d.admins); roles = d.version;
        }

        /** Goes from the owner we know, by what each of them signed, to the present one. Stops at anything that does not fit. */
        boolean follow(List<Decision> chain) {
            boolean news = false;
            for (Decision d : chain) {
                if (d.version <= roles) continue;
                if (!Crypto.fingerprint(d.key).equals(creator) || !Crypto.verify(d.key, d.text(id), d.sig)) return news;
                take(d);
                version = Math.max(version, d.version);
                news = true;
            }
            return news;
        }

        /** Forgets those who went longest ago. */
        void tidy() {
            List<String> gone = new ArrayList<String>();
            for (String f : marks.keySet()) if (!members.contains(f)) gone.add(f);
            Collections.sort(gone, new Comparator<String>() { public int compare(String a, String b) { return marks.get(a) - marks.get(b); } });
            for (int i = 0; i < gone.size() - MAX_GONE; i++) marks.remove(gone.get(i));
        }
        static final int MAX_GONE = 200;
    }

    /** Someone saying that they left, as of the version they knew. Signed, so that anyone can pass it on. */
    static final class Bye {
        static final int MAX = 30;
        int version;
        byte[] key, sig = new byte[0];

        byte[] text(final String gid) {
            return Wire.build(new Wire.Writer() { public void write(java.io.DataOutputStream o) throws java.io.IOException { Wire.str(o, "strata group goodbye"); Wire.str(o, gid); o.writeInt(version); } });
        }
        void write(java.io.DataOutputStream o) throws java.io.IOException { o.writeInt(version); Wire.put(o, key); Wire.put(o, sig); }
        static Bye read(java.io.DataInputStream in) throws java.io.IOException {
            Bye b = new Bye();
            b.version = in.readInt(); b.key = Wire.get(in, 200); b.sig = Wire.get(in, 200);
            return b;
        }
    }

    /**
     * An owner saying who the owner and the admins are from now on. It is signed with their identity key, so it can reach
     * people through anyone, and nobody else can make one up.
     */
    static final class Decision {
        static final int MAX = 60;
        int version;
        String owner;
        List<String> admins = new ArrayList<String>();
        /** Of whoever was the owner before. */
        byte[] key, sig;

        byte[] text(final String gid) {
            return Wire.build(new Wire.Writer() { public void write(java.io.DataOutputStream o) throws java.io.IOException {
                Wire.str(o, "strata group decision"); Wire.str(o, gid); head(o);
            } });
        }
        private void head(java.io.DataOutputStream o) throws java.io.IOException {
            o.writeInt(version); Wire.str(o, owner); o.writeInt(admins.size());
            for (String f : admins) Wire.str(o, f);
        }
        void write(java.io.DataOutputStream o) throws java.io.IOException { head(o); Wire.put(o, key); Wire.put(o, sig); }

        static Decision read(java.io.DataInputStream in) throws java.io.IOException {
            Decision d = new Decision();
            d.version = in.readInt(); d.owner = Wire.str(in, 64);
            int n = in.readInt();
            if (n < 0 || n > Node.MAX_LIST) throw new java.io.IOException("bad list");
            for (; n > 0; n--) d.admins.add(Wire.str(in, 64));
            d.key = Wire.get(in, 200); d.sig = Wire.get(in, 200);
            return d;
        }
    }

    public static final class Message {
        public String id, chat, from, text;
        public long time;
        /** Not something anyone said, but what happened ("Dana left"). */
        public boolean note;
        public final Set<String> waiting = new HashSet<String>();
        /** null for plain text. */
        public Attachment file;
    }

    /** A task or a meeting. chat is empty for one that nobody else knows of. */
    public static final class Plan {
        public String id, chat, owner = "", title = "", notes = "";
        public boolean meeting, gone;
        /** at: the deadline (0 for none) or the start. */
        public long at, created;
        public int mins;
        /** Goes up with every change. 0: we have only heard someone's answer so far, not what it is about. */
        int version;
        /** Reminders up to this moment have been given. */
        long told;
        /** Whether a task is done, under ""; or who is coming to a meeting, by person. */
        final Map<String, Mark> marks = new HashMap<String, Mark>();
    }

    static final class Mark {
        String by;
        /** Counts up, so that everyone ends up with the same last word whatever order things arrive in. */
        int n;
        /** 1: done or coming. -1: not coming. 0: not done. */
        int value;
        long time;
        /** The start time the answer was about; if the meeting moves, people are asked again. */
        long about;

        boolean beats(Mark old) { return old == null || n > old.n || n == old.n && by.compareTo(old.by) > 0; }
    }

    /** A photo, voice message or file. The bytes live in Node.Storage under a random local name. */
    public static final class Attachment {
        public String blob, kind, name = "", mime = "";
        public long size;
        public int w, h, ms;
        public byte[] wave = new byte[0], thumb = new byte[0];
        /** Pieces we hold; everything for our own. */
        public int got;
        /** wanted: download it when possible. gone: the sender no longer has it. */
        public boolean wanted, gone;
        /** Recipients who do not have all of it yet. */
        public final Set<String> missing = new HashSet<String>();
        final Map<String, Integer> sent = new HashMap<String, Integer>();

        public int pieces() { return (int) ((size + Node.PIECE - 1) / Node.PIECE); }
        public boolean done() { return got >= pieces(); }

        void write(java.io.DataOutputStream o) throws java.io.IOException {
            Wire.str(o, kind); Wire.str(o, name); Wire.str(o, mime);
            o.writeLong(size); o.writeInt(w); o.writeInt(h); o.writeInt(ms);
            Wire.put(o, wave); Wire.put(o, thumb);
        }

        static Attachment read(java.io.DataInputStream in) throws java.io.IOException {
            Attachment a = new Attachment();
            a.kind = Wire.str(in, 16); a.name = Node.cleanName(Wire.str(in, 1024)); a.mime = Wire.str(in, 128);
            a.size = in.readLong();
            a.w = in.readInt(); a.h = in.readInt(); a.ms = in.readInt();
            a.wave = Wire.get(in, 64); a.thumb = Wire.get(in, Node.MAX_THUMB);
            if (a.size < 1 || a.size > Node.MAX_FILE || a.w < 0 || a.h < 0 || a.ms < 0) throw new java.io.IOException("bad attachment");
            if (!a.mime.matches("[a-z0-9]+/[a-z0-9.+-]+")) a.mime = "application/octet-stream";
            if (!a.kind.equals("image") && !a.kind.equals("voice")) a.kind = "file";
            return a;
        }
    }

    /** A reliable item still to be acknowledged by one peer. */
    static final class Pending {
        String id, peer;
        byte[] record;
    }

    /** One encrypted connection. */
    /** What we have asked a peer for and not received yet. */
    static final class Fetch {
        String blob;
        int next;
        long at;
    }

    static final class Conn {
        long id, born;
        String fp;
        boolean outgoing, guest, hello;
        /** Over Bluetooth. */
        boolean nearby;
    }

    public static final class Call {
        public String id, chat;
        public boolean ringing, outgoing, connected;
        public final Set<String> joined = new HashSet<String>();
        public long since;
        long started;
        byte[] tag;
        int seq;
    }
}
