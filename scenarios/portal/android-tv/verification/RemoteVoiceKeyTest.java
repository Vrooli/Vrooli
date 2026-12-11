package com.vrooli.portal.tv;

public final class RemoteVoiceKeyTest {
    public static void main(String[] args) {
        int voice = RemoteVoiceKeyPolicy.KEYCODE_VOICE_ASSIST;
        if (!RemoteVoiceKeyPolicy.consume(voice, true)) throw new AssertionError("Portal page must consume the assistant key");
        if (RemoteVoiceKeyPolicy.consume(voice, false)) throw new AssertionError("Other WebView pages must not consume the assistant key");
        if (RemoteVoiceKeyPolicy.consume(voice + 1, true)) throw new AssertionError("Other remote keys must not route to voice");
        if (!RemoteVoiceKeyPolicy.dispatchPress(voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, true)) throw new AssertionError("Initial assistant-key down must dispatch");
        if (RemoteVoiceKeyPolicy.dispatchPress(voice, 1, 0, true)) throw new AssertionError("Key up must not dispatch a second press");
        if (RemoteVoiceKeyPolicy.dispatchPress(voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 1, true)) throw new AssertionError("Held key repeats must not dispatch another press");
        if (RemoteVoiceKeyPolicy.dispatchPress(voice, RemoteVoiceKeyPolicy.ACTION_DOWN, 0, false)) throw new AssertionError("Unowned page must not dispatch");
        if (!RemoteVoiceKeyPolicy.portalOwnedPage("https://portal.example:23456/chat?mode=agent", "https://portal.example:23456")) throw new AssertionError("Portal route at the exact paired HTTPS origin must be accepted");
        for (String other : new String[]{"https://portal.example/chat", "https://other.example:23456/chat", "http://portal.example:23456/chat", "https://user@portal.example:23456/chat", "not a URL"}) {
            if (RemoteVoiceKeyPolicy.portalOwnedPage(other, "https://portal.example:23456")) throw new AssertionError("Untrusted Portal route accepted: " + other);
        }

        String requestId = "550e8400-e29b-41d4-a716-446655440000";
        String script = RemoteVoiceKeyPolicy.parentMessageScript(requestId);
        if (!script.contains("channel:'vrooli.portal.remote-voice.v1'")) throw new AssertionError("Missing parent protocol channel");
        if (!script.contains("action:'press',key:'Microphone'")) throw new AssertionError("Only microphone voice press may be sent");
        if (!script.contains("requestId:'" + requestId + "'")) throw new AssertionError("The request ID must bind this key press");
        if (!script.endsWith("window.location.origin);")) throw new AssertionError("Message target must be the exact loaded origin");
        for (String invalidId : new String[]{"arbitrary';evil()//", "0".repeat(36), "550e8400-e29b-11d4-a716-446655440000", "550e8400-e29b-41d4-0716-446655440000", "550E8400-E29B-41D4-A716-446655440000"}) {
            if (!RemoteVoiceKeyPolicy.parentMessageScript(invalidId).isEmpty()) throw new AssertionError("Non-canonical request ID reached JavaScript source: " + invalidId);
        }
        System.out.println("PASS: explicit voice-assistant key only, initial-down edge, Portal page gate, exact-origin parent message");
    }
}
