import android.app.Instrumentation;
import android.app.KeyguardManager;
import android.content.Context;
import android.graphics.Point;
import android.hardware.display.DisplayManager;
import android.os.Looper;
import android.os.PowerManager;
import android.os.SystemClock;
import android.view.Display;
import android.view.KeyEvent;
import java.io.BufferedInputStream;
import java.io.PrintWriter;
import java.util.concurrent.ScheduledFuture;
import java.util.concurrent.ScheduledThreadPoolExecutor;
import java.util.concurrent.TimeUnit;

/**
 * Only for an SDK-owned disposable emulator. This process has a private ADB
 * pipe, no listener and no access to Studio credentials. The host checks the
 * pinned transport and lease. The guest checks a fresh display for every
 * query and before every non-neutral controller state.
 */
public final class GuestDisplay {
    private static final int[] KEYS = {
        KeyEvent.KEYCODE_DPAD_UP, KeyEvent.KEYCODE_DPAD_DOWN,
        KeyEvent.KEYCODE_DPAD_LEFT, KeyEvent.KEYCODE_DPAD_RIGHT,
        KeyEvent.KEYCODE_DPAD_CENTER, KeyEvent.KEYCODE_BACK,
        KeyEvent.KEYCODE_HOME, KeyEvent.KEYCODE_MENU
    };
    private final long[] held = new long[KEYS.length];
    private final Instrumentation input = new Instrumentation();
    private final KeyguardManager keyguard;
    private final PowerManager power;
    private final DisplayManager displays;
    private final ScheduledThreadPoolExecutor watchdog = new ScheduledThreadPoolExecutor(1);
    private ScheduledFuture<?> neutral;

    GuestDisplay(Context context) {
        watchdog.setRemoveOnCancelPolicy(true);
        keyguard = context.getSystemService(KeyguardManager.class);
        power = context.getSystemService(PowerManager.class);
        displays = context.getSystemService(DisplayManager.class);
    }

    boolean awake(Display display) {
        return display != null && display.isValid() && display.getState() == Display.STATE_ON
            && power.isInteractive() && !keyguard.isKeyguardLocked() && !keyguard.isDeviceLocked();
    }

    private synchronized void keys(int mask) {
        if (neutral != null) neutral.cancel(false);
        for (int i = 0; i < KEYS.length; i++) {
            if (held[i] != 0 && (mask & (1 << i)) == 0) {
                input.sendKeySync(new KeyEvent(held[i], SystemClock.uptimeMillis(), KeyEvent.ACTION_UP, KEYS[i], 0));
                held[i] = 0;
            }
        }
        // Independent upper bound if the host disappears during a hold.
        if (mask != 0) neutral = watchdog.schedule(() -> keys(0), 10500, TimeUnit.MILLISECONDS);
        for (int i = 0; i < KEYS.length; i++) {
            if (held[i] == 0 && (mask & (1 << i)) != 0) {
                held[i] = SystemClock.uptimeMillis();
                input.sendKeySync(new KeyEvent(held[i], held[i], KeyEvent.ACTION_DOWN, KEYS[i], 0));
            }
        }
    }

    private void serve() throws Exception {
        BufferedInputStream in = new BufferedInputStream(System.in);
        PrintWriter out = new PrintWriter(System.out, true);
        out.println("GUEST 1");
        try {
            for (;;) {
                int command = in.read();
                if (command == -1) break;
                Display display = displays.getDisplay(Display.DEFAULT_DISPLAY);
                if (command == '?') {
                    if (!awake(display)) {
                        out.println("LOCKED");
                        continue;
                    }
                    Point size = new Point();
                    display.getRealSize(size);
                    out.println("ON " + size.x + " " + size.y + " " + display.getRotation());
                } else if (command == 'K') {
                    int mask = in.read();
                    if (mask < 0) break;
                    if (mask != 0 && !awake(display)) {
                        out.println("LOCKED");
                        continue;
                    }
                    keys(mask);
                    out.println("OK");
                } else break;
            }
        } finally {
            keys(0);
        }
    }

    public static void main(String[] args) throws Exception {
        // app_process has no application context. Failure to attach leaves
        // the host on its ordinary display checks without controller support.
        Looper.prepareMainLooper();
        Class<?> platform = Class.forName("android.app.ActivityThread");
        Object thread = platform.getMethod("systemMain").invoke(null);
        Context context = (Context)platform.getMethod("getSystemContext").invoke(thread);
        final GuestDisplay bridge = new GuestDisplay(context);
        new Thread(() -> {
            try {
                if (args.length == 1 && args[0].equals("video")) {
                    // A virtual display requires the package of the existing
                    // shell UID. Never request permission to mirror secure layers.
                    Context shell = context.createPackageContext("com.android.shell", 0);
                    // Preparing a runtime must never start capture. Wait on the
                    // private stdin pipe until the owner opens this exact viewer.
                    if (System.in.read() == 'V') GuestVideo.stream(shell, bridge);
                } else if (args.length == 0) {
                    bridge.serve();
                }
            } catch (Exception e) {
                System.exit(1);
            }
            System.exit(0);
        }).start();
        // Service the display-change callbacks even when stdin is idle.
        Looper.loop();
    }
}
