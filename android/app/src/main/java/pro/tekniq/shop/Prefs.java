package pro.tekniq.shop;

import android.content.Context;
import android.content.SharedPreferences;

/** How this phone takes part: as the main device, as a second screen, or as a trial. */
final class Prefs {
    static final String HOST = "host", SCREEN = "screen", DEMO = "demo", NONE = "";

    private Prefs() { }

    private static SharedPreferences p(Context c) { return c.getSharedPreferences("app", Context.MODE_PRIVATE); }
    static String mode(Context c) { return p(c).getString("mode", NONE); }
    static String address(Context c) { return p(c).getString("address", ""); }
    static void set(Context c, String mode, String address) { p(c).edit().putString("mode", mode).putString("address", address).apply(); }
}
