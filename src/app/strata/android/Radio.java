package app.strata.android;

import android.Manifest;
import android.bluetooth.*;
import android.bluetooth.le.*;
import android.content.*;
import android.content.pm.PackageManager;
import android.os.*;
import java.util.*;

/**
 * The Bluetooth radio, and nothing more: it finds other copies of Strata, connects to them, and carries bytes in order.
 * What the bytes mean, and who they are for, is decided in native/net/transport/mesh.go.
 *
 * Every phone does both halves: it can be found and connected to (even link numbers), and it looks for others and
 * connects to them (odd). Everything here runs on one thread. A single byte means goodbye, because the found half cannot
 * reliably hang up on every system; the mesh never sends one that short.
 */
final class Radio {
    interface Owner {
        void radioState(String s);
        void radioUp(int link, int mtu);
        void radioData(int link, byte[] data);
        void radioDown(int link);
    }

    // The same in ios/Strata/BLE.swift and desktop/ble/windows.cpp.
    static final UUID SERVICE = UUID.fromString("5b1e7a30-6c0f-4e0b-9d55-57a7a3e1c0de"), PIPE = UUID.fromString("5b1e7a31-6c0f-4e0b-9d55-57a7a3e1c0de");
    private static final UUID SUBSCRIBE = UUID.fromString("00002902-0000-1000-8000-00805f9b34fb");
    private static final int MAX_OUT = 3, MAX_IN = 4, MAX_QUEUE = 512;
    private static final long SETUP_MS = 20000, RETRY_MS = 30000, DUPLICATE_MS = 5 * 60000, RESCAN_MS = 15 * 60000;

    private final class Link {
        final BluetoothDevice device;
        int id, mtu = 20;
        boolean up, busy;
        // Only when we connected to them.
        BluetoothGatt gatt;
        BluetoothGattCharacteristic pipe;
        final ArrayDeque<byte[]> queue = new ArrayDeque<byte[]>();
        Link(BluetoothDevice d) { device = d; }
        String address() { return device.getAddress(); }
    }

    private final Context context;
    private final Owner owner;
    private final Handler on;
    private final BluetoothManager manager;
    private final BluetoothAdapter adapter;
    private final Map<String, Link> out = new HashMap<String, Link>(), in = new LinkedHashMap<String, Link>();
    /** Addresses to leave alone until this time. */
    private final Map<String, Long> rest = new HashMap<String, Long>();
    private int nextId;
    private boolean wanted, running, eager;
    private BluetoothGattServer server;
    private BluetoothGattCharacteristic pipe;
    private BluetoothLeAdvertiser advertiser;
    private BluetoothLeScanner scanner;
    /** Android reports the end of one notification at a time, whoever it was for. */
    private Link notifying;

    Radio(Context c, Owner o) {
        context = c;
        owner = o;
        HandlerThread t = new HandlerThread("strata-radio");
        t.start();
        on = new Handler(t.getLooper());
        manager = (BluetoothManager) c.getSystemService(Context.BLUETOOTH_SERVICE);
        adapter = manager == null ? null : manager.getAdapter();
        c.registerReceiver(changes, new IntentFilter(BluetoothAdapter.ACTION_STATE_CHANGED), null, on);
    }

    private final BroadcastReceiver changes = new BroadcastReceiver() {
        @Override public void onReceive(Context c, Intent i) {
            int s = i.getIntExtra(BluetoothAdapter.EXTRA_STATE, 0);
            if (s == BluetoothAdapter.STATE_ON || s == BluetoothAdapter.STATE_TURNING_OFF || s == BluetoothAdapter.STATE_OFF) { halt(); go(); }
        }
    };

    static String[] permissions() {
        return Build.VERSION.SDK_INT >= 31
                ? new String[]{"android.permission.BLUETOOTH_SCAN", "android.permission.BLUETOOTH_ADVERTISE", "android.permission.BLUETOOTH_CONNECT"}
                : new String[]{Manifest.permission.ACCESS_FINE_LOCATION};  // how older Android guards Bluetooth; the location itself is never read
    }

    static boolean allowed(Context c) {
        for (String p : permissions()) if (c.checkSelfPermission(p) != PackageManager.PERMISSION_GRANTED) return false;
        return true;
    }

