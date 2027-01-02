package com.vrooli.portal.tv;

import android.app.role.RoleManager;
import android.content.ComponentName;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.os.Build;

/**
 * Reads the Android assistant role and controls Portal's own assistant
 * component. Disabling the component hands the role back to Android's
 * default assistant; Portal never attempts to assign a role behind the
 * operator's back.
 */
final class VoiceAssistantRole {
    private VoiceAssistantRole() {}

    static boolean enabled(Context context) {
        SharedPreferences preferences = context.getSharedPreferences("portal-tv", Context.MODE_PRIVATE);
        return VoiceAssistantPolicy.enabled(preferences.getBoolean(VoiceAssistantPolicy.ENABLED, true),
                preferences.contains(VoiceAssistantPolicy.ENABLED));
    }

    static void setEnabled(Context context, boolean enabled) {
        context.getSharedPreferences("portal-tv", Context.MODE_PRIVATE).edit()
                .putBoolean(VoiceAssistantPolicy.ENABLED, enabled).apply();
    }

    static boolean assistActivityEnabled(Context context) {
        return context.getPackageManager().getComponentEnabledSetting(new ComponentName(context, VoiceAssistActivity.class)) !=
                PackageManager.COMPONENT_ENABLED_STATE_DISABLED;
    }

    static void setAssistActivityEnabled(Context context, boolean enabled) {
        context.getPackageManager().setComponentEnabledSetting(new ComponentName(context, VoiceAssistActivity.class),
                enabled ? PackageManager.COMPONENT_ENABLED_STATE_ENABLED : PackageManager.COMPONENT_ENABLED_STATE_DISABLED,
                PackageManager.DONT_KILL_APP);
    }

    static boolean available(Context context) {
        if (Build.VERSION.SDK_INT < 29) return false;
        RoleManager roles = context.getSystemService(RoleManager.class);
        return roles != null && roles.isRoleAvailable(RoleManager.ROLE_ASSISTANT);
    }

    static boolean held(Context context) {
        if (Build.VERSION.SDK_INT < 29) return false;
        RoleManager roles = context.getSystemService(RoleManager.class);
        return roles != null && roles.isRoleHeld(RoleManager.ROLE_ASSISTANT);
    }
}
