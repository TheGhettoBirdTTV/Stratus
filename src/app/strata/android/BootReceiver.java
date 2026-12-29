package app.strata.android;

import android.content.*;

/** Makes the phone reachable again after a restart or an update of Strata, and wakes up for reminders. */
public final class BootReceiver extends BroadcastReceiver {
    static final String REMIND = "app.strata.REMIND";

    @Override public void onReceive(Context c, Intent i) {
        boolean remind = REMIND.equals(i.getAction());
        if (remind && NodeService.instance != null) { NodeService.instance.remind(); return; }
        if (!remind && !Intent.ACTION_BOOT_COMPLETED.equals(i.getAction()) && !Intent.ACTION_MY_PACKAGE_REPLACED.equals(i.getAction())) return;  // otherwise starting the service gives the reminder
        try {  // API 26, newer than the android.jar this compiles against
            Context.class.getMethod("startForegroundService", Intent.class).invoke(c, new Intent(c, NodeService.class));
        } catch (Exception e) { android.util.Log.w("Strata", "could not start at boot", e); }
    }
}
