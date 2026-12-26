package com.vrooli.portal.tv;

public final class RemoteVoiceKeyTest {
    public static void main(String[] args) {
        int voice = RemoteVoiceKeyPolicy.KEYCODE_VOICE_ASSIST;
        int irVoice = RemoteVoiceKeyPolicy.KEYCODE_IR_VOICE;
        if (!RemoteVoiceKeyPolicy.consume(voice, true)) throw new AssertionError("Portal surface must consume the assistant key");
        if (!RemoteVoiceKeyPolicy.consume(irVoice, true)) throw new AssertionError("Portal surface must consume the IR voice key");
        if (RemoteVoiceKeyPolicy.consume(voice, false)) throw new AssertionError("Other surfaces must not consume the assistant key");
        if (RemoteVoiceKeyPolicy.consume(irVoice, false)) throw new AssertionError("Other surfaces must not consume the IR voice key");
        if (RemoteVoiceKeyPolicy.consume(voice + 1, true)) throw new AssertionError("Other remote keys must not route to voice");
        if (RemoteVoiceKeyPolicy.consume(irVoice + 1, true)) throw new AssertionError("Other IR keys must not route to voice");
        if (!RemoteVoiceKeyPolicy.shouldStart(false, irVoice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, true)) throw new AssertionError("IR voice key must start a gesture");
        if (!RemoteVoiceKeyPolicy.shouldFinish(true, irVoice, RemoteVoiceKeyPolicy.ACTION_UP)) throw new AssertionError("IR voice key must finish a gesture");
        if (!RemoteVoiceKeyPolicy.shouldStart(false, voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, true)) throw new AssertionError("Initial key-down must start a gesture");
        if (RemoteVoiceKeyPolicy.shouldStart(true, voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, true)) throw new AssertionError("Second key-down while active must not start another gesture");
        if (RemoteVoiceKeyPolicy.shouldStart(false, voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 1, true)) throw new AssertionError("Held key repeats must not start another gesture");
        if (RemoteVoiceKeyPolicy.shouldStart(false, voice + 1, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, true)) throw new AssertionError("Other keys must not start voice");
        if (RemoteVoiceKeyPolicy.shouldStart(false, voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, false)) throw new AssertionError("Non-Portal surfaces must not start voice");
        if (!RemoteVoiceKeyPolicy.shouldFinish(true, voice, RemoteVoiceKeyPolicy.ACTION_UP)) throw new AssertionError("Active gesture must finish on key-up");
        if (RemoteVoiceKeyPolicy.shouldFinish(false, voice, RemoteVoiceKeyPolicy.ACTION_UP)) throw new AssertionError("Inactive key-up must not emit an up gesture");
        if (RemoteVoiceKeyPolicy.shouldFinish(true, voice, RemoteVoiceKeyPolicy.ACTION_DOWN)) throw new AssertionError("Non-up actions must not finish a gesture");

        if (!RemoteVoiceKeyPolicy.portalOwnedPage("https://portal.example:23456/?tvVoice=1", "https://portal.example:23456")) throw new AssertionError("Portal route at the exact paired HTTPS origin must be accepted");
        if (RemoteVoiceKeyPolicy.portalOwnedPage("http://localhost:24965/?tvVoice=1", "http://localhost:24965")) throw new AssertionError("Release policy must require HTTPS");
        if (!RemoteVoiceKeyPolicy.portalOwnedPage("http://localhost:24965/?tvVoice=1", "http://localhost:24965", true)) throw new AssertionError("Debug preview loopback must be accepted for ADB reverse");
        if (RemoteVoiceKeyPolicy.portalOwnedPage("http://127.0.0.1:24965/?tvVoice=1", "http://localhost:24965", true)) throw new AssertionError("Debug loopback must compare exact host identity");
        if (RemoteVoiceKeyPolicy.portalOwnedPage("http://192.168.1.173:24965/?tvVoice=1", "http://192.168.1.173:24965", true)) throw new AssertionError("Debug cleartext is only for loopback");
        if (!RemoteVoiceKeyPolicy.portalSurface(true, "https://idp.example/login", "https://portal.example:23456")) throw new AssertionError("Native Portal shell must be a Portal surface");
        if (RemoteVoiceKeyPolicy.portalSurface(false, "https://idp.example/login", "https://portal.example:23456")) throw new AssertionError("Foreign sign-in pages must not be a Portal surface");
        for (String other : new String[]{"https://portal.example/chat", "https://other.example:23456/chat", "http://portal.example:23456/chat", "https://user@portal.example:23456/chat", "not a URL"}) {
            if (RemoteVoiceKeyPolicy.portalOwnedPage(other, "https://portal.example:23456")) throw new AssertionError("Untrusted Portal route accepted: " + other);
        }

        String requestId = "550e8400-e29b-41d4-a716-446655440000";
        String down = RemoteVoiceKeyPolicy.parentMessageScript(RemoteVoiceKeyPolicy.ACTION_KEY_DOWN, requestId);
        String up = RemoteVoiceKeyPolicy.parentMessageScript(RemoteVoiceKeyPolicy.ACTION_KEY_UP, requestId);
        for (String script : new String[]{down, up}) {
            if (!script.contains("channel:'vrooli.portal.remote-voice.v1'")) throw new AssertionError("Missing parent protocol channel");
            if (!script.contains("key:'Microphone'")) throw new AssertionError("Only microphone voice gestures may be sent");
            if (!script.contains("requestId:'" + requestId + "'")) throw new AssertionError("The request ID must bind this gesture");
            if (!script.endsWith("window.location.origin);")) throw new AssertionError("Message target must be the exact loaded origin");
        }
        if (!down.contains("action:'down'") || !up.contains("action:'up'")) throw new AssertionError("Down and up must carry exact actions");
        if (!RemoteVoiceKeyPolicy.parentMessageScript(RemoteVoiceKeyPolicy.ACTION_LEGACY_PRESS, requestId).contains("action:'press'")) throw new AssertionError("Legacy press action must remain representable");
        if (!RemoteVoiceKeyPolicy.parentMessageScript("hold", requestId).isEmpty()) throw new AssertionError("Unknown actions must not reach JavaScript source");
        for (String invalidId : new String[]{"arbitrary';evil()//", "0".repeat(36), "550e8400-e29b-11d4-a716-446655440000", "550e8400-e29b-41d4-0716-446655440000", "550E8400-E29B-41D4-A716-446655440000"}) {
            if (!RemoteVoiceKeyPolicy.parentMessageScript(RemoteVoiceKeyPolicy.ACTION_KEY_DOWN, invalidId).isEmpty()) throw new AssertionError("Non-canonical request ID reached JavaScript source: " + invalidId);
        }
        String generated = RemoteVoiceKeyPolicy.newRequestId();
        if (!RemoteVoiceKeyPolicy.validRequestId(generated)) throw new AssertionError("Generated request ID must be canonical UUIDv4");
        System.out.println("PASS: explicit assistant key only, down/up gesture edges, Portal native+origin gate, safe message actions");
    }
}
