package com.vrooli.portal.tv;

import org.json.JSONArray;
import org.json.JSONObject;
import java.io.BufferedReader;
import java.io.InputStreamReader;
import java.net.HttpURLConnection;
import java.net.URLEncoder;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ConcurrentMap;

/** Bounded, opt-in weather lookup for an explicitly entered city or postal code. */
final class WeatherClient {
    private static final ConcurrentMap<Thread, HttpURLConnection> ACTIVE_CONNECTIONS = new ConcurrentHashMap<>();

    static final class Current {
        final String place;
        final String condition;
        final double temperatureC;
        final double feelsLikeC;
        final double highC;
        final double lowC;
        final int humidity;
        final double windKmh;
        Current(String place, String condition, double temperatureC, double feelsLikeC,
                double highC, double lowC, int humidity, double windKmh) {
            this.place = place; this.condition = condition; this.temperatureC = temperatureC;
            this.feelsLikeC = feelsLikeC; this.highC = highC; this.lowC = lowC;
            this.humidity = humidity; this.windKmh = windKmh;
        }
    }

    static Current current(String query) throws Exception {
        String placeQuery = WeatherPolicy.normalizePlaceQuery(query);
        String encoded = URLEncoder.encode(placeQuery, "UTF-8");
        JSONObject search = new JSONObject(get("https://geocoding-api.open-meteo.com/v1/search?name=" + encoded + "&count=5&language=en&format=json"));
        JSONArray results = search.optJSONArray("results");
        if (results == null || results.length() == 0) throw new IllegalStateException("place_not_found");
        if (results.length() > 1) throw new IllegalStateException("place_ambiguous");
        JSONObject location = results.getJSONObject(0);
        double lat = location.getDouble("latitude"), lon = location.getDouble("longitude");
        String place = location.optString("name", placeQuery);
        String admin = location.optString("admin1", "");
        String country = location.optString("country", "");
        if (!admin.isEmpty() && !admin.equals(place)) place += ", " + admin;
        if (!country.isEmpty()) place += ", " + country;
        ensureActive();
        return current(lat, lon, place);
    }

    static Current current(double latitude, double longitude, String place) throws Exception {
        if (!Double.isFinite(latitude) || !Double.isFinite(longitude) || Math.abs(latitude) > 90 || Math.abs(longitude) > 180)
            throw new IllegalArgumentException("invalid_coordinates");
        JSONObject forecast = new JSONObject(get("https://api.open-meteo.com/v1/forecast?latitude=" + latitude + "&longitude=" + longitude
                + "&current=weather_code,temperature_2m,apparent_temperature,relative_humidity_2m,wind_speed_10m"
                + "&daily=temperature_2m_max,temperature_2m_min&timezone=auto&forecast_days=1"));
        JSONObject current = forecast.getJSONObject("current"), daily = forecast.getJSONObject("daily");
        return new Current(place, WeatherPolicy.condition(current.getInt("weather_code")),
                current.getDouble("temperature_2m"), current.getDouble("apparent_temperature"),
                daily.getJSONArray("temperature_2m_max").getDouble(0), daily.getJSONArray("temperature_2m_min").getDouble(0),
                current.getInt("relative_humidity_2m"), current.getDouble("wind_speed_10m"));
    }

    static void cancelRequest(Thread worker) {
        if (worker == null) return;
        HttpURLConnection connection = ACTIVE_CONNECTIONS.get(worker);
        if (connection != null) connection.disconnect();
    }

    private static String get(String address) throws Exception {
        ensureActive();
        HttpURLConnection connection = (HttpURLConnection) new URL(address).openConnection();
        Thread worker = Thread.currentThread();
        ACTIVE_CONNECTIONS.put(worker, connection);
        try {
            connection.setConnectTimeout(2200); connection.setReadTimeout(2800); connection.setRequestMethod("GET");
            connection.setRequestProperty("Accept", "application/json");
            connection.setRequestProperty("User-Agent", "Vrooli-Portal-TV/1.0 (weather background)");
            ensureActive();
            int status = connection.getResponseCode();
            if (status < 200 || status >= 300) throw new IllegalStateException("weather_http_" + status);
            StringBuilder body = new StringBuilder();
            try (BufferedReader reader = new BufferedReader(new InputStreamReader(connection.getInputStream(), StandardCharsets.UTF_8))) {
                String line;
                while ((line = reader.readLine()) != null) {
                    ensureActive();
                    if (body.length() + line.length() > 96000) throw new IllegalStateException("weather_response_too_large");
                    body.append(line);
                }
            }
            return body.toString();
        } finally {
            ACTIVE_CONNECTIONS.remove(worker, connection);
            connection.disconnect();
        }
    }

    private static void ensureActive() throws InterruptedException {
        if (Thread.currentThread().isInterrupted()) throw new InterruptedException("weather_lookup_cancelled");
    }

    private WeatherClient() {}
}
