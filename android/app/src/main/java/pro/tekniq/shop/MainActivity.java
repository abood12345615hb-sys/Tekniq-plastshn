package pro.tekniq.shop;

import android.Manifest;
import android.annotation.SuppressLint;
import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.ContentValues;
import android.content.Intent;
import android.content.pm.PackageManager;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Environment;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.provider.MediaStore;
import android.provider.Settings;
import android.text.InputType;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.webkit.CookieManager;
import android.webkit.JavascriptInterface;
import android.webkit.ValueCallback;
import android.webkit.WebChromeClient;
import android.webkit.WebResourceError;
import android.webkit.WebResourceRequest;
import android.webkit.WebSettings;
import android.webkit.WebView;
import android.webkit.WebViewClient;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.util.Map;

/** Shows the panel, and asks once how this phone is used. */
public class MainActivity extends Activity {
    private static final int PICK_FILE = 1;
    private final Handler ui = new Handler(Looper.getMainLooper());
    private FrameLayout root;
    private WebView web;
    private String home;
    private ValueCallback<Uri[]> picking;
    private int turn; // makes late replies from an earlier screen harmless

    @Override protected void onCreate(Bundle state) {
        super.onCreate(state);
        root = new FrameLayout(this);
        root.setLayoutDirection(View.LAYOUT_DIRECTION_RTL);
        root.setFitsSystemWindows(true);
        root.setBackgroundColor(getColor(R.color.navy));
        setContentView(root);
        begin();
    }

    private void begin() {
        switch (Prefs.mode(this)) {
            case Prefs.HOST: runHere(false); break;
            case Prefs.DEMO: runHere(true); break;
            case Prefs.SCREEN: connect(Prefs.address(this)); break;
            default: choose();
        }
    }

    // ---- screens

    private void choose() {
        LinearLayout p = page("كيف تستخدم هذا الهاتف؟");
        option(p, "الجهاز الرئيسي", "الهاتف نفسه يدير المحل ويحفظ الحسابات، بدون كمبيوتر. يجب أن يبقى في المحل وعلى الشاحن.", true, () -> { Prefs.set(this, Prefs.HOST, ""); runHere(false); });
        option(p, "شاشة ثانية", "البرنامج شغال على كمبيوتر المحل أو هاتف آخر، وهذا الهاتف للمتابعة والتحكم.", false, this::find);
        option(p, "تجربة", "أجهزة وهمية لتتعرف على النظام.", false, () -> { Prefs.set(this, Prefs.DEMO, ""); runHere(true); });
    }

    private void find() {
        LinearLayout p = page("جاري البحث عن الجهاز الرئيسي");
        text(p, "تأكد أن الهاتف على نفس شبكة الواي فاي وأن البرنامج شغال على الجهاز الرئيسي.");
        int mine = turn;
        new Thread(() -> {
            Map<String, String> found = Finder.search(this);
            ui.post(() -> { if (mine == turn) results(found); });
        }).start();
    }

    private void results(Map<String, String> found) {
        LinearLayout p = page(found.isEmpty() ? "لم أجد الجهاز الرئيسي" : "اختر المحل");
        if (found.isEmpty()) text(p, "تأكد من الشبكة ومن تشغيل البرنامج على الجهاز الرئيسي. وإذا ظهرت رسالة جدار الحماية على ويندوز فاختر السماح.");
        for (Map.Entry<String, String> e : found.entrySet())
            option(p, e.getValue().isEmpty() ? "تكنيك برو" : e.getValue(), e.getKey().substring(7), true, () -> connect(e.getKey()));
        button(p, "بحث مرة ثانية", found.isEmpty(), this::find);
        button(p, "كتابة العنوان", false, this::typeAddress);
        button(p, "رجوع", false, this::choose);
    }

    private void typeAddress() {
        EditText in = new EditText(this);
        in.setHint("192.168.1.5");
        in.setTextDirection(View.TEXT_DIRECTION_LTR);
        in.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        new AlertDialog.Builder(this).setTitle("عنوان الجهاز الرئيسي").setMessage("تجده في الإعدادات، فتح من الهاتف").setView(in)
                .setPositiveButton("اتصال", (d, w) -> {
                    String a = in.getText().toString().trim().replaceFirst("^https?://", "").replaceFirst("/.*$", "");
                    if (!a.matches("[0-9A-Za-z.-]+(:\\d{1,5})?")) { Toast.makeText(this, "العنوان غير صحيح", Toast.LENGTH_LONG).show(); return; }
                    connect("http://" + (a.contains(":") ? a : a + ":8787"));
                }).setNegativeButton("رجوع", null).show();
    }

