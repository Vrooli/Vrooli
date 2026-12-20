package com.vrooli.portal.tv;

import android.accessibilityservice.AccessibilityService;
import android.accessibilityservice.AccessibilityServiceInfo;
import android.app.KeyguardManager;
import android.app.Notification;
import android.app.NotificationChannel;
import android.app.NotificationManager;
import android.app.PendingIntent;
import android.content.BroadcastReceiver;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.pm.ResolveInfo;
import android.os.Handler;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.provider.Settings;
import android.view.accessibility.AccessibilityEvent;

/** Opt-in device-local Home routing. Android Settings owns the binding permission. */
public final class HomeOverrideService extends AccessibilityService {
    static final String ENABLED = "home-override-enabled";
    static final String SETTINGS_ACTION = "com.vrooli.portal.tv.HOME_SETTINGS";
    private static final String CHANNEL = "vrooli-home-override";
    private static final int NOTIFICATION = 41;
    private static volatile HomeOverrideService live;
    private final HomeOverridePolicy policy = new HomeOverridePolicy();
    private final Handler handler = new Handler(Looper.getMainLooper());
    private SharedPreferences preferences;
    private boolean connected, receiverRegistered, bootPending;
    private boolean foreground;
    private String lastStockClass = "unknown";
    private int boot = -1, wakeGeneration, retryAttempt;
    private long pausedUntil;
    private final BroadcastReceiver wake = new BroadcastReceiver() {
        @Override public void onReceive(Context context, Intent intent) { deferWake(); }
    };
    private final SharedPreferences.OnSharedPreferenceChangeListener changed = (prefs, key) -> {
        if ("previous-home".equals(key) && connected) configure();
        if ("home-override-pause".equals(key) || "home-override-retry-at-ms".equals(key)) {
            if (connected && requested() && prefs.getString("home-override-pause", null) == null) {
                scheduleImmediateRetry();
            }
        }
        if (ENABLED.equals(key)) {
            if (connected) configure();
            if (requested()) {
                retryAttempt = 0; pausedUntil = 0;
                prefs.edit().remove("home-override-pause").remove("home-override-retry-at-ms").apply();
                startKeepAlive();
                considerWake();
                deferWake();
            } else {
                clearRetry();
                stopKeepAlive();
            }
        }
    };
    private final Runnable retry = this::retryAfterPause;

    /** Record Android's boot broadcast without launching an activity or changing accessibility settings. */
    public static final class BootReceiver extends BroadcastReceiver {
        @Override public void onReceive(Context context, Intent intent) {
            if (intent == null || !Intent.ACTION_BOOT_COMPLETED.equals(intent.getAction())) return;
            int boot = HomeBootMetadataPolicy.read(() -> Settings.Global.getInt(context.getContentResolver(), Settings.Global.BOOT_COUNT, -1));
            try {
                context.getSharedPreferences("portal-tv", MODE_PRIVATE).edit()
                        .putInt("home-override-broadcast-boot", boot)
                        .putString("home-override-broadcast-state", boot >= 0 ? "observed" : "unavailable")
                        .putLong("home-override-broadcast-time", System.currentTimeMillis()).apply();
            } catch (RuntimeException unavailable) {
                android.util.Log.w("PortalTV", "Boot metadata could not be saved (" + unavailable.getClass().getSimpleName() + ")");
            }
        }
    }

    static boolean connected() { HomeOverrideService service = live; return service != null && service.connected; }
    static boolean foreground() { HomeOverrideService service = live; return service != null && service.foreground; }
    static String lastStockClass() { HomeOverrideService service = live; return service == null ? "unknown" : service.lastStockClass; }
    static void homeArrived() { HomeOverrideService service = live; if (service != null) service.policy.homeArrived(); }
    private boolean requested() { return BuildConfig.HOME_ENABLED && preferences != null && preferences.getBoolean(ENABLED, false); }
    private void recordLifecycle(String event) {
        if (preferences != null) preferences.edit().putString("home-override-last-event", event)
                .putLong("home-override-last-event-time", System.currentTimeMillis()).apply();
    }

