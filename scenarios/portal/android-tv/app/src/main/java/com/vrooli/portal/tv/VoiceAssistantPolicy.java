package com.vrooli.portal.tv;

/** Pure policy for Portal's opt-out default assistant-button routing. */
final class VoiceAssistantPolicy {
    static final String ENABLED = "portal-assistant-enabled";
    static final String PROMPTED = "portal-assistant-role-prompted";
    static final String ACTION_OPEN = "com.vrooli.portal.tv.action.OPEN_ASSISTANT";

    // Match the Portal applicationRequest key, never a URL or arbitrary Intent.
    static final class ApplicationMatch {
        private final String key;
        private Runnable action;
        private int matches;

        ApplicationMatch(String key) { this.key = key; }

        void consider(String identity, String label, Runnable launch) {
            if (key == null || key.isEmpty() || key.length() > 256 || identity.isEmpty()) return;
            if (key.equals(normalize(identity)) || key.equals(normalize(label))) {
                matches++;
                action = launch;
            }
        }

        boolean launchUnique() {
            if (matches != 1) return false;
            action.run();
            return true;
        }

        private static String normalize(String name) {
            return java.text.Normalizer.normalize(name, java.text.Normalizer.Form.NFKC)
                    .toLowerCase(java.util.Locale.ROOT).replaceAll("[\\s_-]+", "");
        }
    }

    private VoiceAssistantPolicy() {}

    /** Portal owns the assistant button unless the operator turned it off. */
    static boolean enabled(boolean storedValue, boolean stored) {
        return !stored || storedValue;
    }

    static boolean shouldHandleInPortal(boolean enabled) {
        return enabled;
    }

    static boolean shouldRequestRole(boolean enabled, boolean available, boolean held) {
        return enabled && available && !held;
    }

    static boolean shouldOfferRole(boolean enabled, boolean available, boolean held, boolean prompted) {
        return shouldRequestRole(enabled, available, held) && !prompted;
    }

    static String status(boolean available, boolean enabled, boolean held) {
        if (!available) return "Not supported by this TV";
        if (!enabled || !held) return "Google Assistant";
        return "Portal voice";
    }
}
