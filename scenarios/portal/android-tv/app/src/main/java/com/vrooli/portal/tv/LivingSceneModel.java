package com.vrooli.portal.tv;

/**
 * Pure, dependency-free decisions for the living scene: solar position, seasonal
 * daylight, weather coverage and the colour palette. Keeping this out of the
 * View lets the owner build exercise the behaviour without an Android device.
 */
final class LivingSceneModel {
    static final String SPRING = "spring";
    static final String SUMMER = "summer";
    static final String AUTUMN = "autumn";
    static final String WINTER = "winter";

    static final String CLEAR = "clear";
    static final String CLOUDY = "cloudy";
    static final String FOG = "fog";
    static final String RAIN = "rain";
    static final String SNOW = "snow";
    static final String STORM = "storm";

    static final class Palette {
        int skyTop;
        int skyMid;
        int skyHorizon;
        int haze;
        int sunCore;
        int sunGlow;
        int cloudLight;
        int cloudDark;
        int waterTop;
        int waterBottom;
        float light;
        float stars;
        float golden;
        float snowDepth;
        float cloudCover;
    }

    private static final class Key {
        final float hour;
        final int top, mid, horizon, haze, sun, glow, cloudLight, cloudDark, waterTop, waterBottom;
        Key(float hour, int top, int mid, int horizon, int haze, int sun, int glow,
            int cloudLight, int cloudDark, int waterTop, int waterBottom) {
            this.hour = hour; this.top = top; this.mid = mid; this.horizon = horizon;
            this.haze = haze; this.sun = sun; this.glow = glow;
            this.cloudLight = cloudLight; this.cloudDark = cloudDark;
            this.waterTop = waterTop; this.waterBottom = waterBottom;
        }
    }

    // Broad time-of-day bands. Times are relative to the season's sunrise and
    // sunset so a short winter day still gets a full dawn and dusk.
    private static final Key NIGHT = new Key(0f,
            0xff050b18, 0xff0b1730, 0xff1a2a44, 0xff223450,
            0xffdfe9f7, 0xff9fb6d8, 0xff2a3850, 0xff161f31, 0xff14243a, 0xff081320);
    private static final Key PRE_DAWN = new Key(0f,
            0xff0a1428, 0xff1b2947, 0xff4a3f56, 0xff3a3f58,
            0xffffd9b0, 0xffb57a72, 0xff3d4058, 0xff22263a, 0xff1a2a42, 0xff0a1524);
    private static final Key DAWN = new Key(0f,
            0xff243655, 0xff5f5f7d, 0xffc98a74, 0xff8d7a86,
            0xffffd2a0, 0xffe08a62, 0xffb08a92, 0xff5b4a5e, 0xff3a3f58, 0xff16243a);
    private static final Key SUNRISE = new Key(0f,
            0xff3c5d85, 0xff8291ad, 0xfff2bc8e, 0xffb9a79c,
            0xffffe4bc, 0xffffb877, 0xffe7c3a8, 0xff8a6f70, 0xff5a6078, 0xff233248);
    private static final Key MORNING = new Key(0f,
            0xff5a88b6, 0xff9fc0db, 0xffdbe4e5, 0xffb8c8d2,
            0xfffff2d8, 0xffffe2ad, 0xfff4f2ea, 0xffb8c0c8, 0xff557089, 0xff1d3348);
    private static final Key NOON = new Key(0f,
            0xff4f86bb, 0xff9cc5e3, 0xffe6eeee, 0xffc2d2dc,
            0xfffffdf2, 0xfffff0c4, 0xfffbfaf4, 0xffc3cbd2, 0xff4f728c, 0xff1b354a);
    private static final Key AFTERNOON = new Key(0f,
            0xff5486b8, 0xffa3c3dd, 0xffe8e3d5, 0xffc7c8c4,
            0xfffff4d8, 0xffffdda0, 0xfff6eee0, 0xffb9b6b2, 0xff536f85, 0xff1d3446);
    private static final Key GOLDEN = new Key(0f,
            0xff446894, 0xffa393a0, 0xfff0b078, 0xffc3a18e,
            0xffffe0ae, 0xffffb36c, 0xfff2cfae, 0xff9a7a76, 0xff5c6076, 0xff233248);
    private static final Key SUNSET = new Key(0f,
            0xff2d4269, 0xff7f5c72, 0xffe9875c, 0xff9c6e6c,
            0xffffc086, 0xffe8794e, 0xffc08a86, 0xff6d4a5a, 0xff453f58, 0xff1a263c);
    private static final Key DUSK = new Key(0f,
            0xff172444, 0xff343657, 0xff704a5c, 0xff4d3f56,
            0xffe8c4a8, 0xff9c5a5e, 0xff5a4c62, 0xff302a42, 0xff2a324c, 0xff111d30);