    /** Always starts from no links, because the mesh does too. */
    void set(final boolean yes) { on.post(new Runnable() { public void run() { halt(); wanted = yes; go(); } }); }

    /** After a permission was given. */
    void recheck() { on.post(new Runnable() { public void run() { if (!running) go(); } }); }

    /** Looks harder while there is no internet, and gently otherwise. */
    void eager(final boolean yes) { on.post(new Runnable() { public void run() {
        if (eager == yes) return;
        eager = yes;
        if (running) { quietly(new Runnable() { public void run() { scan(false); advertise(false); scan(true); advertise(true); } }); pace(); }
    } }); }

    void send(final int link, final byte[] data) { on.post(new Runnable() { public void run() {
        Link l = find(link);
        if (l == null) return;
        if (l.queue.size() >= MAX_QUEUE) { drop(l, RETRY_MS); return; }  // it has stopped listening
        l.queue.add(data);
        pump(l);
    } }); }

    void close(final int link) { on.post(new Runnable() { public void run() { Link l = find(link); if (l != null) drop(l, DUPLICATE_MS); } }); }

    void stop() { on.post(new Runnable() { public void run() {
        wanted = false;
        halt();
        try { context.unregisterReceiver(changes); } catch (RuntimeException ignored) { }
        on.getLooper().quitSafely();
    } }); }

    private Link find(int id) {
        for (Link l : id % 2 == 1 ? out.values() : in.values()) if (l.up && l.id == id) return l;
        return null;
    }

    // ---- on and off ----

    private void go() {
        if (!wanted || running) return;
        if (adapter == null || !context.getPackageManager().hasSystemFeature(PackageManager.FEATURE_BLUETOOTH_LE)) { owner.radioState("none"); return; }
        if (!allowed(context)) { owner.radioState("denied"); return; }
        if (!adapter.isEnabled()) { owner.radioState("off"); return; }
        try {
            running = true;
            server = manager.openGattServer(context, serving);
            if (server == null) throw new IllegalStateException("no server");
            pipe = new BluetoothGattCharacteristic(PIPE, BluetoothGattCharacteristic.PROPERTY_WRITE | BluetoothGattCharacteristic.PROPERTY_WRITE_NO_RESPONSE | BluetoothGattCharacteristic.PROPERTY_NOTIFY, BluetoothGattCharacteristic.PERMISSION_WRITE);
            pipe.addDescriptor(new BluetoothGattDescriptor(SUBSCRIBE, BluetoothGattDescriptor.PERMISSION_READ | BluetoothGattDescriptor.PERMISSION_WRITE));
            BluetoothGattService s = new BluetoothGattService(SERVICE, BluetoothGattService.SERVICE_TYPE_PRIMARY);
            s.addCharacteristic(pipe);
            server.addService(s);
            advertise(true);
            scan(true);
            on.postDelayed(again, RESCAN_MS);
            owner.radioState("on");
        } catch (RuntimeException e) {
            android.util.Log.w("Strata", "Bluetooth did not start", e);
            halt();
            on.postDelayed(later, RETRY_MS);
        }
    }

    private final Runnable later = new Runnable() { public void run() { go(); } };

    /** Android quietly weakens a search that runs for half an hour, so start a new one before that. */
    private final Runnable again = new Runnable() { public void run() {
        if (!running) return;
        quietly(new Runnable() { public void run() { scan(false); scan(true); } });
        on.postDelayed(again, RESCAN_MS);
    } };

    private void halt() {
        on.removeCallbacks(again);
        on.removeCallbacks(later);
        running = false;
        quietly(new Runnable() { public void run() { scan(false); } });
        quietly(new Runnable() { public void run() { advertise(false); } });
        for (Link l : all()) drop(l, 0);
        rest.clear();
        notifying = null;
        if (server != null) quietly(new Runnable() { public void run() { server.close(); } });
        server = null;
    }

    private List<Link> all() { List<Link> l = new ArrayList<Link>(out.values()); l.addAll(in.values()); return l; }

    /** Bluetooth can be switched off, or the permission taken away, at any moment. */
    private void quietly(Runnable r) { try { r.run(); } catch (RuntimeException e) { android.util.Log.i("Strata", "Bluetooth: " + e); } }

    // ---- being found ----

