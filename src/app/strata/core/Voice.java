package app.strata.core;

import java.util.TreeMap;

/** Voice framing: IMA ADPCM (4:1, constant size, so frame sizes reveal nothing about speech) and a jitter buffer. */
public final class Voice {
    public static final int RATE = 16000, SAMPLES = 320, ENCODED = 4 + SAMPLES / 2;

    private static final int[] INDEX = {-1, -1, -1, -1, 2, 4, 6, 8};
    private static final int[] STEP = {7, 8, 9, 10, 11, 12, 13, 14, 16, 17, 19, 21, 23, 25, 28, 31, 34, 37, 41, 45, 50, 55, 60, 66,
        73, 80, 88, 97, 107, 118, 130, 143, 157, 173, 190, 209, 230, 253, 279, 307, 337, 371, 408, 449, 494, 544, 598, 658, 724, 796,
        876, 963, 1060, 1166, 1282, 1411, 1552, 1707, 1878, 2066, 2272, 2499, 2749, 3024, 3327, 3660, 4026, 4428, 4871, 5358, 5894,
        6484, 7132, 7845, 8630, 9493, 10442, 11487, 12635, 13899, 15289, 16818, 18500, 20350, 22385, 24623, 27086, 29794, 32767};

    private int predictor, index;

    private int step(int code) {
        int s = STEP[index], d = s >> 3;
        if ((code & 4) != 0) d += s;
        if ((code & 2) != 0) d += s >> 1;
        if ((code & 1) != 0) d += s >> 2;
        predictor = Math.max(-32768, Math.min(32767, (code & 8) != 0 ? predictor - d : predictor + d));
        index = Math.max(0, Math.min(88, index + INDEX[code & 7]));
        return predictor;
    }

    /** Each frame carries the codec state it starts from, so a lost frame does not damage the next. */
    public byte[] encode(short[] pcm) {
        byte[] out = new byte[ENCODED];
        out[0] = (byte) (predictor >> 8); out[1] = (byte) predictor; out[2] = (byte) index;
        for (int i = 0; i < SAMPLES; i++) {
            int diff = pcm[i] - predictor, code = 0, s = STEP[index];
            if (diff < 0) { code = 8; diff = -diff; }
            if (diff >= s) { code |= 4; diff -= s; }
            if (diff >= s >> 1) { code |= 2; diff -= s >> 1; }
            if (diff >= s >> 2) code |= 1;
            step(code);
            out[4 + i / 2] |= (byte) (i % 2 == 0 ? code << 4 : code);
        }
        return out;
    }

    public static short[] decode(byte[] in) {
        if (in.length != ENCODED) return null;
        Voice v = new Voice();
        v.predictor = (short) ((in[0] << 8) | (in[1] & 255));
        v.index = Math.max(0, Math.min(88, in[2]));
        short[] pcm = new short[SAMPLES];
        for (int i = 0; i < SAMPLES; i++) pcm[i] = (short) v.step(i % 2 == 0 ? (in[4 + i / 2] >> 4) & 15 : in[4 + i / 2] & 15);
        return pcm;
    }

    /** Smooths uneven arrival. Delay starts low and grows only as far as the network needs, up to 1.2 s over Tor. */
    public static final class Jitter {
        private static final int MIN = 4, MAX = 60;
        private final TreeMap<Integer, byte[]> frames = new TreeMap<Integer, byte[]>();
        private int next, target = MIN, good;
        private boolean filling = true;

        public synchronized void push(int seq, byte[] frame) {
            if (!filling && seq - next < 0) return;
            frames.put(seq, frame);
            if (frames.size() > 2 * target + 10) {  // too far behind: catch up
                while (frames.size() > target) frames.pollFirstEntry();
                next = frames.firstKey();
            }
        }

        /** Called every 20 ms; null means play silence. */
        public synchronized byte[] poll() {
            if (filling) {
                if (frames.size() < target) return null;
                filling = false;
                next = frames.firstKey();
            }
            byte[] f = frames.remove(next++);
            if (f != null) {
                if (++good >= 500) { good = 0; target = Math.max(MIN, target - 1); }
            } else if (frames.isEmpty()) {
                filling = true;
                good = 0;
                target = Math.min(MAX, target + Math.max(2, target / 2));
            }
            return f;
        }
    }
}