    @Override public void onCreate() {
        super.onCreate();
        live = this;
        preferences = getSharedPreferences("portal-tv", MODE_PRIVATE);
        preferences.registerOnSharedPreferenceChangeListener(changed);
        recordLifecycle("created");
    }

    @Override protected void onServiceConnected() {
        if (!BuildConfig.HOME_ENABLED) { disableSelf(); return; }
        live = this; connected = true;
        try {
            configure();
            if (!receiverRegistered) {
                IntentFilter filter = new IntentFilter(Intent.ACTION_SCREEN_ON); filter.addAction(Intent.ACTION_USER_PRESENT);
                if (android.os.Build.VERSION.SDK_INT >= 33) registerReceiver(wake, filter, Context.RECEIVER_NOT_EXPORTED);
                else registerReceiver(wake, filter);
                receiverRegistered = true;
            }
            boot = HomeBootMetadataPolicy.read(() -> Settings.Global.getInt(getContentResolver(), Settings.Global.BOOT_COUNT, -1));
            preferences.edit().putInt("home-override-connected-boot", boot).apply();
            recordLifecycle("connected");
            int previousBoot = HomeBootMetadataPolicy.read(() -> preferences.getInt("home-override-boot", -1));
            bootPending = HomeOverridePolicy.startForBoot(boot, previousBoot);
            long retryAt = preferences.getLong("home-override-retry-at-ms", 0);
            long delay = retryAt <= 0 ? 0 : Math.max(0, retryAt - System.currentTimeMillis());
            if (delay > 0) {
                pausedUntil = SystemClock.elapsedRealtime() + delay;
                handler.removeCallbacks(retry); handler.postDelayed(retry, delay);
            }
            if (requested()) { startKeepAlive(); considerWake(); deferWake(); }
        } catch (RuntimeException unavailable) { pause("connect-" + unavailable.getClass().getSimpleName()); }
    }

    private void configure() {
        ComponentName previous = ComponentName.unflattenFromString(preferences.getString("previous-home", ""));
        AccessibilityServiceInfo info = getServiceInfo();
        if (info == null) info = new AccessibilityServiceInfo();
        info.eventTypes = requested() && previous != null ? AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED : 0;
        info.feedbackType = AccessibilityServiceInfo.FEEDBACK_GENERIC;
        info.notificationTimeout = 0; info.flags = 0;
        // Other window metadata only clears one in-memory stock-Home boolean.
        // Never retrieve nodes, screen text, gestures or key streams.
        // Android 11 adds filters cumulatively; even a paused own-package filter
        // would remain after resuming. Gate delivery with eventTypes instead.
        info.packageNames = null;
        setServiceInfo(info);
    }

    private void startKeepAlive() {
        if (!connected || !requested() || !HomeIntegration.overrideAllowed(this)) return;
        if (foreground) { updateNotification(); return; }
        try { startForegroundService(new Intent(this, HomeOverrideService.class)); }
        catch (RuntimeException unavailable) { pause("start-" + unavailable.getClass().getSimpleName()); }
    }

    private Notification notification() {
        NotificationManager manager = getSystemService(NotificationManager.class);
        NotificationChannel channel = new NotificationChannel(CHANNEL, "TV Home override", NotificationManager.IMPORTANCE_LOW);
        channel.setSound(null, null); channel.enableVibration(false);
        if (manager != null) manager.createNotificationChannel(channel);
        Intent settings = new Intent(this, MainActivity.class).setAction(SETTINGS_ACTION).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        PendingIntent open = PendingIntent.getActivity(this, NOTIFICATION, settings, PendingIntent.FLAG_UPDATE_CURRENT | PendingIntent.FLAG_IMMUTABLE);
        String reason = preferences == null ? "none" : preferences.getString("home-override-pause", "none");
        boolean recovering = reason != null && !reason.isEmpty() && !"none".equals(reason) && SystemClock.elapsedRealtime() < pausedUntil;
        String text = recovering ? "Home override retrying · open Settings for diagnosis"
                : connected ? "Home override is active · open Settings to pause"
                : "Home override is reconnecting · open Settings to pause";
        return new Notification.Builder(this, CHANNEL).setSmallIcon(R.drawable.ic_settings)
                .setContentTitle("Vrooli TV").setContentText(text)
                .setContentIntent(open).setOngoing(true).setShowWhen(false).setCategory(Notification.CATEGORY_SERVICE).build();
    }

