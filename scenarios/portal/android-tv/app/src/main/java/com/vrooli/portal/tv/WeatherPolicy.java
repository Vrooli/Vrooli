package com.vrooli.portal.tv;

/** Pure weather input and WMO-code rules shared by Android and the owner verifier. */
final class WeatherPolicy {
    static String normalizePlaceQuery(String query) {
        String normalized = query == null ? "" : query.trim();
        if (normalized.length() < 2 || normalized.length() > 80) throw new IllegalArgumentException("invalid_weather_place");
        for (int i = 0; i < normalized.length(); i++) {
            if (Character.isISOControl(normalized.charAt(i))) throw new IllegalArgumentException("invalid_weather_place");
        }
        return normalized;
    }

    static String condition(int code) {
        if (code < 0 || code > 99) return "unknown";
        if (code == 0) return "clear";
        if (code <= 3) return "cloudy";
        if (code == 45 || code == 48) return "fog";
        if (code >= 51 && code <= 67 || code >= 80 && code <= 82) return "rain";
        if (code >= 71 && code <= 77 || code == 85 || code == 86) return "snow";
        if (code >= 95) return "storm";
        return "cloudy";
    }

    private WeatherPolicy() {}
}