    private void advertise(boolean yes) {
        if (advertiser != null) { BluetoothLeAdvertiser a = advertiser; advertiser = null; a.stopAdvertising(advertising); }
        if (!yes) return;
        advertiser = adapter.getBluetoothLeAdvertiser();  // null on the few phones that can only look
        if (advertiser == null) return;
        advertiser.startAdvertising(new AdvertiseSettings.Builder().setConnectable(true).setTimeout(0)
                        .setAdvertiseMode(eager ? AdvertiseSettings.ADVERTISE_MODE_BALANCED : AdvertiseSettings.ADVERTISE_MODE_LOW_POWER)
                        .setTxPowerLevel(AdvertiseSettings.ADVERTISE_TX_POWER_HIGH).build(),
                new AdvertiseData.Builder().setIncludeDeviceName(false).addServiceUuid(new ParcelUuid(SERVICE)).build(), advertising);
    }

    private final AdvertiseCallback advertising = new AdvertiseCallback() {
        @Override public void onStartFailure(int code) { android.util.Log.w("Strata", "Bluetooth cannot be found by others: " + code); }
    };

    // ---- looking ----

    private void scan(boolean yes) {
        if (scanner != null) { BluetoothLeScanner s = scanner; scanner = null; s.stopScan(scanning); }
        if (!yes) return;
        scanner = adapter.getBluetoothLeScanner();
        if (scanner == null) return;
        // The filter is also what lets the search go on while the screen is off.
        scanner.startScan(Collections.singletonList(new ScanFilter.Builder().setServiceUuid(new ParcelUuid(SERVICE)).build()),
                new ScanSettings.Builder().setScanMode(eager ? ScanSettings.SCAN_MODE_BALANCED : ScanSettings.SCAN_MODE_LOW_POWER).build(), scanning);
    }

    private final ScanCallback scanning = new ScanCallback() {
        @Override public void onScanResult(int type, final ScanResult r) { on.post(new Runnable() { public void run() { found(r.getDevice()); } }); }
        @Override public void onScanFailed(int code) { android.util.Log.w("Strata", "Bluetooth search failed: " + code); }
    };

    private void found(BluetoothDevice d) {
        final String a = d.getAddress();
        long now = SystemClock.elapsedRealtime();
        Long until = rest.get(a);
        if (!running || out.containsKey(a) || in.containsKey(a) || out.size() >= MAX_OUT || until != null && now < until) return;
        for (Link l : out.values()) if (!l.up) return;  // one at a time; phones trip over more
        for (Iterator<Long> i = rest.values().iterator(); i.hasNext(); ) if (i.next() < now) i.remove();
        final Link l = new Link(d);
        out.put(a, l);
        try { l.gatt = d.connectGatt(context, false, reaching, BluetoothDevice.TRANSPORT_LE); } catch (RuntimeException e) { l.gatt = null; }
        if (l.gatt == null) { drop(l, RETRY_MS); return; }
        on.postDelayed(new Runnable() { public void run() { if (out.get(a) == l && !l.up) drop(l, RETRY_MS); } }, SETUP_MS);
    }

    private void up(Link l, boolean outgoing) {
        if (l.up) return;
        l.up = true;
        l.id = (nextId += 2) - (outgoing ? 1 : 0);
        owner.radioUp(l.id, Math.min(l.mtu, 509));
        pace();
    }

    /** Ends a link, or an attempt at one, and leaves that address alone for a while. */
    private void drop(final Link l, long pause) {
        boolean outgoing = out.get(l.address()) == l;
        if (outgoing) out.remove(l.address()); else if (in.get(l.address()) == l) in.remove(l.address()); else return;
        if (outgoing && pause > 0) rest.put(l.address(), SystemClock.elapsedRealtime() + pause);
        l.queue.clear();
        if (notifying == l) notifying = null;
        quietly(new Runnable() { public void run() {
            if (l.gatt != null) { l.gatt.disconnect(); l.gatt.close(); }
            else if (server != null) goodbye(l.device);
        } });
        if (!l.up) return;
        l.up = false;
        owner.radioDown(l.id);
        // A second link to the same phone was refused because this one existed. It may be needed now.
        if (pause != DUPLICATE_MS) rest.clear();
        if (pause > 0 && outgoing) rest.put(l.address(), SystemClock.elapsedRealtime() + pause);
        nextNotify();
    }