    private void updateNotification() {
        if (!foreground) return;
        try { startForeground(NOTIFICATION, notification()); } catch (RuntimeException ignored) { /* retry handles service start */ }
    }

    @Override public int onStartCommand(Intent intent, int flags, int startId) {
        if (!requested() || !HomeIntegration.overrideAllowed(this)) { stopKeepAlive(); return START_NOT_STICKY; }
        try {
            startForeground(NOTIFICATION, notification());
            foreground = true;
            return START_STICKY;
        } catch (RuntimeException unavailable) { pause("foreground-" + unavailable.getClass().getSimpleName()); return START_NOT_STICKY; }
    }

    private boolean interactive() { PowerManager power = getSystemService(PowerManager.class); return power != null && power.isInteractive(); }
    private boolean unlocked() { KeyguardManager keyguard = getSystemService(KeyguardManager.class); return keyguard != null && !keyguard.isKeyguardLocked(); }

    @Override public void onAccessibilityEvent(AccessibilityEvent event) {
        if (!connected || event == null || event.getEventType() != AccessibilityEvent.TYPE_WINDOW_STATE_CHANGED) return;
        if (SystemClock.elapsedRealtime() < pausedUntil) return;
        ComponentName stock = ComponentName.unflattenFromString(preferences.getString("previous-home", ""));
        if (stock != null && event.getPackageName() != null && stock.getPackageName().contentEquals(event.getPackageName()) && event.getClassName() != null) {
            String value = event.getClassName().toString();
            if (value.matches("[A-Za-z0-9_.$]{1,256}")) lastStockClass = value;
        }
        HomeOverridePolicy.Decision decision = policy.window(requested(), interactive(), unlocked(), preferences.getString("previous-home", ""),
                event.getPackageName() == null ? null : event.getPackageName().toString(),
                event.getClassName() == null ? null : event.getClassName().toString(), SystemClock.elapsedRealtime());
        handle(decision);
        if (decision == HomeOverridePolicy.Decision.IGNORE && (!interactive() || !unlocked())) deferWake();
    }

    private void deferWake() {
        if (!connected || !requested()) return;
        final int generation = ++wakeGeneration;
        for (long delay : new long[]{750, 2500}) handler.postDelayed(() -> { if (generation == wakeGeneration) considerWake(); }, delay);
    }
    private void considerWake() {
        if (!connected || !requested() || !interactive() || !unlocked()) return;
        if (SystemClock.elapsedRealtime() < pausedUntil) return;
        if (bootPending) {
            bootPending = false;
            preferences.edit().putInt("home-override-boot", boot).apply();
            openHome();
            return;
        }
        if (recoverAfterCrash()) { openHome(); return; }
        handle(policy.wake(true, true, true, SystemClock.elapsedRealtime()));
    }

    /** A crash in the launcher process must not become a silent permanent fallback to Google TV. */
    private boolean recoverAfterCrash() {
        if (preferences == null) return false;
        String reason = preferences.getString("process.exit.reason", "unknown");
        if (!"crash".equals(reason) && !"native_crash".equals(reason) && !"anr".equals(reason)) return false;
        long at = preferences.getLong("process.exit.timestamp_ms", 0);
        long now = System.currentTimeMillis();
        if (at <= 0 || now - at > LauncherHealthPolicy.RECENT_CRASH_MS) return false;
        long previousStart = preferences.getLong("process.started_at_ms", 0);
        if (previousStart <= 0) return false;
        if (preferences.getLong("process.exit.observed_at_ms", 0) < previousStart) return false;
        long recovered = preferences.getLong("home-recovered-at-ms", 0);
        if (recovered >= previousStart) return false;
        if (!portalIsSelectedHome()) return false;
        preferences.edit().putLong("home-recovered-at-ms", now).putString("home-override-last-event", "recovered-after-" + reason).apply();
        return true;
    }

