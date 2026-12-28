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
        /** creator: the admin, whose list of members is the one that counts. */
        public String id, name, creator;
        /** Goes up with every change; older lists arriving late are ignored. */
        int version = 1;
        /** We were removed: the history stays, nothing more can be said. */
        public boolean out;
        public final List<String> members = new ArrayList<String>();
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