    private static final Key[][] KEYFRAMES = new Key[4][];

    static {
        KEYFRAMES[0] = keyframes(dayLength(SPRING));
        KEYFRAMES[1] = keyframes(dayLength(SUMMER));
        KEYFRAMES[2] = keyframes(dayLength(AUTUMN));
        KEYFRAMES[3] = keyframes(dayLength(WINTER));
    }

    private LivingSceneModel() {}

    private static Key[] keyframes(float dayLength) {
        float sunrise = 12f - dayLength / 2f;
        float sunset = 12f + dayLength / 2f;
        return new Key[]{
                key(NIGHT, 0f),
                key(PRE_DAWN, sunrise - 1.05f),
                key(DAWN, sunrise - 0.35f),
                key(SUNRISE, sunrise + 0.18f),
                key(MORNING, sunrise + 1.8f),
                key(NOON, 12f),
                key(AFTERNOON, 16f),
                key(GOLDEN, sunset - 1.15f),
                key(SUNSET, sunset - 0.04f),
                key(DUSK, sunset + 0.75f),
                key(NIGHT, sunset + 2.1f)
        };
    }

    static int seasonIndex(String raw) {
        switch (season(raw)) {
            case SPRING: return 0;
            case SUMMER: return 1;
            case AUTUMN: return 2;
            default: return 3;
        }
    }

    static String season(String raw) {
        if (SPRING.equals(raw) || SUMMER.equals(raw) || AUTUMN.equals(raw) || WINTER.equals(raw)) return raw;
        return WINTER;
    }

    static String condition(String raw) {
        if (CLEAR.equals(raw) || CLOUDY.equals(raw) || FOG.equals(raw) || RAIN.equals(raw) || SNOW.equals(raw) || STORM.equals(raw)) return raw;
        return CLEAR;
    }

    static float dayLength(String season) {
        switch (season(season)) {
            case SUMMER: return 15.5f;
            case SPRING: return 13.0f;
            case AUTUMN: return 11.5f;
            default: return 8.5f;
        }
    }

    static float sunrise(String season) { return 12f - dayLength(season) / 2f; }
    static float sunset(String season) { return 12f + dayLength(season) / 2f; }

    static float sunAltitude(float hour, String season) {
        float sunrise = sunrise(season), sunset = sunset(season);
        float h = wrap(hour);
        if (h >= sunrise && h <= sunset) {
            float progress = (h - sunrise) / (sunset - sunrise);
            return (float) Math.sin(Math.PI * clamp(progress, 0f, 1f));
        }
        float nightLength = 24f - (sunset - sunrise);
        float progress = h > sunset ? (h - sunset) / nightLength : (24f - sunset + h) / nightLength;
        return -(float) Math.sin(Math.PI * clamp(progress, 0f, 1f));
    }

    static float sunProgress(float hour, String season) {
        float sunrise = sunrise(season), sunset = sunset(season);
        float h = wrap(hour);
        if (h < sunrise || h > sunset) return -1f;
        return clamp((h - sunrise) / (sunset - sunrise), 0f, 1f);
    }

