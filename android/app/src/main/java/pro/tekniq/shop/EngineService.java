package pro.tekniq.shop;

import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.app.Service;
import android.content.Context;
import android.content.Intent;
import android.content.pm.ServiceInfo;
import android.net.ConnectivityManager;
import android.net.LinkProperties;
import android.net.Network;
import android.net.wifi.WifiManager;
import android.os.Build;
import android.os.IBinder;
import android.os.PowerManager;
import android.util.Log;

import java.io.BufferedReader;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStreamReader;
import java.net.Inet4Address;
import java.net.InetAddress;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.Map;
import java.util.TimeZone;

/** Keeps the shop engine running while this phone is the main device. */
public class EngineService extends Service {
    static final String STOP = "pro.tekniq.shop.STOP";
    static final String DEMO = "demo";
    private static final String TAG = "tekniq";
    private static final int NOTE = 1;

    private volatile Process engine;
    private volatile boolean stopping;
    private boolean started;
    private PowerManager.WakeLock awake;
    private WifiManager.WifiLock wifi;
    private WifiManager.MulticastLock broadcast;

    static int port(boolean demo) { return demo ? 8790 : 8787; }

    static void start(Context c, boolean demo) {
        Intent i = new Intent(c, EngineService.class).putExtra(DEMO, demo);
        if (Build.VERSION.SDK_INT >= 26) c.startForegroundService(i); else c.startService(i);
    }

    @Override public IBinder onBind(Intent intent) { return null; }

    @Override public int onStartCommand(Intent intent, int flags, int id) {
        if (intent != null && STOP.equals(intent.getAction())) {
            stopSelf();
            return START_NOT_STICKY;
        }
        if (Build.VERSION.SDK_INT >= 29) startForeground(NOTE, note(), ServiceInfo.FOREGROUND_SERVICE_TYPE_CONNECTED_DEVICE);
        else startForeground(NOTE, note());
        if (!started) {
            started = true;
            boolean demo = intent != null ? intent.getBooleanExtra(DEMO, false) : Prefs.mode(this).equals(Prefs.DEMO);
            hold();
            new Thread(this::watchNetwork, "net").start();
            new Thread(() -> supervise(demo), "engine").start();
        }
        return START_STICKY;
    }

    private Notification note() {
        Notification.Builder b;
        if (Build.VERSION.SDK_INT >= 26) {
            NotificationChannel ch = new NotificationChannel("engine", "تشغيل النظام", NotificationManager.IMPORTANCE_LOW);
            getSystemService(NotificationManager.class).createNotificationChannel(ch);
            b = new Notification.Builder(this, "engine");
        } else b = new Notification.Builder(this);
        int f = PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT;
        return b.setSmallIcon(R.drawable.note).setContentTitle("تكنيك برو يعمل").setContentText("العداد شغال. لا تغلق التطبيق أثناء الدوام.")
                .setOngoing(true).setContentIntent(PendingIntent.getActivity(this, 0, new Intent(this, MainActivity.class), f)).build();
    }

    private void hold() {
        awake = getSystemService(PowerManager.class).newWakeLock(PowerManager.PARTIAL_WAKE_LOCK, "psshop:engine");
        awake.acquire();
        WifiManager w = (WifiManager) getApplicationContext().getSystemService(WIFI_SERVICE);
        if (w == null) return;
        wifi = w.createWifiLock(WifiManager.WIFI_MODE_FULL_HIGH_PERF, "psshop:wifi");
        wifi.acquire();
        broadcast = w.createMulticastLock("psshop:search");
        broadcast.acquire();
    }

    /** Runs the engine and starts it again if it ever stops by itself. */
    private void supervise(boolean demo) {
        int offset = TimeZone.getDefault().getOffset(System.currentTimeMillis()) / 1000;
        for (int wait = 1; !stopping; wait = Math.min(wait * 2, 30)) {
            long since = System.currentTimeMillis();
            try {
                ProcessBuilder b = new ProcessBuilder(getApplicationInfo().nativeLibraryDir + "/libpsshop.so",
                        "--background", "--platform", "android", "--data", new File(getFilesDir(), "shop").getPath(),
                        "--netinfo", netFile().getPath(), "--tz", TimeZone.getDefault().getID() + "," + offset);
                if (demo) b.command().add("--demo");
                Map<String, String> env = b.environment();
                env.put("HOME", getFilesDir().getPath());
                env.put("TMPDIR", getCacheDir().getPath());
                env.put("SQLITE_TMPDIR", getCacheDir().getPath());
                b.directory(getFilesDir()).redirectErrorStream(true);
                engine = b.start();
                if (stopping) engine.destroy();
                BufferedReader r = new BufferedReader(new InputStreamReader(engine.getInputStream(), StandardCharsets.UTF_8));
                for (String line; (line = r.readLine()) != null; ) Log.i(TAG, line);
                Log.w(TAG, "engine exit " + engine.waitFor());
            } catch (IOException | InterruptedException e) {
                Log.e(TAG, "engine", e);
            }
            if (System.currentTimeMillis() - since > 60_000) wait = 1;
            for (int i = 0; i < wait * 5 && !stopping; i++) pause(200);
        }
    }

    private File netFile() { return new File(getFilesDir(), "net.txt"); }

    /** Android hides network details from the engine, so they are passed to it in a file. */
    private void watchNetwork() {
        String last = null;
        while (!stopping) {
            String now = describeNetwork();
            if (!now.equals(last)) {
                File tmp = new File(getFilesDir(), "net.tmp");
                try (FileOutputStream out = new FileOutputStream(tmp)) {
                    out.write(now.getBytes(StandardCharsets.UTF_8));
                    last = now;
                } catch (IOException e) {
                    Log.w(TAG, "net", e);
                }
                if (!tmp.renameTo(netFile())) last = null;
            }
            for (int i = 0; i < 25 && !stopping; i++) pause(200);
        }
    }

    private String describeNetwork() {
        StringBuilder s = new StringBuilder();
        try {
            for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces())) {
                if (!n.isUp() || n.isLoopback() || n.isPointToPoint()) continue;
                for (InterfaceAddress a : n.getInterfaceAddresses())
                    if (a.getAddress() instanceof Inet4Address) s.append(a.getAddress().getHostAddress()).append('/').append(a.getNetworkPrefixLength()).append('\n');
            }
            ConnectivityManager cm = getSystemService(ConnectivityManager.class);
            Network net = cm.getActiveNetwork();
            LinkProperties p = net == null ? null : cm.getLinkProperties(net);
            if (p != null) for (InetAddress d : p.getDnsServers())
                if (d instanceof Inet4Address) { s.append("dns=").append(d.getHostAddress()).append('\n'); break; }
        } catch (IOException | RuntimeException e) {
            Log.w(TAG, "net", e);
        }
        return s.toString();
    }

    private static void pause(long ms) { try { Thread.sleep(ms); } catch (InterruptedException ignored) { } }

    @Override public void onDestroy() {
        stopping = true;
        Process p = engine;
        if (p != null) p.destroy(); // SIGTERM: the engine closes its file properly
        if (broadcast != null) broadcast.release();
        if (wifi != null) wifi.release();
        if (awake != null) awake.release();
        super.onDestroy();
    }
}
