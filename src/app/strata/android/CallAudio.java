package app.strata.android;

import android.content.Context;
import android.media.*;
import android.media.audiofx.AcousticEchoCanceler;
import app.strata.core.Profiles;
import app.strata.core.Voice;
import java.util.Map;
import java.util.concurrent.*;

/** 16 kHz mono voice in 20 ms frames; incoming streams are mixed for group calls. */
final class CallAudio {
    private static final int RATE = Voice.RATE, SAMPLES = Voice.SAMPLES;
    private final Profiles profiles;
    private final AudioManager manager;
    private final Map<String, Voice.Jitter> buffers = new ConcurrentHashMap<String, Voice.Jitter>();
    private volatile boolean running;
    volatile boolean muted;
    boolean speaker;
    private volatile int mine;
    private final Map<String, Integer> levels = new ConcurrentHashMap<String, Integer>();
    private Thread capture, play;

    CallAudio(Context c, Profiles profiles) {
        this.profiles = profiles;
        manager = (AudioManager) c.getSystemService(Context.AUDIO_SERVICE);
    }

    boolean running() { return running; }

    void start() {
        if (running) return;
        running = true;
        muted = false;
        manager.setMode(AudioManager.MODE_IN_COMMUNICATION);
        setSpeaker(false);
        capture = new Thread(new Runnable() { public void run() { record(); } }, "strata-mic");
        play = new Thread(new Runnable() { public void run() { mix(); } }, "strata-speaker");
        capture.start();
        play.start();
    }

    void stop() {
        if (!running) return;
        running = false;
        buffers.clear();
        levels.clear();
        mine = 0;
        setSpeaker(false);
        manager.setMode(AudioManager.MODE_NORMAL);
    }

    void setSpeaker(boolean on) {
        speaker = on;
        manager.setSpeakerphoneOn(on);
    }

    /** How loud someone is right now, 0-100; null for our own microphone. */
    int level(String peer) {
        if (peer == null) return mine;
        Integer v = levels.get(peer);
        return v == null ? 0 : v;
    }

    private static int loudness(short[] pcm) {
        double sum = 0;
        for (short s : pcm) sum += (double) s * s;
        double db = 10 * Math.log10(sum / pcm.length / (32768.0 * 32768.0) + 1e-9);
        return (int) Math.max(0, Math.min(100, (db + 55) * 2.4));
    }

    void receive(String peer, int seq, byte[] frame) {
        if (!running) return;
        Voice.Jitter j = buffers.get(peer);
        if (j == null) { j = new Voice.Jitter(); buffers.put(peer, j); }
        j.push(seq, frame);
    }

    private void record() {
        int min = AudioRecord.getMinBufferSize(RATE, AudioFormat.CHANNEL_IN_MONO, AudioFormat.ENCODING_PCM_16BIT);
        AudioRecord r = null;
        AcousticEchoCanceler aec = null;
        try {
            r = new AudioRecord(MediaRecorder.AudioSource.VOICE_COMMUNICATION, RATE, AudioFormat.CHANNEL_IN_MONO,
                    AudioFormat.ENCODING_PCM_16BIT, Math.max(min, SAMPLES * 8));
            if (AcousticEchoCanceler.isAvailable()) {
                aec = AcousticEchoCanceler.create(r.getAudioSessionId());
                if (aec != null) aec.setEnabled(true);
            }
            r.startRecording();
            short[] frame = new short[SAMPLES];
            Voice voice = new Voice();
            while (running && Thread.currentThread() == capture) {
                int got = 0;
                while (running && Thread.currentThread() == capture && got < frame.length) {
                    int n = r.read(frame, got, frame.length - got);
                    if (n <= 0) return;
                    got += n;
                }
                if (!running || Thread.currentThread() != capture) return;
                // Muted still sends silence: the path stays open and nobody watching the traffic can tell.
                if (muted) java.util.Arrays.fill(frame, (short) 0);
                mine = loudness(frame);
                profiles.sendAudio(voice.encode(frame));
            }
        } catch (RuntimeException e) {
            android.util.Log.e("Strata", "microphone failed", e);
        } finally {
            if (aec != null) aec.release();
            if (r != null) r.release();
        }
    }

    private void mix() {
        int min = AudioTrack.getMinBufferSize(RATE, AudioFormat.CHANNEL_OUT_MONO, AudioFormat.ENCODING_PCM_16BIT);
        AudioTrack t = new AudioTrack(AudioManager.STREAM_VOICE_CALL, RATE, AudioFormat.CHANNEL_OUT_MONO,
                AudioFormat.ENCODING_PCM_16BIT, Math.max(min, SAMPLES * 4), AudioTrack.MODE_STREAM);
        try {
            t.play();
            int[] sum = new int[SAMPLES];
            short[] out = new short[SAMPLES];
            while (running && Thread.currentThread() == play) {
                java.util.Arrays.fill(sum, 0);
                for (Map.Entry<String, Voice.Jitter> e : buffers.entrySet()) {
                    byte[] f = e.getValue().poll();
                    short[] pcm = f == null ? null : Voice.decode(f);
                    levels.put(e.getKey(), pcm == null ? 0 : loudness(pcm));
                    if (pcm != null) for (int i = 0; i < SAMPLES; i++) sum[i] += pcm[i];
                }
                for (int i = 0; i < SAMPLES; i++) out[i] = (short) Math.max(-32768, Math.min(32767, sum[i]));
                if (t.write(out, 0, out.length) < 0) return;  // blocking write paces this loop
            }
        } finally {
            t.release();
        }
    }
}