    static float moonProgress(float hour, String season) {
        float sunrise = sunrise(season), sunset = sunset(season);
        float h = wrap(hour);
        if (h >= sunrise && h <= sunset) return -1f;
        float nightLength = 24f - (sunset - sunrise);
        return clamp(h > sunset ? (h - sunset) / nightLength : (24f - sunset + h) / nightLength, 0f, 1f);
    }

    /** 0 at night, 1 in full daylight, with a long civil-twilight shoulder. */
    static float daylight(float hour, String season) {
        return smoothstep(-0.28f, 0.22f, sunAltitude(hour, season));
    }

    static float starVisibility(float hour, String season) {
        return 1f - smoothstep(-0.32f, -0.02f, sunAltitude(hour, season));
    }

    static float goldenAmount(float hour, String season) {
        float altitude = sunAltitude(hour, season);
        float nearHorizon = 1f - smoothstep(0.04f, 0.48f, Math.abs(altitude));
        return clamp(nearHorizon * smoothstep(0.02f, 0.20f, daylight(hour, season)), 0f, 1f);
    }

    static float snowDepth(String season) {
        switch (season(season)) {
            case SUMMER: return 0f;
            case SPRING: return 0.22f;
            case AUTUMN: return 0.27f;
            default: return 0.58f;
        }
    }

    static float cloudCover(String condition) {
        switch (condition(condition)) {
            case CLOUDY: return 0.72f;
            case FOG: return 0.58f;
            case RAIN: return 0.86f;
            case SNOW: return 0.80f;
            case STORM: return 1f;
            default: return 0.18f;
        }
    }

    static float wind(String condition) {
        switch (condition(condition)) {
            case RAIN: return 0.55f;
            case SNOW: return 0.35f;
            case STORM: return 1f;
            default: return 0.18f;
        }
    }

    static boolean snowing(String condition) { return SNOW.equals(condition(condition)); }
    static boolean raining(String condition) { String c = condition(condition); return RAIN.equals(c) || STORM.equals(c); }
    static boolean storming(String condition) { return STORM.equals(condition(condition)); }
    static boolean foggy(String condition) { return FOG.equals(condition(condition)); }

    static Palette palette(float hour, String season, String condition) {
        Palette p = new Palette();
        palette(hour, season, condition, p);
        return p;
    }

    static void palette(float hour, String season, String condition, Palette p) {
        String s = season(season), c = condition(condition);
        Key[] keys = KEYFRAMES[seasonIndex(s)];
        float h = wrap(hour);
        Key a = keys[0], b = keys[1];
        for (int i = 0; i < keys.length - 1; i++) {
            float start = keys[i].hour, end = keys[i + 1].hour;
            if (h >= start && h <= end) { a = keys[i]; b = keys[i + 1]; break; }
        }
        if (h < keys[0].hour || h > keys[keys.length - 1].hour) { a = keys[keys.length - 1]; b = keys[0]; }
        float span = b.hour - a.hour;
        if (span <= 0f) span += 24f;
        float start = a.hour;
        float local = h < start ? h + 24f : h;
        float t = smoothstep(0f, 1f, clamp((local - start) / span, 0f, 1f));
        p.skyTop = mix(a.top, b.top, t);
        p.skyMid = mix(a.mid, b.mid, t);
        p.skyHorizon = mix(a.horizon, b.horizon, t);
        p.haze = mix(a.haze, b.haze, t);
        p.sunCore = mix(a.sun, b.sun, t);
        p.sunGlow = mix(a.glow, b.glow, t);
        p.cloudLight = mix(a.cloudLight, b.cloudLight, t);
        p.cloudDark = mix(a.cloudDark, b.cloudDark, t);
        p.waterTop = mix(a.waterTop, b.waterTop, t);
        p.waterBottom = mix(a.waterBottom, b.waterBottom, t);

        float baseLight = daylight(hour, s);
        p.light = baseLight;
        p.stars = starVisibility(hour, s);
        p.golden = goldenAmount(hour, s);
        p.snowDepth = snowDepth(s);
        p.cloudCover = cloudCover(c);

        applyWeather(p, c, baseLight);
    }