    private void goodbye(final BluetoothDevice d) {
        quietly(new Runnable() { public void run() { pipe.setValue(new byte[]{0}); server.notifyCharacteristicChanged(d, pipe, false); } });
        final BluetoothGattServer s = server;
        on.postDelayed(new Runnable() { public void run() {
            quietly(new Runnable() { public void run() { if (server == s && !in.containsKey(d.getAddress())) s.cancelConnection(d); } });
        } }, 300);
    }

    private void pace() {
        for (final Link l : out.values()) if (l.up) quietly(new Runnable() { public void run() {
            l.gatt.requestConnectionPriority(eager ? BluetoothGatt.CONNECTION_PRIORITY_BALANCED : BluetoothGatt.CONNECTION_PRIORITY_LOW_POWER);
        } });
    }

    // ---- sending: one piece at a time, the next when Android says so ----

    private void pump(final Link l) {
        if (l.gatt == null) { nextNotify(); return; }
        if (l.busy || !l.up || l.queue.isEmpty()) return;
        boolean ok = false;
        try {
            l.pipe.setWriteType(BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE);
            l.pipe.setValue(l.queue.peek());
            ok = l.gatt.writeCharacteristic(l.pipe);
        } catch (RuntimeException ignored) { }
        l.busy = true;
        if (ok) l.queue.poll();
        else on.postDelayed(new Runnable() { public void run() { l.busy = false; pump(l); } }, 30);  // busy with something else
    }

    private void nextNotify() {
        if (notifying != null || server == null) return;
        for (final Link l : in.values()) {
            if (!l.up || l.queue.isEmpty()) continue;
            boolean ok = false;
            try { pipe.setValue(l.queue.peek()); ok = server.notifyCharacteristicChanged(l.device, pipe, false); } catch (RuntimeException ignored) { }
            notifying = l;
            if (ok) l.queue.poll();
            else on.postDelayed(new Runnable() { public void run() { if (notifying == l) { notifying = null; turn(l); nextNotify(); } } }, 30);
            return;
        }
    }

    /** To the back of the line, so that one slow phone does not hold up the rest. */
    private void turn(Link l) { if (in.get(l.address()) == l) { in.remove(l.address()); in.put(l.address(), l); } }

    // ---- links we made ----

    private final BluetoothGattCallback reaching = new BluetoothGattCallback() {
        private void run(final BluetoothGatt g, final boolean ok, final Step s) { on.post(new Runnable() { public void run() {
            Link l = out.get(g.getDevice().getAddress());
            if (l == null || l.gatt != null && l.gatt != g) { quietly(new Runnable() { public void run() { g.close(); } }); return; }
            l.gatt = g;
            boolean good = ok;
            try { good = good && s.on(l); } catch (RuntimeException e) { good = false; }
            if (!good) drop(l, RETRY_MS);
        } }); }

        @Override public void onConnectionStateChange(final BluetoothGatt g, int status, final int state) {
            run(g, status == BluetoothGatt.GATT_SUCCESS && state == BluetoothProfile.STATE_CONNECTED, new Step() { public boolean on(Link l) { return g.requestMtu(512) || g.discoverServices(); } });
        }
        @Override public void onMtuChanged(final BluetoothGatt g, final int mtu, final int status) {
            run(g, true, new Step() { public boolean on(Link l) { if (status == BluetoothGatt.GATT_SUCCESS) l.mtu = mtu - 3; return l.up || l.pipe != null || g.discoverServices(); } });
        }
        @Override public void onServicesDiscovered(final BluetoothGatt g, int status) {
            run(g, status == BluetoothGatt.GATT_SUCCESS, new Step() { public boolean on(Link l) {
                BluetoothGattService s = g.getService(SERVICE);
                l.pipe = s == null ? null : s.getCharacteristic(PIPE);
                BluetoothGattDescriptor d = l.pipe == null ? null : l.pipe.getDescriptor(SUBSCRIBE);
                return d != null && g.setCharacteristicNotification(l.pipe, true) && d.setValue(BluetoothGattDescriptor.ENABLE_NOTIFICATION_VALUE) && g.writeDescriptor(d);
            } });
        }
        @Override public void onDescriptorWrite(BluetoothGatt g, BluetoothGattDescriptor d, int status) {
            run(g, status == BluetoothGatt.GATT_SUCCESS, new Step() { public boolean on(Link l) { up(l, true); return true; } });
        }
        @Override public void onCharacteristicWrite(BluetoothGatt g, BluetoothGattCharacteristic c, final int status) {
            run(g, status == BluetoothGatt.GATT_SUCCESS, new Step() { public boolean on(Link l) { l.busy = false; pump(l); return true; } });
        }
        @Override public void onCharacteristicChanged(BluetoothGatt g, BluetoothGattCharacteristic c) {
            final byte[] b = c.getValue().clone();  // before the next one overwrites it
            run(g, true, new Step() { public boolean on(Link l) {
                if (b.length == 1) drop(l, DUPLICATE_MS); else if (l.up) owner.radioData(l.id, b);
                return true;
            } });
        }
    };