    private void runHere(boolean demo) {
        if (Build.VERSION.SDK_INT >= 33 && checkSelfPermission(Manifest.permission.POST_NOTIFICATIONS) != PackageManager.PERMISSION_GRANTED)
            requestPermissions(new String[]{Manifest.permission.POST_NOTIFICATIONS}, 0);
        EngineService.start(this, demo);
        LinearLayout p = page("جاري تشغيل النظام");
        text(p, "ثوانٍ قليلة.");
        waitFor("http://127.0.0.1:" + EngineService.port(demo), 40, () -> { if (!demo) askBattery(); });
    }

    private void connect(String address) {
        page("جاري الاتصال");
        waitFor(address, 4, () -> Prefs.set(this, Prefs.SCREEN, address));
    }

    /** Opens the panel once the address answers, or explains what to do. */
    private void waitFor(String address, int tries, Runnable ready) {
        int mine = turn;
        new Thread(() -> {
            boolean ok = false;
            for (int i = 0; i < tries && !ok && mine == turn; i++) {
                ok = answers(address);
                if (!ok) try { Thread.sleep(500); } catch (InterruptedException ignored) { }
            }
            boolean done = ok;
            ui.post(() -> {
                if (mine != turn) return;
                if (done) { ready.run(); open(address); } else failed();
            });
        }).start();
    }

    private static boolean answers(String address) {
        HttpURLConnection c = null;
        try {
            c = (HttpURLConnection) new URL(address + "/api/boot").openConnection();
            c.setConnectTimeout(2500);
            c.setReadTimeout(2500);
            return c.getResponseCode() == 200;
        } catch (IOException e) {
            return false;
        } finally {
            if (c != null) c.disconnect();
        }
    }

    private void failed() {
        boolean here = !Prefs.mode(this).equals(Prefs.SCREEN);
        LinearLayout p = page(here ? "لم يبدأ النظام" : "الجهاز الرئيسي لا يرد");
        text(p, here ? "أغلق التطبيق وافتحه من جديد. إذا تكرر ذلك فأعد تشغيل الهاتف." : "تأكد أن الجهاز الرئيسي شغال وأن الهاتف على نفس الشبكة.");
        button(p, "إعادة المحاولة", true, this::begin);
        if (!here) button(p, "البحث عن الجهاز الرئيسي", false, this::find);
        button(p, "تغيير طريقة الاستخدام", false, this::choose);
    }

    private void confirmChange() {
        boolean host = Prefs.mode(this).equals(Prefs.HOST);
        new AlertDialog.Builder(this).setTitle("تغيير طريقة الاستخدام")
                .setMessage(host ? "يتوقف العداد على هذا الهاتف. تبقى الحسابات محفوظة فيه، وتعود إذا اخترت «الجهاز الرئيسي» مرة ثانية." : "تعود إلى شاشة الاختيار.")
                .setPositiveButton("تغيير", (d, w) -> {
                    stopService(new Intent(this, EngineService.class));
                    Prefs.set(this, Prefs.NONE, "");
                    choose();
                }).setNegativeButton("رجوع", null).show();
    }

    @SuppressLint("BatteryLife") // The meter must keep counting with the screen off.
    private void askBattery() {
        PowerManager pm = getSystemService(PowerManager.class);
        if (pm.isIgnoringBatteryOptimizations(getPackageName())) return;
        try {
            startActivity(new Intent(Settings.ACTION_REQUEST_IGNORE_BATTERY_OPTIMIZATIONS, Uri.parse("package:" + getPackageName())));
        } catch (ActivityNotFoundException ignored) { }
    }

    // ---- the panel

