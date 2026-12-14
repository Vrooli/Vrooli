package com.vrooli.portal.tv;

public final class LivingSceneModelTest {
    public static void main(String[] args) {
        normalizesUnknownValues();
        seasonalDaylightIsCoherent();
        solarPositionCrossesTheSky();
        paletteReflectsTimeAndWeather();
        scrimFollowsDaylight();
        snowAndWeatherBandsAreOrdered();
        paletteWrapsAtMidnight();
        colourMathIsStable();
        System.out.println("Living scene model checks passed");
    }

    private static void normalizesUnknownValues() {
        equal("winter", LivingSceneModel.season(null));
        equal("winter", LivingSceneModel.season("monsoon"));
        equal("summer", LivingSceneModel.season("summer"));
        equal("clear", LivingSceneModel.condition(null));
        equal("clear", LivingSceneModel.condition(""));
        equal("storm", LivingSceneModel.condition("storm"));
    }

    private static void seasonalDaylightIsCoherent() {
        check(LivingSceneModel.dayLength("summer") > LivingSceneModel.dayLength("spring"), "summer should be longer than spring");
        check(LivingSceneModel.dayLength("spring") > LivingSceneModel.dayLength("autumn"), "spring should be longer than autumn");
        check(LivingSceneModel.dayLength("autumn") > LivingSceneModel.dayLength("winter"), "autumn should be longer than winter");
        check(LivingSceneModel.sunrise("summer") < LivingSceneModel.sunrise("winter"), "summer should rise earlier");
        check(LivingSceneModel.sunset("summer") > LivingSceneModel.sunset("winter"), "summer should set later");
        check(LivingSceneModel.daylight(12f, "winter") > 0.99f, "winter noon should be bright");
        check(LivingSceneModel.daylight(0f, "winter") < 0.01f, "winter midnight should be dark");
        check(LivingSceneModel.daylight(LivingSceneModel.sunrise("winter") - 0.7f, "winter") < 0.2f,
                "terrain should dim before sunrise");
        check(LivingSceneModel.daylight(LivingSceneModel.sunrise("winter") + 0.7f, "winter") > 0.3f,
                "terrain should pick up morning light");
    }

    private static void solarPositionCrossesTheSky() {
        for (String season : new String[]{"spring", "summer", "autumn", "winter"}) {
            float noon = LivingSceneModel.sunProgress(12f, season);
            check(noon > 0.45f && noon < 0.55f, "noon should be mid-arc in " + season);
            check(LivingSceneModel.sunAltitude(12f, season) > 0.99f, "noon sun should be high in " + season);
            check(LivingSceneModel.sunAltitude(0f, season) < -0.5f, "midnight sun should be below the horizon in " + season);
            check(LivingSceneModel.moonProgress(0f, season) > 0.3f && LivingSceneModel.moonProgress(0f, season) < 0.7f,
                    "midnight moon should be mid-arc in " + season);
            check(LivingSceneModel.moonProgress(12f, season) < 0f, "moon should be below the horizon at noon in " + season);
        }
        check(LivingSceneModel.sunProgress(0f, "winter") < 0f, "sun progress should be unavailable at midnight");
    }

    private static void paletteReflectsTimeAndWeather() {
        LivingSceneModel.Palette noon = LivingSceneModel.palette(12f, "summer", "clear");
        LivingSceneModel.Palette midnight = LivingSceneModel.palette(0f, "winter", "clear");
        check(noon.light > 0.99f, "clear summer noon should be fully lit");
        check(midnight.light < 0.01f, "clear winter midnight should be dark");
        check(noon.stars < 0.01f, "stars should be hidden at noon");
        check(midnight.stars > 0.99f, "stars should be visible at midnight");
        LivingSceneModel.Palette storm = LivingSceneModel.palette(12f, "summer", "storm");
        check(storm.light < noon.light * 0.6f, "storm should dim daylight");
        check(storm.cloudCover > noon.cloudCover, "storm should have more cloud");
        check(LivingSceneModel.palette(12f, "summer", "cloudy").stars < 0.01f, "daytime clouds should not reveal stars");
        check(LivingSceneModel.goldenAmount(LivingSceneModel.sunset("summer") - 0.15f, "summer") > 0.45f,
                "sunset should have a golden band");
        check(LivingSceneModel.goldenAmount(12f, "summer") < 0.05f, "noon should not be golden");
    }

