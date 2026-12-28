package app.strata.android;

import android.app.*;
import android.content.BroadcastReceiver;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.media.Ringtone;
import android.media.RingtoneManager;
import android.net.ConnectivityManager;
import android.net.Network;
import android.net.wifi.WifiManager;
import android.os.*;
import app.strata.core.Model;
import app.strata.core.Profiles;
import app.strata.core.Tor;
import java.io.File;

/** Keeps this phone reachable. With no server, a peer can only reach us while this is running. */
public final class NodeService extends Service implements Profiles.Listener, Profiles.Home, Radio.Owner {
    static NodeService instance;
    /** The screen, if it exists, and the same again while it is in front. */
    static MainActivity screen, visible;

    Profiles profiles;
    CallAudio audio;
    Radio radio;
    String error;
    private final Handler main = new Handler(Looper.getMainLooper());
    private Network network;
    private boolean networkKnown;
    private String shownStatus = "";
    private Ringtone ringtone;
    private PowerManager.WakeLock wake, near;
    private WifiManager.WifiLock wifi;

    @Override public IBinder onBind(Intent i) { return null; }

    @Override public void onCreate() {
        super.onCreate();
        channel("service", "Connection", 2);
        channel("calls", "Calls", 4);
        channel("messages", "Messages", 3);
        channel("plans", "Tasks and meetings", 4);
        startForeground(1, notification("service", "Strata", "Connecting", false));
        try {
            Profiles p = new Profiles(this, this);
            String lib = getApplicationInfo().nativeLibraryDir;
            p.start(lib + "/libstratanet.so", lib + "/libtor.so", new Tor.Paths(new File(getFilesDir(), "tor")), android.os.Process.myPid(), "");
            profiles = p;
            audio = new CallAudio(this, p);
            radio = new Radio(this, this);
            p.bluetooth();
            PowerManager power = (PowerManager) getSystemService(POWER_SERVICE);
            wake = power.newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "strata:call");
            near = power.newWakeLock(PowerManager.PROXIMITY_SCREEN_OFF_WAKE_LOCK, "strata:ear");  // screen off against your ear
            wifi = ((WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE))
                    .createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "strata:call");
            registerReceiver(connectivity, new IntentFilter(ConnectivityManager.CONNECTIVITY_ACTION));
        } catch (Exception e) {
            android.util.Log.e("Strata", "start failed", e);
            error = e.toString();
        }
        instance = this;
        remind();
    }

    @Override public int onStartCommand(Intent i, int flags, int id) {
        // Repeating this while the app is on screen is what lets the microphone keep working with the screen off.
        startForeground(1, status());
        refresh();
        return START_STICKY;
    }

    @Override public void onDestroy() {
        instance = null;
        if (audio != null) audio.stop();
        if (radio != null) radio.stop();
        ring(false);
        main.removeCallbacksAndMessages(null);
        try { unregisterReceiver(connectivity); } catch (RuntimeException ignored) { }
        if (profiles != null) profiles.stop();
        super.onDestroy();
    }

    // ---- Profiles.Home ----

    public Profiles.Vault open(String id) throws Exception { return new Keys(this, id); }
    public void erase(String id) { Keys.erase(this, id); }
    public String loadIndex() { return Keys.loadIndex(this); }
    public void saveIndex(String s) { Keys.saveIndex(this, s); }

    // ---- moving between Wi-Fi and mobile data ----

    private final BroadcastReceiver connectivity = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) { main.removeCallbacks(settled); main.postDelayed(settled, 1500); }
    };

    private final Runnable settled = new Runnable() { public void run() {
        Network now = ((ConnectivityManager) getSystemService(CONNECTIVITY_SERVICE)).getActiveNetwork();
        if (profiles == null) return;
        profiles.setOnline(now != null);
        if (now == null) return;
        boolean moved = networkKnown && !now.equals(network);
        network = now;
        networkKnown = true;
        if (moved) profiles.networkChanged();
    } };

    // ---- Bluetooth, for when there is no network at all ----

    public void radio(boolean on) { if (radio != null) radio.set(on); }
    public void radioSend(int link, byte[] data) { radio.send(link, data); }
    public void radioClose(int link) { radio.close(link); }
    public void radioState(String s) { profiles.radioState(s); }
    public void radioUp(int link, int mtu) { profiles.radioUp(link, mtu); }
    public void radioData(int link, byte[] data) { profiles.radioData(link, data); }
    public void radioDown(int link) { profiles.radioDown(link); }

    // ---- Profiles events (arrive on network threads) ----

    public void changed() {
        main.post(new Runnable() { public void run() {
            if (radio != null) radio.eager(!profiles.current().node.hasNetwork());
            updateStatus(); schedule(); if (visible != null) visible.refresh(); } });
    }

    // Notifications never say who or what, so nothing leaks onto the lock screen.
    public void message(Model.Message m) { news("New message", "Open Strata to read it"); }
    public void request(String name) { news("Someone wants to connect", "Open Strata to see who"); }

    public void plan(final String news) {
        main.post(new Runnable() { public void run() {
            schedule();
            if (visible == null) manager().notify(4, plans(news));
        } });
    }

    // ---- reminders ----

    private long alarm;
    private int reminders;

    private Notification plans(String title) { return notification("plans", title, "Open Strata to see it", false); }

    /** Shows what is due and sets the alarm for what comes next. Main thread. */
    void remind() {
        if (profiles == null) return;
        // Shown even while the app is open: a reminder is meant to interrupt.
        for (String s : profiles.remind(System.currentTimeMillis())) manager().notify(10 + reminders++ % 5, plans(s));
        alarm = 0;
        schedule();
    }

    private void schedule() {
        if (profiles == null) return;
        long next = profiles.nextReminder();
        if (next == alarm) return;
        AlarmManager m = (AlarmManager) getSystemService(ALARM_SERVICE);
        PendingIntent p = PendingIntent.getBroadcast(this, 1, new Intent(this, BootReceiver.class).setAction(BootReceiver.REMIND), PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
        alarm = next;
        if (next == 0) { m.cancel(p); return; }
        // Exact, and also while the phone sleeps. Where the phone forbids exact alarms, close is better than nothing.
        try { m.setExactAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, next, p); }
        catch (SecurityException e) { m.setAndAllowWhileIdle(AlarmManager.RTC_WAKEUP, next, p); }
    }

    private void news(final String title, final String text) {
        main.post(new Runnable() { public void run() {
            if (visible == null) manager().notify(3, notification("messages", title, text, false));
        } });
    }

    void clearNews() { manager().cancel(3); manager().cancel(4); for (int i = 0; i < 5; i++) manager().cancel(10 + i); }

    public void callChanged() {
        main.post(new Runnable() { public void run() { refresh(); if (screen != null) screen.refresh(); } });
    }

    public void audio(String peer, int seq, byte[] frame) { if (audio != null) audio.receive(peer, seq, frame); }

    private void refresh() {
        if (profiles == null || audio == null) return;
        Model.Call c = profiles.call();
        boolean ringing = c != null && c.ringing;
        boolean talking = c != null && !c.ringing && c.connected;
        ring(ringing);
        if (ringing) manager().notify(2, notification("calls", "Incoming call", "Tap to answer", true));
        else manager().cancel(2);
        if (talking) {
            if (!wake.isHeld()) wake.acquire(4 * 60 * 60 * 1000L);
            if (!wifi.isHeld()) wifi.acquire();
            audio.start();
        } else {
            audio.stop();
            if (wake.isHeld()) wake.release();
            if (wifi.isHeld()) wifi.release();
        }
        proximity();
        updateStatus();
    }

    void proximity() {
        Model.Call c = profiles.call();
        boolean want = c != null && !c.ringing && !audio.speaker;
        if (want && !near.isHeld()) near.acquire();
        else if (!want && near.isHeld()) near.release();
    }

    private String statusText() {
        if (profiles == null) return error == null ? "Connecting" : "Could not start";
        Profiles.Profile p = profiles.current();
        return profiles.call() != null ? "On a call" : !p.node.hasNetwork() ? profiles.meshWanted() && profiles.radioState().equals("on") ? "No internet, using Bluetooth" : "No internet" : p.node.ready() ? "Reachable" : "Connecting, " + p.node.torPercent() + "%";
    }

    private Notification status() { return notification("service", "Strata", shownStatus = statusText(), false); }

    private void updateStatus() { if (!statusText().equals(shownStatus)) manager().notify(1, status()); }

    private void ring(boolean on) {
        if (on && ringtone == null) {
            ringtone = RingtoneManager.getRingtone(this, RingtoneManager.getDefaultUri(RingtoneManager.TYPE_RINGTONE));
            if (ringtone != null) ringtone.play();
        } else if (!on && ringtone != null) {
            ringtone.stop();
            ringtone = null;
        }
    }

    private NotificationManager manager() { return (NotificationManager) getSystemService(NOTIFICATION_SERVICE); }

    // Channels are API 26 (our minimum), but this build compiles against an older android.jar.
    private void channel(String id, String name, int importance) {
        try {
            Class<?> type = Class.forName("android.app.NotificationChannel");
            Object ch = type.getConstructor(String.class, CharSequence.class, int.class).newInstance(id, name, importance);
            NotificationManager.class.getMethod("createNotificationChannel", type).invoke(manager(), ch);
        } catch (Exception e) { throw new IllegalStateException(e); }
    }

    private Notification notification(String channel, String title, String text, boolean call) {
        try {
            Notification.Builder b = Notification.Builder.class.getConstructor(Context.class, String.class).newInstance(this, channel);
            boolean plan = "plans".equals(channel);
            PendingIntent open = PendingIntent.getActivity(this, plan ? 1 : 0, new Intent(this, MainActivity.class).setAction(plan ? MainActivity.CALENDAR : Intent.ACTION_MAIN), PendingIntent.FLAG_IMMUTABLE);
            b.setSmallIcon(getResources().getIdentifier("notify", "drawable", getPackageName())).setColor(0xFFB8344A)
                    .setContentTitle(title).setContentText(text)
                    .setContentIntent(open).setAutoCancel(!"service".equals(channel)).setOnlyAlertOnce("service".equals(channel));
            if (plan) b.setCategory(Notification.CATEGORY_REMINDER).setDefaults(Notification.DEFAULT_ALL);
            if (call) b.setFullScreenIntent(open, true).setCategory(Notification.CATEGORY_CALL).setOngoing(true);
            return b.build();
        } catch (Exception e) { throw new IllegalStateException(e); }
    }
}
