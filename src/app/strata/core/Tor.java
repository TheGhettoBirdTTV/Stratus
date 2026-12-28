package app.strata.core;

import java.io.*;
import java.nio.charset.StandardCharsets;
import java.util.List;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.regex.*;

/**
 * Runs the bundled Tor client with one onion service per identity: its address. Onion services work
 * behind any NAT or carrier network because both ends connect outward. All of Tor's local endpoints are Unix
 * sockets in the app's private folder, so other apps cannot use them.
 */
public final class Tor {
    public interface Listener { void progress(int percent); void address(String onion); }

    public static final class Paths {
        final File dir, data, service, socks, control, cookie, listen;
        public Paths(File dir) {
            this.dir = dir;
            data = new File(dir, "data");
            service = new File(dir, "onion");
            socks = new File(dir, "s");
            control = new File(dir, "c");
            cookie = new File(dir, "cookie");
            listen = new File(dir, "l");
        }
        private Paths(Paths shared, String id) {
            dir = shared.dir; data = shared.data; socks = shared.socks; control = shared.control; cookie = shared.cookie;
            service = new File(dir, "onion-" + id);
            listen = new File(dir, "l-" + id);
        }
        /** The same Tor, with a separate address for another identity. */
        public Paths of(String id) { return new Paths(this, id); }
        void erase() {
            File[] all = service.listFiles();
            if (all != null) for (File f : all) { File[] in = f.listFiles(); if (in != null) for (File g : in) g.delete(); f.delete(); }
            service.delete();
            listen.delete();
        }
    }

    private static final Pattern BOOT = Pattern.compile("Bootstrapped (\\d+)%");
    private static final long PATIENCE_MS = 120000;
    private final String exe, extra;
    private final Paths paths;
    private final int ownerPid;
    private static final class Service { Paths paths; Listener listener; boolean told; }
    private final List<Service> services = new CopyOnWriteArrayList<Service>();
    private volatile boolean webPortsOnly;
    private volatile boolean running = true;
    private volatile Process process;
    private volatile int percent;

    public Tor(String exe, Paths paths, int ownerPid, String extraConfig) {
        this.exe = exe;
        this.paths = paths;
        this.ownerPid = ownerPid;
        this.extra = extraConfig;
    }

    /** Before start, or followed by a reload (see Node.reloadTor). */
    public void add(Paths p, Listener l) {
        Service s = new Service();
        s.paths = p; s.listener = l;
        services.add(s);
        if (running && process != null) configure();
        l.progress(percent);
    }

    public void remove(Paths p) {
        for (Service s : services) if (s.paths.service.equals(p.service)) services.remove(s);
        if (running && process != null) configure();
    }

    private void progress(int p) { percent = p; for (Service s : services) s.listener.progress(p); }

    public void start() {
        Thread t = new Thread(new Runnable() { public void run() { supervise(); } }, "strata-tor");
        t.setDaemon(true);
        t.start();
        Thread w = new Thread(new Runnable() { public void run() { watchAddresses(); } }, "strata-address");
        w.setDaemon(true);
        w.start();
    }

    /** Tor writes each address to a file once it has made the keys. */
    private void watchAddresses() {
        while (running) {
            for (Service s : services) {
                File host = new File(s.paths.service, "hostname");
                if (s.told || !host.exists()) continue;
                try (BufferedReader h = new BufferedReader(new FileReader(host))) {
                    String a = h.readLine();
                    if (a != null && a.trim().endsWith(".onion")) { s.told = true; s.listener.address(a.trim()); }
                } catch (IOException e) { /* next time round */ }
            }
            try { Thread.sleep(300); } catch (InterruptedException e) { return; }
        }
    }

    public void stop() {
        running = false;
        if (process != null) process.destroy();
    }

    private void supervise() {
        while (running) {
            try {
                runOnce();
            } catch (IOException e) { /* retried below */ }
            // If it never got through, alternate with a mode that only uses ports 80 and 443 (strict firewalls).
            webPortsOnly = percent < 100 && !webPortsOnly;
            progress(0);
            try { Thread.sleep(3000); } catch (InterruptedException e) { return; }
        }
    }

    private static synchronized void privateDir(File d) {
        d.mkdirs();
        d.setReadable(false, false); d.setWritable(false, false); d.setExecutable(false, false);
        d.setReadable(true, true); d.setWritable(true, true); d.setExecutable(true, true);
    }

    private synchronized File configure() {
        privateDir(paths.dir);
        privateDir(paths.data);
        StringBuilder c = new StringBuilder("DataDirectory " + paths.data + "\nSocksPort unix:" + paths.socks + "\nControlSocket " + paths.control
                + "\nCookieAuthentication 1\nCookieAuthFile " + paths.cookie
                + "\nClientOnly 1\nAvoidDiskWrites 1\nDormantCanceledByStartup 1\nLog notice stdout\n__OwningControllerProcess " + ownerPid
                + (webPortsOnly ? "\nFascistFirewall 1" : "") + "\n" + extra + "\n");
        for (Service s : services) {
            privateDir(s.paths.service);
            c.append("HiddenServiceDir ").append(s.paths.service).append("\nHiddenServicePort 80 unix:").append(s.paths.listen).append('\n');
        }
        File rc = new File(paths.dir, "torrc"), tmp = new File(paths.dir, "torrc.new");
        try (FileOutputStream o = new FileOutputStream(tmp)) { o.write(c.toString().getBytes(StandardCharsets.UTF_8)); }
        catch (IOException e) { return rc; }
        tmp.renameTo(rc);
        return rc;
    }

    private void runOnce() throws IOException {
        File rc = configure();
        ProcessBuilder b = new ProcessBuilder(exe, "-f", rc.getPath(), "--defaults-torrc", new File(paths.dir, "none").getPath(),
                "--ignore-missing-torrc").redirectErrorStream(true);
        b.environment().put("HOME", paths.dir.getPath());
        final Process p = b.start();
        process = p;
        if (!running) p.destroy();
        Thread dog = new Thread(new Runnable() { public void run() {
            try { Thread.sleep(PATIENCE_MS); if (percent >= 0 && percent < 100) p.destroy(); } catch (InterruptedException ignored) { }
        } }, "strata-tor-watch");
        dog.setDaemon(true);
        dog.start();
        try (BufferedReader in = new BufferedReader(new InputStreamReader(p.getInputStream(), StandardCharsets.UTF_8))) {
            for (String line; (line = in.readLine()) != null; ) {
                Matcher m = BOOT.matcher(line);
                if (m.find()) progress(Integer.parseInt(m.group(1)));
                // A Wi-Fi with nothing behind it looks connected. Tor notices, and says so in these words.
                else if (percent == 100 && line.contains("has not observed any network activity")) progress(-1);
                else if (percent == -1 && line.contains("now sees network activity")) progress(100);
            }
        } finally {
            dog.interrupt();
            p.destroy();
        }
    }
}
