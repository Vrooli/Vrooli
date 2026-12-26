package com.vrooli.portal.tv;

import android.app.Activity;
import android.content.Intent;
import android.os.Bundle;

/** Transparent system-assistant trampoline that opens Portal voice while enabled. */
public final class VoiceAssistActivity extends Activity {
    @Override protected void onCreate(Bundle saved) {
        super.onCreate(saved);
        deliver();
        finish();
        overridePendingTransition(0, 0);
    }

    @Override protected void onNewIntent(Intent intent) {
        super.onNewIntent(intent);
        setIntent(intent);
        deliver();
        finish();
    }

    private void deliver() {
        if (!VoiceAssistantPolicy.shouldHandleInPortal(VoiceAssistantRole.enabled(this))) return;
        try {
            startActivity(new Intent(this, MainActivity.class)
                    .setAction(VoiceAssistantPolicy.ACTION_OPEN)
                    .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP | Intent.FLAG_ACTIVITY_SINGLE_TOP));
        } catch (RuntimeException unavailable) { /* Leave the system to recover the interrupted gesture. */ }
    }
}
