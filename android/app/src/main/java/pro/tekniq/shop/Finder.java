package pro.tekniq.shop;

import android.content.Context;
import android.net.wifi.WifiManager;

import java.io.IOException;
import java.net.DatagramPacket;
import java.net.DatagramSocket;
import java.net.InetAddress;
import java.net.InterfaceAddress;
import java.net.NetworkInterface;
import java.nio.charset.StandardCharsets;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.Map;

/** Asks the local network which device is running the shop. */
final class Finder {
    private Finder() { }

    /** Returns address to shop name. Blocks for about three seconds. */
    static Map<String, String> search(Context c) {
        Map<String, String> found = new LinkedHashMap<>();
        WifiManager w = (WifiManager) c.getApplicationContext().getSystemService(Context.WIFI_SERVICE);
        WifiManager.MulticastLock lock = w == null ? null : w.createMulticastLock("psshop:find");
        if (lock != null) lock.acquire();
        try (DatagramSocket s = new DatagramSocket()) {
            s.setBroadcast(true);
            byte[] ask = "PSSHOP?".getBytes(StandardCharsets.UTF_8);
            byte[] buf = new byte[512];
            for (int round = 0; round < 3; round++) {
                send(s, ask, InetAddress.getByName("255.255.255.255"));
                for (NetworkInterface n : Collections.list(NetworkInterface.getNetworkInterfaces()))
                    if (n.isUp() && !n.isLoopback())
                        for (InterfaceAddress a : n.getInterfaceAddresses()) if (a.getBroadcast() != null) send(s, ask, a.getBroadcast());
                long end = System.currentTimeMillis() + 1000;
                for (long left; (left = end - System.currentTimeMillis()) > 0; ) {
                    s.setSoTimeout((int) left);
                    DatagramPacket p = new DatagramPacket(buf, buf.length);
                    try { s.receive(p); } catch (IOException e) { break; }
                    String[] parts = new String(buf, 0, p.getLength(), StandardCharsets.UTF_8).split(" ", 3);
                    if (parts.length >= 2 && parts[0].equals("PSSHOP") && parts[1].matches("\\d{2,5}"))
                        found.put("http://" + p.getAddress().getHostAddress() + ":" + parts[1], parts.length > 2 ? parts[2] : "");
                }
            }
        } catch (IOException ignored) {
            // No network: nothing found.
        } finally {
            if (lock != null) lock.release();
        }
        return found;
    }

    private static void send(DatagramSocket s, byte[] b, InetAddress to) {
        try { s.send(new DatagramPacket(b, b.length, to, 8788)); } catch (IOException ignored) { }
    }
}