    private boolean portalIsSelectedHome() {
        try {
            ResolveInfo home = getPackageManager().resolveActivity(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME), 0);
            return home != null && home.activityInfo != null && getPackageName().equals(home.activityInfo.packageName);
        } catch (RuntimeException unavailable) { return false; }
    }

    private void handle(HomeOverridePolicy.Decision decision) {
        if (decision == HomeOverridePolicy.Decision.PAUSE) pause("routing-burst");
        else if (decision == HomeOverridePolicy.Decision.OPEN_HOME) openHome();
    }
    private void openHome() {
        ++wakeGeneration;
        try {
            startActivity(new Intent(Intent.ACTION_MAIN).addCategory(Intent.CATEGORY_HOME)
                    .setComponent(new ComponentName(getPackageName(), "com.vrooli.portal.tv.HomeActivity"))
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP));
            retryAttempt = 0;
            pausedUntil = 0;
            if (preferences != null) preferences.edit().remove("home-override-pause").remove("home-override-retry-at-ms").apply();
            if (foreground) updateNotification();
        } catch (RuntimeException unavailable) { pause("launch-" + unavailable.getClass().getSimpleName()); }
    }

    /** Record a transient failure and retry with bounded backoff; never silently disable the override. */
    private void pause(String reason) {
        if (preferences == null) return;
        long now = System.currentTimeMillis();
        long delay = HomeOverrideRecoveryPolicy.retryDelayMs(reason, retryAttempt);
        retryAttempt = Math.min(retryAttempt + 1, 4);
        pausedUntil = SystemClock.elapsedRealtime() + delay;
        preferences.edit().putString("home-override-pause", reason)
                .putLong("home-override-last-failure-at-ms", now)
                .putLong("home-override-retry-at-ms", now + delay).apply();
        handler.removeCallbacks(retry);
        handler.postDelayed(retry, delay);
        updateNotification();
    }

    private void scheduleImmediateRetry() {
        handler.removeCallbacks(retry);
        pausedUntil = 0;
        retryAttempt = 0;
        if (preferences != null) preferences.edit().remove("home-override-pause").remove("home-override-retry-at-ms").apply();
        if (!connected || !requested() || !HomeIntegration.overrideAllowed(this)) return;
        startKeepAlive();
        considerWake();
        deferWake();
        updateNotification();
    }

    private void retryAfterPause() {
        if (!connected || !requested() || !HomeIntegration.overrideAllowed(this)) return;
        long remaining = pausedUntil - SystemClock.elapsedRealtime();
        if (remaining > 0) { handler.postDelayed(retry, Math.max(250, remaining)); return; }
        pausedUntil = 0;
        if (preferences != null) preferences.edit().remove("home-override-pause").remove("home-override-retry-at-ms").apply();
        startKeepAlive();
        considerWake();
        deferWake();
        updateNotification();
    }

    private void clearRetry() {
        handler.removeCallbacks(retry);
        pausedUntil = 0;
        retryAttempt = 0;
    }

    private void stopKeepAlive() { foreground = false; ++wakeGeneration; stopForeground(STOP_FOREGROUND_REMOVE); stopSelf(); }
    @Override public void onInterrupt() { /* No speech, key stream or gesture work. */ }
    @Override public boolean onUnbind(Intent intent) { recordLifecycle("unbound"); connected = false; clearRetry(); stopKeepAlive(); return false; }
    @Override public void onDestroy() {
        recordLifecycle("destroyed");
        connected = false; if (live == this) live = null;
        handler.removeCallbacksAndMessages(null);
        if (receiverRegistered) unregisterReceiver(wake);
        if (preferences != null) preferences.unregisterOnSharedPreferenceChangeListener(changed);
        super.onDestroy();
    }
}