    @SuppressLint("SetJavaScriptEnabled")
    private void open(String address) {
        clear();
        home = address;
        web = new WebView(this);
        web.setBackgroundColor(getColor(R.color.navy));
        WebSettings s = web.getSettings();
        s.setJavaScriptEnabled(true);
        s.setDomStorageEnabled(true);
        s.setAllowFileAccess(false);
        s.setAllowContentAccess(false);
        s.setMediaPlaybackRequiresUserGesture(false);
        s.setSupportMultipleWindows(false);
        s.setTextZoom(100);
        web.addJavascriptInterface(new Object() {
            @JavascriptInterface public void changeMode() { ui.post(MainActivity.this::confirmChange); }
        }, "PSShopApp");
        web.setWebViewClient(new WebViewClient() {
            @Override public boolean shouldOverrideUrlLoading(WebView v, WebResourceRequest r) {
                if (mine(r.getUrl())) return false;
                // Sony's sign-in and anything else foreign belongs in the browser, away from this app's bridge.
                try { startActivity(new Intent(Intent.ACTION_VIEW, r.getUrl())); }
                catch (ActivityNotFoundException e) { Toast.makeText(MainActivity.this, "لا يوجد متصفح على الهاتف", Toast.LENGTH_LONG).show(); }
                return true;
            }
            @Override public void onReceivedError(WebView v, WebResourceRequest r, WebResourceError e) { if (r.isForMainFrame()) ui.post(MainActivity.this::failed); }
        });
        web.setWebChromeClient(new WebChromeClient() {
            @Override public boolean onShowFileChooser(WebView v, ValueCallback<Uri[]> cb, FileChooserParams params) {
                if (picking != null) picking.onReceiveValue(null);
                picking = cb;
                try { startActivityForResult(new Intent(Intent.ACTION_GET_CONTENT).addCategory(Intent.CATEGORY_OPENABLE).setType("*/*"), PICK_FILE); }
                catch (ActivityNotFoundException e) { picking = null; return false; }
                return true;
            }
        });
        web.setDownloadListener((url, agent, disposition, type, length) -> { if (mine(Uri.parse(url))) save(url, CookieManager.getInstance().getCookie(url)); });
        root.addView(web, new FrameLayout.LayoutParams(-1, -1));
        web.loadUrl(address);
    }

    private boolean mine(Uri u) { return home != null && home.equals(u.getScheme() + "://" + u.getEncodedAuthority()); }

    @Override protected void onActivityResult(int code, int result, Intent data) {
        if (code != PICK_FILE || picking == null) return;
        picking.onReceiveValue(result == RESULT_OK && data != null && data.getData() != null ? new Uri[]{data.getData()} : null);
        picking = null;
    }

    /** Saves a backup into the phone's Download folder. */
    private void save(String url, String cookie) {
        if (Build.VERSION.SDK_INT < 29 && checkSelfPermission(Manifest.permission.WRITE_EXTERNAL_STORAGE) != PackageManager.PERMISSION_GRANTED) {
            requestPermissions(new String[]{Manifest.permission.WRITE_EXTERNAL_STORAGE}, 0);
            Toast.makeText(this, "اسمح بالحفظ ثم اضغط تنزيل مرة ثانية", Toast.LENGTH_LONG).show();
            return;
        }
        new Thread(() -> {
            String name = "tekniq-pro-" + new java.text.SimpleDateFormat("yyyy-MM-dd-HHmm", java.util.Locale.US).format(new java.util.Date()) + ".db";
            String message = "حُفظت النسخة في مجلد التنزيلات باسم " + name;
            HttpURLConnection c = null;
            try {
                c = (HttpURLConnection) new URL(url).openConnection();
                c.setRequestProperty("Cookie", cookie);
                if (c.getResponseCode() != 200) throw new IOException("status " + c.getResponseCode());
                try (InputStream in = c.getInputStream(); OutputStream out = target(name)) {
                    byte[] b = new byte[16384];
                    for (int n; (n = in.read(b)) > 0; ) out.write(b, 0, n);
                }
            } catch (IOException | RuntimeException e) {
                message = "تعذر حفظ النسخة";
            } finally {
                if (c != null) c.disconnect();
            }
            String m = message;
            ui.post(() -> Toast.makeText(this, m, Toast.LENGTH_LONG).show());
        }).start();
    }

