package com.vrooli.portal.tv;

import android.app.Application;

/** Captures process startup/build identity, the prior typed exit and bounded crash metadata. */
public final class PortalApplication extends Application {
    @Override public void onCreate() {
        super.onCreate();
        installCrashRecorder();
        try { ProcessDiagnostics.recordStartup(this); }
        catch (RuntimeException unavailable) {
            android.util.Log.w("PortalTV", "Optional process diagnostics could not start (" + unavailable.getClass().getSimpleName() + ")");
        }
    }

    /** Keep crash evidence local and bounded so the next launcher start can surface it. */
    private void installCrashRecorder() {
        final Thread.UncaughtExceptionHandler previous = Thread.getDefaultUncaughtExceptionHandler();
        Thread.setDefaultUncaughtExceptionHandler((thread, failure) -> {
            try {
                String type = failure == null ? "unknown" : failure.getClass().getSimpleName();
                if (type.length() > 96 || !type.matches("[A-Za-z0-9_$.-]+")) type = "Throwable";
                String name = thread == null || thread.getName() == null ? "unknown" : thread.getName();
                if (name.length() > 96 || !name.matches("[A-Za-z0-9_$.-]+")) name = "unknown";
                getSharedPreferences("portal-tv", MODE_PRIVATE).edit()
                        .putString("process.crash.class", type)
                        .putString("process.crash.thread", name)
                        .putString("process.crash.stack_hash", stackFingerprint(failure))
                        .putLong("process.crash.at_ms", System.currentTimeMillis())
                        .commit();
            } catch (RuntimeException ignored) { /* Crash recording must never replace the failure. */ }
            if (previous != null) previous.uncaughtException(thread, failure);
            else {
                android.os.Process.killProcess(android.os.Process.myPid());
                System.exit(11);
            }
        });
    }

    private static String stackFingerprint(Throwable failure) {
        long hash = 0xcbf29ce484222325L;
        StackTraceElement[] frames = failure == null ? null : failure.getStackTrace();
        int count = 0;
        if (frames != null) {
            for (StackTraceElement frame : frames) {
                if (frame == null || count >= 12) continue;
                String value = frame.getClassName() + "#" + frame.getMethodName() + ":" + frame.getLineNumber();
                for (int i = 0; i < value.length(); i++) {
                    hash ^= value.charAt(i);
                    hash *= 0x100000001b3L;
                }
                count++;
            }
        }
        return Long.toHexString(hash);
    }
}
