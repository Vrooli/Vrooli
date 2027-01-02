package com.vrooli.portal.tv;

public final class VoiceAssistantPolicyTest {
    public static void main(String[] args) {
        if (!VoiceAssistantPolicy.enabled(false, false)) throw new AssertionError("Assistant routing must default on");
        if (!VoiceAssistantPolicy.enabled(true, true)) throw new AssertionError("Explicitly enabled routing must stay on");
        if (VoiceAssistantPolicy.enabled(false, true)) throw new AssertionError("Explicitly disabled routing must stay off");
        if (!VoiceAssistantPolicy.shouldHandleInPortal(true)) throw new AssertionError("Enabled Portal assistant must handle the button");
        if (VoiceAssistantPolicy.shouldHandleInPortal(false)) throw new AssertionError("Disabled Portal assistant must forward to Google Assistant");
        if (!VoiceAssistantPolicy.shouldRequestRole(true, true, false)) throw new AssertionError("Enabled Portal assistant must request the available role");
        if (VoiceAssistantPolicy.shouldRequestRole(false, true, false)) throw new AssertionError("Disabled routing must not request the role");
        if (VoiceAssistantPolicy.shouldRequestRole(true, false, false)) throw new AssertionError("Unavailable role must not be requested");
        if (VoiceAssistantPolicy.shouldRequestRole(true, true, true)) throw new AssertionError("Held role must not be requested again");
        if (!VoiceAssistantPolicy.shouldOfferRole(true, true, false, false)) throw new AssertionError("First launch default-on must offer the role");
        if (VoiceAssistantPolicy.shouldOfferRole(true, true, false, true)) throw new AssertionError("Declined role prompt must not repeat every launch");
        if (VoiceAssistantPolicy.shouldOfferRole(false, true, false, false)) throw new AssertionError("Explicitly disabled routing must not prompt");
        if (!"Portal voice".equals(VoiceAssistantPolicy.status(true, true, true))) throw new AssertionError("Held role must report Portal");
        if (!"Google Assistant".equals(VoiceAssistantPolicy.status(true, false, true))) throw new AssertionError("Disabled routing must report Google Assistant");
        if (!"Google Assistant".equals(VoiceAssistantPolicy.status(true, true, false))) throw new AssertionError("Missing role must report the active system assistant");
        if (!"Not supported by this TV".equals(VoiceAssistantPolicy.status(false, true, false))) throw new AssertionError("Unavailable role must be reported");
        int[] launches = {0};
        VoiceAssistantPolicy.ApplicationMatch match = new VoiceAssistantPolicy.ApplicationMatch("webconsole");
        match.consider("web-console-tools", "Tools", () -> { throw new AssertionError("Partial match"); });
        if (match.launchUnique()) throw new AssertionError("Unexpected launch");
        match.consider("web-console", "Web Console", () -> launches[0]++);
        if (!match.launchUnique() || launches[0] != 1) throw new AssertionError("Expected one scenario launch");
        match.consider("com.example", "WEB_CONSOLE", () -> launches[0]++);
        if (match.launchUnique() || launches[0] != 1) throw new AssertionError("Ambiguous app launched");
        System.out.println("PASS: default-on assistant routing, opt-out, one-time role offer, status copy");
    }
}
