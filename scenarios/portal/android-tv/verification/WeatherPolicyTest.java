package com.vrooli.portal.tv;

public final class WeatherPolicyTest {
    public static void main(String[] args) {
        equal("Seattle", WeatherPolicy.normalizePlaceQuery("  Seattle  "));
        equal("12345", WeatherPolicy.normalizePlaceQuery("12345"));
        rejects(null);
        rejects("x");
        rejects("a".repeat(81));
        rejects("Seattle\nWA");
        equal("clear", WeatherPolicy.condition(0));
        equal("cloudy", WeatherPolicy.condition(3));
        equal("fog", WeatherPolicy.condition(45));
        equal("rain", WeatherPolicy.condition(67));
        equal("snow", WeatherPolicy.condition(86));
        equal("storm", WeatherPolicy.condition(99));
        equal("unknown", WeatherPolicy.condition(100));
        System.out.println("Weather policy checks passed");
    }

    private static void rejects(String value) {
        try { WeatherPolicy.normalizePlaceQuery(value); throw new AssertionError("expected invalid place: " + value); }
        catch (IllegalArgumentException expected) { }
    }
    private static void equal(String expected, String actual) {
        if (!expected.equals(actual)) throw new AssertionError("expected " + expected + " but got " + actual);
    }
}