    private static void applyWeather(Palette p, String condition, float baseLight) {
        float amount;
        int dayTint, nightTint;
        switch (condition) {
            case CLOUDY: amount = 0.22f; dayTint = 0xff8d9aa6; nightTint = 0xff1a2434; break;
            case FOG: amount = 0.40f; dayTint = 0xffc3ccce; nightTint = 0xff2a3540; break;
            case RAIN: amount = 0.48f; dayTint = 0xff5d6b78; nightTint = 0xff101a26; break;
            case SNOW: amount = 0.32f; dayTint = 0xffb7c3cb; nightTint = 0xff26313f; break;
            case STORM: amount = 0.62f; dayTint = 0xff3e4a57; nightTint = 0xff0a111c; break;
            default: amount = 0f; dayTint = 0; nightTint = 0; break;
        }
        if (amount <= 0f) return;
        int tint = mix(nightTint, dayTint, baseLight);
        p.skyTop = mix(p.skyTop, tint, amount);
        p.skyMid = mix(p.skyMid, tint, amount * 0.9f);
        p.skyHorizon = mix(p.skyHorizon, tint, amount * 0.72f);
        p.haze = mix(p.haze, tint, amount * 0.8f);
        p.cloudLight = mix(p.cloudLight, tint, amount * 0.35f);
        p.cloudDark = mix(p.cloudDark, mix(tint, 0xff000000, 0.28f), amount * 0.45f);
        p.waterTop = mix(p.waterTop, tint, amount * 0.55f);
        p.waterBottom = mix(p.waterBottom, mix(tint, 0xff000000, 0.35f), amount * 0.45f);
        float dim;
        switch (condition) {
            case CLOUDY: dim = 0.90f; break;
            case FOG: dim = 0.82f; break;
            case RAIN: dim = 0.68f; break;
            case SNOW: dim = 0.86f; break;
            case STORM: dim = 0.52f; break;
            default: dim = 1f; break;
        }
        p.light = clamp(baseLight * dim, 0f, 1f);
        p.golden *= (1f - amount * 0.55f);
        p.stars *= (1f - p.cloudCover * 0.72f);
    }

    private static Key key(Key source, float hour) {
        return new Key(hour, source.top, source.mid, source.horizon, source.haze, source.sun,
                source.glow, source.cloudLight, source.cloudDark, source.waterTop, source.waterBottom);
    }

    static int mix(int a, int b, float amount) {
        float t = clamp(amount, 0f, 1f);
        return 0xff000000
                | (Math.round(red(a) + (red(b) - red(a)) * t) << 16)
                | (Math.round(green(a) + (green(b) - green(a)) * t) << 8)
                | Math.round(blue(a) + (blue(b) - blue(a)) * t);
    }

    static int withAlpha(int color, int alpha) {
        return (clamp(alpha, 0, 255) << 24) | (color & 0x00ffffff);
    }

    static int red(int color) { return (color >> 16) & 0xff; }
    static int green(int color) { return (color >> 8) & 0xff; }
    static int blue(int color) { return color & 0xff; }

    static float clamp(float value, float low, float high) { return Math.max(low, Math.min(high, value)); }
    static int clamp(int value, int low, int high) { return Math.max(low, Math.min(high, value)); }

    static int scrimAlpha(float daylight, int nightAlpha, int dayAlpha) {
        return Math.round(nightAlpha + (dayAlpha - nightAlpha) * clamp(daylight, 0f, 1f));
    }

    static float smoothstep(float edge0, float edge1, float value) {
        if (edge0 == edge1) return value < edge0 ? 0f : 1f;
        float t = clamp((value - edge0) / (edge1 - edge0), 0f, 1f);
        return t * t * (3f - 2f * t);
    }

    static float wrap(float hour) {
        float value = hour % 24f;
        return value < 0f ? value + 24f : value;
    }
}