    private interface Step { boolean on(Link l); }

    // ---- links others made to us ----

    private final BluetoothGattServerCallback serving = new BluetoothGattServerCallback() {
        @Override public void onConnectionStateChange(final BluetoothDevice d, int status, final int state) { on.post(new Runnable() { public void run() {
            Link l = in.get(d.getAddress());
            if (state != BluetoothProfile.STATE_CONNECTED) { if (l != null) drop(l, 0); return; }
            // Android also reports phones that we connected to, or that are connected for some other app. A link counts once they subscribe.
        } }); }
        @Override public void onMtuChanged(final BluetoothDevice d, final int mtu) { on.post(new Runnable() { public void run() {
            if (!running) return;
            Link l = in.get(d.getAddress());
            if (l != null && l.up) return;
            if (l == null) { if (in.size() >= 2 * MAX_IN) return; in.put(d.getAddress(), l = new Link(d)); }
            l.mtu = mtu - 3;
        } }); }
        @Override public void onDescriptorWriteRequest(final BluetoothDevice d, final int request, final BluetoothGattDescriptor x, boolean prepared, final boolean reply, final int offset, final byte[] value) { on.post(new Runnable() { public void run() {
            if (server == null) return;
            boolean yes = value != null && value.length > 0 && value[0] != 0;
            int ups = 0;
            for (Link l : in.values()) if (l.up) ups++;
            Link l = in.get(d.getAddress());
            final boolean ok = !yes || ups < MAX_IN || l != null && l.up;
            quietly(new Runnable() { public void run() { if (reply) server.sendResponse(d, request, ok ? BluetoothGatt.GATT_SUCCESS : BluetoothGatt.GATT_FAILURE, offset, value); } });
            if (!yes) { if (l != null) drop(l, 0); return; }
            if (!ok) { quietly(new Runnable() { public void run() { server.cancelConnection(d); } }); return; }
            if (l == null) in.put(d.getAddress(), l = new Link(d));
            up(l, false);
        } }); }
        @Override public void onDescriptorReadRequest(final BluetoothDevice d, final int request, final int offset, BluetoothGattDescriptor x) { on.post(new Runnable() { public void run() {
            quietly(new Runnable() { public void run() { if (server != null) server.sendResponse(d, request, BluetoothGatt.GATT_SUCCESS, offset, BluetoothGattDescriptor.DISABLE_NOTIFICATION_VALUE); } });
        } }); }
        @Override public void onCharacteristicWriteRequest(final BluetoothDevice d, final int request, BluetoothGattCharacteristic c, final boolean prepared, final boolean reply, final int offset, final byte[] value) { on.post(new Runnable() { public void run() {
            if (reply) quietly(new Runnable() { public void run() { if (server != null) server.sendResponse(d, request, prepared ? BluetoothGatt.GATT_REQUEST_NOT_SUPPORTED : BluetoothGatt.GATT_SUCCESS, offset, null); } });
            Link l = in.get(d.getAddress());
            if (prepared || value == null || value.length == 0) return;
            if (l != null && l.up) owner.radioData(l.id, value); else if (server != null) goodbye(d);
        } }); }
        @Override public void onNotificationSent(final BluetoothDevice d, final int status) { on.post(new Runnable() { public void run() {
            Link l = notifying;
            if (l == null || !l.address().equals(d.getAddress())) return;
            notifying = null;
            if (status != BluetoothGatt.GATT_SUCCESS) { drop(l, 0); return; }
            turn(l);
            nextNotify();
        } }); }
    };
}