    private static void snowAndWeatherBandsAreOrdered() {
        equalFloat(0f, LivingSceneModel.snowDepth("summer"));
        check(LivingSceneModel.snowDepth("winter") > LivingSceneModel.snowDepth("autumn"), "winter should have the deepest snow");
        check(LivingSceneModel.snowDepth("autumn") > LivingSceneModel.snowDepth("spring"), "autumn should keep slightly more snow than spring");
        check(LivingSceneModel.snowDepth("spring") > 0f, "spring should retain summit snow");
        check(LivingSceneModel.cloudCover("clear") < LivingSceneModel.cloudCover("cloudy"), "cloudy should exceed clear");
        check(LivingSceneModel.cloudCover("cloudy") < LivingSceneModel.cloudCover("rain"), "rain should exceed cloudy");
        check(LivingSceneModel.cloudCover("rain") < LivingSceneModel.cloudCover("storm"), "storm should exceed rain");
        check(LivingSceneModel.snowing("snow"), "snow should fall");
        check(!LivingSceneModel.snowing("rain"), "rain should not fall as snow");
        check(LivingSceneModel.raining("storm"), "storm should rain");
        check(LivingSceneModel.storming("storm"), "storm should be recognised");
        check(LivingSceneModel.foggy("fog"), "fog should be recognised");
        check(LivingSceneModel.wind("storm") > LivingSceneModel.wind("clear"), "storm should be windier");
    }

    private static void scrimFollowsDaylight() {
        equal(196, LivingSceneModel.scrimAlpha(0f, 196, 48));
        equal(48, LivingSceneModel.scrimAlpha(1f, 196, 48));
        equal(122, LivingSceneModel.scrimAlpha(0.5f, 196, 48));
        equal(48, LivingSceneModel.scrimAlpha(2f, 196, 48));
        equal(196, LivingSceneModel.scrimAlpha(-1f, 196, 48));
    }

    private static void paletteWrapsAtMidnight() {
        LivingSceneModel.Palette before = LivingSceneModel.palette(23.999f, "winter", "clear");
        LivingSceneModel.Palette after = LivingSceneModel.palette(0.001f, "winter", "clear");
        close(before.skyTop, after.skyTop, 2, "sky top wraps");
        close(before.skyHorizon, after.skyHorizon, 2, "sky horizon wraps");
        close(before.waterBottom, after.waterBottom, 2, "water wraps");
        check(Math.abs(before.light - after.light) < 0.01f, "light wraps");
        check(Math.abs(before.stars - after.stars) < 0.01f, "stars wrap");
    }

    private static void colourMathIsStable() {
        equal(0xff000000, LivingSceneModel.mix(0xff000000, 0xffffffff, 0f));
        equal(0xffffffff, LivingSceneModel.mix(0xff000000, 0xffffffff, 1f));
        equal(0xff808080, LivingSceneModel.mix(0xff000000, 0xffffffff, 0.5f));
        equal(0x80abcdef, LivingSceneModel.withAlpha(0xffabcdef, 0x80));
        equalFloat(0.5f, LivingSceneModel.smoothstep(0f, 1f, 0.5f));
        equalFloat(0f, LivingSceneModel.smoothstep(0f, 1f, -1f));
        equalFloat(1f, LivingSceneModel.smoothstep(0f, 1f, 2f));
        equalFloat(23.5f, LivingSceneModel.wrap(-0.5f));
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }

    private static void equal(String expected, String actual) {
        if (!expected.equals(actual)) throw new AssertionError("expected " + expected + " but got " + actual);
    }

    private static void equal(int expected, int actual) {
        if (expected != actual) throw new AssertionError("expected " + Integer.toHexString(expected) + " but got " + Integer.toHexString(actual));
    }

    private static void equalFloat(float expected, float actual) {
        if (Math.abs(expected - actual) > 0.0001f) throw new AssertionError("expected " + expected + " but got " + actual);
    }

    private static void close(int expected, int actual, int tolerance, String message) {
        if (Math.abs(LivingSceneModel.red(expected) - LivingSceneModel.red(actual)) > tolerance
                || Math.abs(LivingSceneModel.green(expected) - LivingSceneModel.green(actual)) > tolerance
                || Math.abs(LivingSceneModel.blue(expected) - LivingSceneModel.blue(actual)) > tolerance) {
            throw new AssertionError(message + ": " + Integer.toHexString(expected) + " vs " + Integer.toHexString(actual));
        }
    }
}