    private OutputStream target(String name) throws IOException {
        if (Build.VERSION.SDK_INT < 29) return new FileOutputStream(new File(Environment.getExternalStoragePublicDirectory(Environment.DIRECTORY_DOWNLOADS), name));
        ContentValues v = new ContentValues();
        v.put(MediaStore.Downloads.DISPLAY_NAME, name);
        v.put(MediaStore.Downloads.MIME_TYPE, "application/octet-stream");
        Uri u = getContentResolver().insert(MediaStore.Downloads.EXTERNAL_CONTENT_URI, v);
        OutputStream out = u == null ? null : getContentResolver().openOutputStream(u);
        if (out == null) throw new IOException("no target");
        return out;
    }

    @SuppressWarnings("deprecation") // The replacement needs AndroidX or Android 13.
    @Override public void onBackPressed() {
        if (web != null && web.canGoBack()) web.goBack(); else moveTaskToBack(true);
    }

    // ---- small view kit

    private void clear() {
        turn++;
        if (web != null) { root.removeView(web); web.destroy(); web = null; }
        root.removeAllViews();
    }

    private int dp(int v) { return Math.round(v * getResources().getDisplayMetrics().density); }

    private LinearLayout page(String title) {
        clear();
        ScrollView scroll = new ScrollView(this);
        scroll.setFillViewport(true);
        scroll.setBackgroundResource(R.drawable.sky);
        LinearLayout p = new LinearLayout(this);
        p.setOrientation(LinearLayout.VERTICAL);
        p.setGravity(Gravity.CENTER_VERTICAL);
        p.setPadding(dp(24), dp(24), dp(24), dp(24));
        ImageView logo = new ImageView(this);
        logo.setImageResource(R.drawable.mark);
        LinearLayout.LayoutParams place = new LinearLayout.LayoutParams(dp(104), dp(80));
        place.bottomMargin = dp(18);
        p.addView(logo, place);
        TextView t = new TextView(this);
        t.setText(title);
        t.setTextSize(26);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setTextColor(Color.parseColor("#F3F6FF"));
        p.addView(t, space(20));
        scroll.addView(p, new ViewGroup.LayoutParams(-1, -1));
        root.addView(scroll, new FrameLayout.LayoutParams(-1, -1));
        return p;
    }

    private LinearLayout.LayoutParams space(int below) {
        LinearLayout.LayoutParams l = new LinearLayout.LayoutParams(-1, -2);
        l.bottomMargin = dp(below);
        return l;
    }

    private void text(LinearLayout p, String s) {
        TextView t = new TextView(this);
        t.setText(s);
        t.setTextSize(17);
        t.setTextColor(Color.parseColor("#A4B1CF"));
        p.addView(t, space(20));
    }

    private GradientDrawable box(int color) {
        GradientDrawable d = new GradientDrawable();
        d.setColor(color);
        d.setCornerRadius(dp(26));
        return d;
    }

    private void option(LinearLayout p, String title, String about, boolean strong, Runnable go) {
        LinearLayout b = new LinearLayout(this);
        b.setOrientation(LinearLayout.VERTICAL);
        b.setPadding(dp(24), dp(20), dp(24), dp(20));
        GradientDrawable face = box(getColor(R.color.panel));
        face.setStroke(dp(1), Color.parseColor(strong ? "#5C8FD8FF" : "#24A0BEFF"));
        b.setBackground(face);
        b.setFocusable(true);
        TextView t = new TextView(this), d = new TextView(this);
        t.setText(title);
        t.setTextSize(20);
        t.setTypeface(Typeface.DEFAULT_BOLD);
        t.setTextColor(Color.WHITE);
        d.setText(about);
        d.setTextSize(15);
        d.setTextColor(Color.parseColor("#A4B1CF"));
        b.addView(t);
        d.setPadding(0, dp(6), 0, 0);
        b.addView(d);
        b.setOnClickListener(v -> go.run());
        p.addView(b, space(14));
    }

    private void button(LinearLayout p, String title, boolean strong, Runnable go) {
        Button b = new Button(this);
        b.setText(title);
        b.setTextSize(17);
        b.setAllCaps(false);
        b.setMinHeight(dp(52));
        b.setStateListAnimator(null);
        b.setTextColor(Color.parseColor(strong ? "#0A1024" : "#F3F6FF"));
        b.setBackground(box(Color.parseColor(strong ? "#F6F8FF" : "#18233F")));
        b.setOnClickListener(v -> go.run());
        p.addView(b, space(12));
    }

    @Override protected void onDestroy() {
        turn++;
        if (web != null) web.destroy();
        super.onDestroy();
    }
}
