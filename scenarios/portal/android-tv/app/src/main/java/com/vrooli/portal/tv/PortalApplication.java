package com.vrooli.portal.tv;

import android.app.Application;

/** Captures process startup/build identity and the prior typed exit record. */
public final class PortalApplication extends Application {
    @Override public void onCreate() {
        super.onCreate();
        try { ProcessDiagnostics.recordStartup(this); }
        catch (RuntimeException unavailable) {
            android.util.Log.w("PortalTV", "Optional process diagnostics could not start (" + unavailable.getClass().getSimpleName() + ")");
        }
    }
}
