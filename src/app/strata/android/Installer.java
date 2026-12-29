package app.strata.android;

import android.app.PendingIntent;
import android.content.*;
import android.content.pm.PackageInstaller;
import android.content.pm.PackageManager;
import android.os.Build;
import java.io.*;

/**
 * Hands a checked new version of Strata to Android. Android itself accepts it only with the signature of the installed one,
 * and only if it is newer. From Android 12 on it can do that without a question, once the user has allowed Strata to install
 * apps; before that it asks.
 */
public final class Installer extends BroadcastReceiver {
    private static final String DONE = "app.strata.INSTALLED", QUIET = "quiet";

    /** quiet: nobody is looking, so if Android has a question there is a notification instead. */
    static void install(final Context c, final String path, final boolean quiet) {
        new Thread(new Runnable() { public void run() {
            PackageInstaller all = c.getPackageManager().getPackageInstaller();
            int id = -1;
            try {
                for (PackageInstaller.SessionInfo old : all.getMySessions()) try { all.abandonSession(old.getSessionId()); } catch (RuntimeException e) { /* over already */ }
                File f = new File(path);
                PackageInstaller.SessionParams p = new PackageInstaller.SessionParams(PackageInstaller.SessionParams.MODE_FULL_INSTALL);
                p.setAppPackageName(c.getPackageName());
                p.setSize(f.length());
                if (Build.VERSION.SDK_INT >= 31) PackageInstaller.SessionParams.class.getMethod("setRequireUserAction", int.class).invoke(p, 2);  // USER_ACTION_NOT_REQUIRED
                id = all.createSession(p);
                try (PackageInstaller.Session s = all.openSession(id)) {
                    try (InputStream in = new FileInputStream(f); OutputStream out = s.openWrite("Strata.apk", 0, f.length())) {
                        byte[] b = new byte[1 << 16];
                        for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
                        s.fsync(out);
                    }
                    // Android fills in its answer, so from Android 12 on this has to be marked as changeable (FLAG_MUTABLE). It names our own class.
                    Intent told = new Intent(c, Installer.class).setAction(DONE).putExtra(QUIET, quiet);
                    s.commit(PendingIntent.getBroadcast(c, 2, told, PendingIntent.FLAG_UPDATE_CURRENT | (Build.VERSION.SDK_INT >= 31 ? 1 << 25 : 0)).getIntentSender());
                }
            } catch (Exception e) {
                android.util.Log.w("Strata", "update failed", e);
                if (id >= 0) try { all.abandonSession(id); } catch (RuntimeException x) { /* over already */ }
                if (!quiet) MainActivity.tell("The update could not be installed. This phone may be full.");
            }
        } }, "strata-install").start();
    }

    /** Whether Android may do it without a question. */
    static boolean silent(Context c) {
        if (Build.VERSION.SDK_INT < 31) return false;
        try { return (Boolean) PackageManager.class.getMethod("canRequestPackageInstalls").invoke(c.getPackageManager()); } catch (Exception e) { return false; }
    }

    @Override public void onReceive(Context c, Intent i) {
        if (!DONE.equals(i.getAction())) return;
        int status = i.getIntExtra(PackageInstaller.EXTRA_STATUS, PackageInstaller.STATUS_FAILURE);
        boolean quiet = i.getBooleanExtra(QUIET, false);
        if (status == PackageInstaller.STATUS_PENDING_USER_ACTION) {
            Intent ask = i.getParcelableExtra(Intent.EXTRA_INTENT);
            if (quiet || ask == null || NodeService.visible == null) { if (NodeService.instance != null) NodeService.instance.updateNews(); return; }
            NodeService.visible.startActivity(ask);
        } else if (status != PackageInstaller.STATUS_SUCCESS && status != PackageInstaller.STATUS_FAILURE_ABORTED && !quiet) {
            android.util.Log.w("Strata", "update refused: " + i.getStringExtra(PackageInstaller.EXTRA_STATUS_MESSAGE));
            MainActivity.tell(status == PackageInstaller.STATUS_FAILURE_STORAGE ? "This phone is too full to install the update." : "Android did not install the update.");
        }
    }
}
