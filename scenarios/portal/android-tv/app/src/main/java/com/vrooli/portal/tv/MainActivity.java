package com.vrooli.portal.tv;

import android.app.Activity;
import android.app.AlertDialog;
import android.Manifest;
import android.content.BroadcastReceiver;
import android.content.Intent;
import android.content.IntentFilter;
import android.content.SharedPreferences;
import android.content.res.ColorStateList;
import android.content.pm.ResolveInfo;
import android.content.pm.PackageManager;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.location.Criteria;
import android.location.Location;
import android.location.LocationListener;
import android.location.LocationManager;
import android.net.Uri;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.inputmethod.EditorInfo;
import android.webkit.*;
import android.widget.*;
import org.json.*;
import java.net.URI;
import java.util.*;
import java.time.LocalDate;
import java.time.LocalTime;
import java.util.concurrent.*;

/** Native TV Home with optional Portal experiences. Android owns Home selection. */
public final class MainActivity extends Activity {
    private static final String LIBRARY = "Vrooli";
    private final NavigationState state = new NavigationState();
    private final ExecutorService network = Executors.newSingleThreadExecutor();
    private final ArtworkLoader artwork = new ArtworkLoader();
    private Map<String, View> targets = new LinkedHashMap<>();
    private static final class PageView {
        final FrameLayout host;
        final Map<String, View> targets = new LinkedHashMap<>();
        ScrollView scroll;
        PageView(FrameLayout host) { this.host = host; }
    }
    private final Map<String, PageView> pages = new HashMap<>();
    private final Set<String> dirtyPages = new HashSet<>();
    private final Map<View, View.OnFocusChangeListener> focusHandlers = new WeakHashMap<>();
    private final ExecutorService packageWorker = Executors.newSingleThreadExecutor();
    private final ExecutorService weatherWorker = Executors.newSingleThreadExecutor();
    private boolean packagesRefreshing, packagesLoaded, catalogueRefreshing;
    private long catalogueCheckedAt;
    private String cataloguePayload = "";
    private FrameLayout pageHost;
    private TextView librarySummary, openingCaption, openingCancel;
    private LinearLayout openingPanel;
    private final Map<String, View> tabs = new HashMap<>();
    private final List<JSONObject> catalogue = new ArrayList<>();
    private SharedPreferences preferences;
    private TvApps tvApplications;
    private HomeIntegration homeIntegration;
    private PortalClient client;
    private PortalDiscovery discovery;
    private final List<String> discoveredOrigins = new ArrayList<>();
    private String discoveryStatus = "Looking for Portal on your home network…";
    private boolean discovering;
    private FrameLayout root, content, browser;
    private LinearLayout shell;
    private View libraryShade;
    private View ambientWash;
    private View weatherShade;
    private ImageView weatherArtwork;
    private android.widget.ImageButton weatherButton;
    private boolean weatherRefreshing;
    private volatile Thread weatherThread;
    private int weatherRequestVersion;
    private boolean timeReceiverRegistered;
    private android.os.CancellationSignal locationCancellation;
    private LocationListener legacyLocationListener;
    private Runnable locationTimeout;
    private android.os.Handler locationHandler;
    private static final int WEATHER_LOCATION_PERMISSION_REQUEST = 4701;
    private static final long WEATHER_LOCATION_MAX_AGE_MS = 30 * 60 * 1000L;
    private WebView web;
    private ScrollView currentScroll;
    private Future<?> pending;
    private Future<?> weatherPending;
    private volatile int requestVersion;
    private boolean destroyed, catalogueLoaded, staleCatalogue, webIsSignIn;
    private boolean nativeRefreshPending;
    private boolean retainTabFocus;
    private String catalogueError;
    private String server = "";
    private String connectionDraft;
    private List<String> favoriteApps;
    private List<String> recentApps;
    private Set<String> favoriteExperiences;
    private String settingsSection = BuildConfig.HOME_ENABLED ? "Home" : "Portal";
    private FrameLayout settingsPane;
    private final Map<String, TextView> settingsCategories = new LinkedHashMap<>();
    private final BroadcastReceiver timeChanged = new BroadcastReceiver() {
        @Override public void onReceive(android.content.Context context, Intent intent) { refreshTimeWash(); refreshWeather(false); }
    };

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        preferences = getSharedPreferences("portal-tv", MODE_PRIVATE);
        tvApplications = new TvApps(getPackageManager(), getPackageName());
        homeIntegration = new HomeIntegration(this, preferences);
        if (BuildConfig.HOME_ENABLED) homeIntegration.rememberPrevious();
        server = preferences.getString("server", "");
        client = new PortalClient(server, preferences.getBoolean("allow-home-http", false));
        discovery = new PortalDiscovery(this);
        favoriteApps = readList("favorite-apps", Arrays.asList("org.smarttube.stable", "com.netflix.ninja", "com.amazon.amazonvideo.livingroom", "com.google.android.youtube.tv"));
        recentApps = readList("recent-apps", Collections.emptyList());
        favoriteExperiences = new LinkedHashSet<>(readList("favorite-experiences", Arrays.asList("web-console", "nutrition-planner")));
        state.page = preferences.getString("last-tab", "Home");
        if (saved != null) {
            state.page = saved.getString("page", "Home");
            state.appReturn = saved.getString("appReturn");
            state.libraryReturn = saved.getString("libraryReturn", "Home");
            state.settingsReturn = saved.getString("settingsReturn", "Home");
            settingsSection = saved.getString("settingsSection", settingsSection); connectionDraft = saved.getString("connectionDraft");
            state.filter = saved.getString("filter", "");
            Bundle focus = saved.getBundle("focused");
            if (focus != null) for (String key : focus.keySet()) state.focused.put(key, focus.getString(key));
            Bundle scroll = saved.getBundle("scroll");
            if (scroll != null) for (String key : scroll.keySet()) state.scroll.put(key, scroll.getInt(key));
        }
        loadCachedCatalogue();
        if (isHomeIntent(getIntent())) state.systemHome();
        getWindow().getDecorView().setSystemUiVisibility(View.SYSTEM_UI_FLAG_FULLSCREEN | View.SYSTEM_UI_FLAG_HIDE_NAVIGATION | View.SYSTEM_UI_FLAG_IMMERSIVE_STICKY);
        buildShell();
        render(true);
        handleConnection(getIntent());
        refreshTvApps();
        refreshWeather(false);
        android.os.Looper.myQueue().addIdleHandler(() -> { if (!destroyed) prewarmPage(LIBRARY); return false; });
    }
    private int dp(float value) { return TvTheme.dp(this, value); }
    private String automaticSeason() {
        int month = LocalDate.now().getMonthValue();
        if (month == 3 || month == 4 || month == 5) return "spring";
        if (month >= 6 && month <= 8) return "summer";
        if (month >= 9 && month <= 11) return "autumn";
        return "winter";
    }
    private void applyAmbientScene(ImageView scene) {
        String selected = preferences.getString("wallpaper-season", "auto");
        String season = "auto".equals(selected) ? automaticSeason() : selected;
        int image = R.drawable.horizon_dusk;
        if ("spring".equals(season)) image = R.drawable.horizon_spring;
        else if ("summer".equals(season)) image = R.drawable.horizon_summer;
        else if ("autumn".equals(season)) image = R.drawable.horizon_autumn;
        else if ("winter".equals(season)) image = R.drawable.horizon_winter;
        scene.setImageResource(image);
    }
    private TextView text(String value, int size, int color) { return TvTheme.text(this, value, size, color); }
    private LinearLayout column() { return TvTheme.column(this); }
    private LinearLayout row() {
        LinearLayout result = new LinearLayout(this);
        result.setGravity(Gravity.CENTER_VERTICAL);
        result.setClipChildren(false); result.setClipToPadding(false);
        return result;
    }
    private void buildShell() {
        root = new FrameLayout(this);
        ImageView scene = new ImageView(this);
        applyAmbientScene(scene);
        scene.setScaleType(ImageView.ScaleType.CENTER_CROP);
        scene.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        root.addView(scene, new FrameLayout.LayoutParams(-1, -1));
        weatherShade = new View(this);
        weatherShade.setBackgroundColor(weatherTint(preferences.getString("weather-condition", "")));
        root.addView(weatherShade, new FrameLayout.LayoutParams(-1, -1));
        weatherArtwork = new ImageView(this);
        weatherArtwork.setScaleType(ImageView.ScaleType.FIT_XY);
        weatherArtwork.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        root.addView(weatherArtwork, new FrameLayout.LayoutParams(-1, -1));
        applyWeatherVisuals(preferences.getString("weather-condition", ""));
        View wash = new View(this);
        ambientWash = wash;
        refreshTimeWash();
        root.addView(wash, new FrameLayout.LayoutParams(-1, -1));
        libraryShade = new View(this); libraryShade.setBackgroundColor(0xE6081425);
        root.addView(libraryShade, new FrameLayout.LayoutParams(-1, -1));
        shell = column(); shell.setPadding(dp(48), dp(28), dp(48), dp(30)); shell.setClipChildren(false); shell.setClipToPadding(false);
        root.addView(shell, new FrameLayout.LayoutParams(-1, -1));
        LinearLayout navigation = row();
        for (String name : new String[]{"Home", "TV apps", LIBRARY, "Inputs"}) {
            TextView tab = new NavigationTab(this, name);
            tab.setGravity(Gravity.CENTER); tab.setPadding(dp(8), dp(8), dp(8), dp(8));
            tab.setFocusable(true); tab.setClickable(true); tab.setId(View.generateViewId());
            tab.setOnClickListener(v -> { if (!name.equals(state.page)) navigate(name); });
            tab.setOnKeyListener((view, key, event) -> {
                if (key != android.view.KeyEvent.KEYCODE_DPAD_LEFT && key != android.view.KeyEvent.KEYCODE_DPAD_RIGHT) return false;
                String next = NavigationState.adjacentTab(name, key == android.view.KeyEvent.KEYCODE_DPAD_LEFT ? -1 : 1);
                if (next == null) return false;
                if (event.getAction() == android.view.KeyEvent.ACTION_DOWN) { tabs.get(next).requestFocus(); navigate(next); }
                return true;
            });
            tab.setOnFocusChangeListener((v, focused) -> {
                tab.setBackground(focused ? TvTheme.surface(this, 0xAD1F3448, true) : null);
            });
            LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-2, dp(44)); params.rightMargin = dp(20);
            navigation.addView(tab, params); tabs.put(name, tab);
        }
        View space = new View(this); navigation.addView(space, new LinearLayout.LayoutParams(0, 1, 1));
        weatherButton = new ImageButton(this); weatherButton.setImageResource(weatherIconResource(preferences.getString("weather-condition", ""))); weatherButton.setId(View.generateViewId());
        weatherButton.setContentDescription("Weather settings"); weatherButton.setFocusable(true); weatherButton.setClickable(true);
        weatherButton.setPadding(dp(10), dp(10), dp(10), dp(10)); weatherButton.setBackground(null); weatherButton.setStateListAnimator(null);
        weatherButton.setImageTintList(ColorStateList.valueOf(TvTheme.SECONDARY));
        weatherButton.setOnFocusChangeListener((view, focused) -> {
            weatherButton.setForeground(focused ? TvTheme.surface(this, android.graphics.Color.TRANSPARENT, true) : null);
            weatherButton.setImageTintList(ColorStateList.valueOf(focused ? TvTheme.FOCUS : TvTheme.SECONDARY));
            if (focused) state.focused.put("Home", "home-weather-icon");
        });
        weatherButton.setOnClickListener(view -> openWeatherSettings());
        navigation.addView(weatherButton, new LinearLayout.LayoutParams(dp(44), dp(44)));
        TextClock clock = new TextClock(this);
        clock.setFormat12Hour("h:mm a"); clock.setFormat24Hour("HH:mm");
        clock.setTextSize(21); clock.setTextColor(TvTheme.SECONDARY); clock.setGravity(Gravity.CENTER_VERTICAL);
        navigation.addView(clock, new LinearLayout.LayoutParams(-2, dp(44)));
        ImageButton settings = new ImageButton(this); settings.setId(View.generateViewId()); settings.setImageResource(R.drawable.ic_settings);
        settings.setContentDescription("Settings"); settings.setFocusable(true); settings.setClickable(true); settings.setPadding(dp(10), dp(10), dp(10), dp(10));
        settings.setBackground(null); settings.setStateListAnimator(null);
        settings.setImageTintList(new ColorStateList(new int[][]{new int[]{android.R.attr.state_focused}, new int[]{android.R.attr.state_selected}, new int[]{}}, new int[]{TvTheme.FOCUS, TvTheme.ACCENT, TvTheme.SECONDARY}));
        settings.setOnFocusChangeListener((v, focused) -> v.setForeground(focused ? TvTheme.surface(this, android.graphics.Color.TRANSPARENT, true) : null));
        settings.setOnClickListener(v -> navigate("Settings"));
        LinearLayout.LayoutParams sp = new LinearLayout.LayoutParams(dp(44), dp(44)); sp.leftMargin = dp(20);
        navigation.addView(settings, sp); tabs.put("Settings", settings);
        tabs.get("Inputs").setNextFocusRightId(weatherButton.getId()); weatherButton.setNextFocusLeftId(tabs.get("Inputs").getId());
        weatherButton.setNextFocusRightId(settings.getId()); settings.setNextFocusLeftId(weatherButton.getId());
        shell.addView(navigation, new LinearLayout.LayoutParams(-1, dp(46)));
        content = new FrameLayout(this); content.setClipChildren(false); content.setClipToPadding(false);
        LinearLayout.LayoutParams cp = new LinearLayout.LayoutParams(-1, 0, 1); cp.topMargin = dp(16); cp.leftMargin = -dp(48); cp.rightMargin = -dp(48);
        shell.addView(content, cp); root.setClipChildren(false);
        setContentView(root);
    }
    private void refreshTimeWash() {
        if (ambientWash == null) return;
        int hour = LocalTime.now().getHour();
        int sky = hour < 6 || hour >= 21 ? 0x80071322 : hour < 10 ? 0x602F3852 : hour < 16 ? 0x3019273A : hour < 20 ? 0x703A2939 : 0x80071322;
        ambientWash.setBackground(new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{sky, 0x00071322, 0xE0081320}));
    }
    private int weatherTint(String condition) {
        switch (condition) {
            case "clear": return 0x12F0B35A;
            case "cloudy": return 0x1E708397;
            case "fog": return 0x247A8A93;
            case "rain": return 0x38436C91;
            case "snow": return 0x287BA6BC;
            case "storm": return 0x44403D59;
            default: return android.graphics.Color.TRANSPARENT;
        }
    }
    private int weatherEffectResource(String condition) {
        switch (condition) {
            case "clear": return R.drawable.horizon_weather_clear;
            case "fog": return R.drawable.horizon_weather_fog;
            case "rain": return R.drawable.horizon_weather_rain;
            case "snow": return R.drawable.horizon_weather_snow;
            case "storm": return R.drawable.horizon_weather_storm;
            default: return 0;
        }
    }
    private void applyWeatherVisuals(String condition) {
        if (weatherShade != null) weatherShade.setBackgroundColor(weatherTint(condition));
        if (weatherArtwork == null) return;
        int image = weatherEffectResource(condition);
        if (image == 0) {
            weatherArtwork.setImageDrawable(null);
            weatherArtwork.setVisibility(View.GONE);
        } else {
            weatherArtwork.setImageResource(image);
            weatherArtwork.setVisibility(View.VISIBLE);
        }
    }
    private String weatherMode() {
        String mode = preferences.getString("weather-location-mode", "");
        if (!mode.isEmpty()) return mode;
        return preferences.getString("weather-query", "").trim().isEmpty() ? "none" : "city";
    }
    private String weatherIconDescription() {
        if (!preferences.getBoolean("weather-icon-enabled", true)) return "Weather icon hidden";
        String place = preferences.getString("weather-place", "");
        String condition = preferences.getString("weather-condition", "");
        String style = preferences.getString("weather-icon-style", "condition");
        String iconLabel = "cloud".equals(style) ? "Simple cloud icon" : "sun".equals(style) ? "Fixed sun icon" : "";
        String scene = !iconLabel.isEmpty()
                ? place.isEmpty() ? "Weather setup" : "Weather for " + place
                : condition.isEmpty() ? place.isEmpty() ? "Set up weather" : "saved scene for " + place
                : conditionLabel(condition) + (place.isEmpty() ? "" : " · " + place);
        return (iconLabel.isEmpty() ? "" : iconLabel + " · ") + scene + " · open weather settings";
    }
    private int weatherIconResource(String condition) {
        String style = preferences.getString("weather-icon-style", "condition");
        if ("cloud".equals(style)) return R.drawable.ic_weather;
        if ("sun".equals(style)) return R.drawable.ic_weather_sun;
        switch (condition) {
            case "clear": return R.drawable.ic_weather_sun;
            case "rain": return R.drawable.ic_weather_rain;
            case "snow": return R.drawable.ic_weather_snow;
            case "storm": return R.drawable.ic_weather_storm;
            case "fog": return R.drawable.ic_weather_fog;
            default: return R.drawable.ic_weather;
        }
    }
    private void openWeatherSettings() {
        settingsSection = "Preferences";
        state.focused.put("Settings", "settings-control:weather-device-location");
        navigate("Settings");
    }
    private boolean hasCoarseLocationPermission() {
        return checkSelfPermission(Manifest.permission.ACCESS_COARSE_LOCATION) == PackageManager.PERMISSION_GRANTED;
    }
    private boolean isRecentWeatherLocation(Location location) {
        if (location == null) return false;
        long age = System.currentTimeMillis() - location.getTime();
        return age >= 0 && age < WEATHER_LOCATION_MAX_AGE_MS;
    }
    private void cancelWeatherRequest() {
        weatherRequestVersion++;
        Thread worker = weatherThread;
        if (weatherPending != null) { weatherPending.cancel(true); weatherPending = null; }
        WeatherClient.cancelRequest(worker);
        weatherThread = null;
        clearLocationRequest();
        weatherRefreshing = false;
    }
    private void clearLocationRequest() {
        if (locationCancellation != null) { locationCancellation.cancel(); locationCancellation = null; }
        if (legacyLocationListener != null) {
            LocationManager manager = (LocationManager) getSystemService(LOCATION_SERVICE);
            if (manager != null) try { manager.removeUpdates(legacyLocationListener); } catch (RuntimeException ignored) { }
            legacyLocationListener = null;
        }
        if (locationTimeout != null) {
            if (locationHandler != null) locationHandler.removeCallbacks(locationTimeout);
            locationTimeout = null;
        }
        locationHandler = null;
    }
    private void refreshWeather(boolean force) {
        String mode = weatherMode();
        String query = preferences.getString("weather-query", "").trim();
        if (weatherRefreshing && !force) return;
        if (weatherRefreshing) cancelWeatherRequest();
        if (("device".equals(mode) && !hasCoarseLocationPermission())
                || (!"device".equals(mode) && ("none".equals(mode) || query.isEmpty()))) return;
        long now = System.currentTimeMillis();
        long attemptedAt = preferences.getLong("weather-attempted-at-ms", 0);
        long fetchedAt = preferences.getLong("weather-fetched-at-ms", 0);
        if (!force && (preferences.contains("weather-error") || attemptedAt > 0)) {
            long retryAge = now - attemptedAt;
            if (retryAge >= 0 && retryAge < 5 * 60 * 1000L) return;
        } else if (!force) {
            long successAge = now - fetchedAt;
            if (successAge >= 0 && successAge < 30 * 60 * 1000L) return;
        }
        weatherRefreshing = true;
        int generation = ++weatherRequestVersion;
        preferences.edit().putLong("weather-attempted-at-ms", System.currentTimeMillis()).apply();
        if ("device".equals(mode)) { requestWeatherLocation(generation); return; }
        fetchWeather(generation, () -> WeatherClient.current(query));
    }
    private void fetchWeather(int generation, java.util.concurrent.Callable<WeatherClient.Current> fetch) {
        weatherPending = weatherWorker.submit(() -> {
            Thread worker = Thread.currentThread(); weatherThread = worker;
            try {
                WeatherClient.Current result = fetch.call();
                runOnUiThread(() -> {
                    if (destroyed || generation != weatherRequestVersion) return;
                    weatherRefreshing = false;
                    preferences.edit().putString("weather-place", result.place).putString("weather-condition", result.condition)
                            .putLong("weather-fetched-at-ms", System.currentTimeMillis()).remove("weather-attempted-at-ms").remove("weather-error").apply();
                    applyWeatherVisuals(result.condition);
                    if (weatherButton != null) {
                        weatherButton.setContentDescription(weatherIconDescription());
                        weatherButton.setImageResource(weatherIconResource(result.condition));
                    }
                    if (!destroyed && "Settings".equals(state.page) && "Preferences".equals(settingsSection)) { dirtyPages.add("Settings"); showPage(false); }
                });
            } catch (Exception failure) {
                String message = failure instanceof IllegalStateException && "place_ambiguous".equals(failure.getMessage())
                        ? "Several places match · add a state, region, or country"
                        : failure instanceof IllegalStateException && "place_not_found".equals(failure.getMessage())
                        ? "Place not found · check the city or postal code"
                        : failure instanceof IllegalArgumentException && "invalid_weather_place".equals(failure.getMessage())
                        ? "Enter at least 2 characters for a city or postal code"
                        : "Weather update unavailable · keeping the saved scene";
                runOnUiThread(() -> failWeather(generation, message));
            } finally {
                if (weatherThread == worker) weatherThread = null;
            }
        });
    }
    private void failWeather(int generation, String message) {
        if (destroyed || generation != weatherRequestVersion) return;
        weatherRefreshing = false;
        preferences.edit().putString("weather-error", message).apply();
        if (!destroyed && "Settings".equals(state.page) && "Preferences".equals(settingsSection)) { dirtyPages.add("Settings"); showPage(false); }
    }
    private void requestWeatherLocation(int generation) {
        if (!hasCoarseLocationPermission()) { failWeather(generation, "Approximate location permission is off"); return; }
        LocationManager manager = (LocationManager) getSystemService(LOCATION_SERVICE);
        if (manager == null) { failWeather(generation, "TV location is unavailable · enter a city instead"); return; }
        List<String> providers;
        try {
            Criteria criteria = new Criteria(); criteria.setAccuracy(Criteria.ACCURACY_COARSE);
            List<String> availableProviders = manager.getProviders(criteria, true);
            providers = availableProviders == null ? new ArrayList<>() : new ArrayList<>(availableProviders);
            providers.removeIf(LocationManager.GPS_PROVIDER::equals);
            // Prefer the standard approximate provider, then accept another enabled
            // provider matching coarse criteria (for example an OEM fused provider).
            if (manager.isProviderEnabled(LocationManager.NETWORK_PROVIDER)
                    && !providers.contains(LocationManager.NETWORK_PROVIDER)) {
                providers.add(LocationManager.NETWORK_PROVIDER);
            }
            providers.sort(Comparator.comparingInt(name -> LocationManager.NETWORK_PROVIDER.equals(name) ? 0 : 1));
            if (providers.size() > 3) providers = new ArrayList<>(providers.subList(0, 3));
        } catch (RuntimeException unavailable) { failWeather(generation, "TV location is unavailable · enter a city instead"); return; }
        tryWeatherLocationProvider(generation, manager, providers, 0);
    }
    private void tryWeatherLocationProvider(int generation, LocationManager manager, List<String> providers, int index) {
        if (destroyed || generation != weatherRequestVersion) return;
        if (index >= providers.size()) { failWeather(generation, "TV location unavailable · enter a city instead"); return; }
        String provider = providers.get(index);
        try {
            if (android.os.Build.VERSION.SDK_INT >= 30) {
                android.os.CancellationSignal signal = new android.os.CancellationSignal(); locationCancellation = signal;
                android.os.Handler handler = new android.os.Handler(android.os.Looper.getMainLooper()); locationHandler = handler;
                locationTimeout = () -> { if (generation == weatherRequestVersion && locationCancellation == signal) { clearLocationRequest(); tryWeatherLocationProvider(generation, manager, providers, index + 1); } };
                handler.postDelayed(locationTimeout, 6000);
                manager.getCurrentLocation(provider, signal, getMainExecutor(), location -> {
                    if (generation != weatherRequestVersion || locationCancellation != signal) return;
                    handler.removeCallbacks(locationTimeout); locationTimeout = null; locationHandler = null; locationCancellation = null;
                    if (location == null) tryWeatherLocationProvider(generation, manager, providers, index + 1);
                    else fetchWeather(generation, () -> WeatherClient.current(location.getLatitude(), location.getLongitude(), "Approximate device location"));
                });
            } else {
                Location cached = manager.getLastKnownLocation(provider);
                if (isRecentWeatherLocation(cached)) {
                    fetchWeather(generation, () -> WeatherClient.current(cached.getLatitude(), cached.getLongitude(), "Approximate device location")); return;
                }
                android.os.Handler handler = new android.os.Handler(android.os.Looper.getMainLooper()); locationHandler = handler;
                LocationListener listener = new LocationListener() {
                    @Override public void onLocationChanged(Location location) {
                        if (generation != weatherRequestVersion || legacyLocationListener != this) return;
                        handler.removeCallbacks(locationTimeout); locationTimeout = null; locationHandler = null; legacyLocationListener = null;
                        if (isRecentWeatherLocation(location)) fetchWeather(generation, () -> WeatherClient.current(location.getLatitude(), location.getLongitude(), "Approximate device location"));
                        else tryWeatherLocationProvider(generation, manager, providers, index + 1);
                    }
                    @Override public void onStatusChanged(String name, int status, android.os.Bundle extras) { }
                    @Override public void onProviderEnabled(String name) { }
                    @Override public void onProviderDisabled(String name) { }
                };
                legacyLocationListener = listener;
                locationTimeout = () -> {
                    if (generation != weatherRequestVersion || legacyLocationListener != listener) return;
                    clearLocationRequest();
                    tryWeatherLocationProvider(generation, manager, providers, index + 1);
                };
                manager.requestSingleUpdate(provider, listener, android.os.Looper.getMainLooper()); handler.postDelayed(locationTimeout, 6000);
            }
        } catch (SecurityException denied) { clearLocationRequest(); tryWeatherLocationProvider(generation, manager, providers, index + 1); }
        catch (RuntimeException unavailable) { clearLocationRequest(); tryWeatherLocationProvider(generation, manager, providers, index + 1); }
    }
    private void enableWeatherLocation() {
        if ("device".equals(weatherMode())) {
            cancelWeatherRequest();
            String city = preferences.getString("weather-query", "").trim();
            preferences.edit().putString("weather-location-mode", city.isEmpty() ? "none" : "city")
                    .remove("weather-attempted-at-ms").apply();
            if (city.isEmpty()) clearWeatherScene(); else refreshWeather(true);
            render(false); return;
        }
        if (hasCoarseLocationPermission()) {
            preferences.edit().putString("weather-location-mode", "device").remove("weather-error").remove("weather-attempted-at-ms").apply();
            refreshWeather(true); render(false); return;
        }
        boolean asked = preferences.getBoolean("weather-location-permission-asked", false);
        if (asked && !shouldShowRequestPermissionRationale(Manifest.permission.ACCESS_COARSE_LOCATION)) {
            try { launchExternal(new Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + getPackageName()))); }
            catch (RuntimeException ignored) { notice("Enable approximate location in Android app permissions."); }
            return;
        }
        new AlertDialog.Builder(this).setTitle("Approximate location")
                .setMessage("Portal uses approximate location only to choose current weather for the background. The location is sent to Open-Meteo and isn't saved by Portal.")
                .setNegativeButton("Cancel", null).setPositiveButton("Continue", (dialog, which) -> {
                    preferences.edit().putBoolean("weather-location-permission-asked", true).apply();
                    requestPermissions(new String[]{Manifest.permission.ACCESS_COARSE_LOCATION}, WEATHER_LOCATION_PERMISSION_REQUEST);
                }).show();
    }
    @Override public void onRequestPermissionsResult(int requestCode, String[] permissions, int[] grantResults) {
        super.onRequestPermissionsResult(requestCode, permissions, grantResults);
        if (requestCode != WEATHER_LOCATION_PERMISSION_REQUEST) return;
        if (grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
            preferences.edit().putString("weather-location-mode", "device").remove("weather-attempted-at-ms").remove("weather-error").apply();
            refreshWeather(true);
        } else preferences.edit().putString("weather-error", "Approximate location permission was declined").apply();
        if ("Settings".equals(state.page) && "Preferences".equals(settingsSection)) render(false);
    }
    private void clearWeatherScene() {
        preferences.edit().remove("weather-place").remove("weather-condition").remove("weather-fetched-at-ms")
                .remove("weather-attempted-at-ms").remove("weather-error").apply();
        applyWeatherVisuals("");
        if (weatherButton != null) {
            weatherButton.setContentDescription(weatherIconDescription());
            weatherButton.setImageResource(weatherIconResource(""));
        }
    }
    private void savePosition() {
        if (currentScroll != null) state.scroll.put(state.page, currentScroll.getScrollY());
        if (!"Settings".equals(state.page)) preferences.edit().putString("last-tab", state.page).apply();
    }
    private void navigate(String destination) {
        long started = android.os.SystemClock.elapsedRealtimeNanos();
        savePosition(); state.navigate(destination);
        if ("Settings".equals(destination) || "Inputs".equals(destination)) dirtyPages.add(destination);
        showPage(true);
        UiTimings.record(destination, android.os.SystemClock.elapsedRealtimeNanos() - started);
    }
    private void render(boolean refresh) {
        dirtyPages.add(state.page); showPage(refresh);
    }
    private void showPage(boolean refresh) {
        if (destroyed) return;
        View focusedTab = getCurrentFocus() instanceof NavigationTab ? tabs.get(state.page) : null;
        retainTabFocus = focusedTab != null;
        PageView previous = null;
        for (PageView item : pages.values()) if (item.host.getVisibility() == View.VISIBLE) { previous = item; break; }
        if (previous != null) previous.scroll = currentScroll;
        if (dirtyPages.remove(state.page)) {
            PageView old = pages.remove(state.page);
            if (old != null) content.removeView(old.host);
        }
        for (PageView item : pages.values()) item.host.setVisibility(View.INVISIBLE);
        PageView page = pages.get(state.page);
        boolean cached = page != null;
        if (!cached) { page = new PageView(new FrameLayout(this)); pages.put(state.page, page); content.addView(page.host, new FrameLayout.LayoutParams(-1, -1)); }
        pageHost = page.host; pageHost.setClipChildren(false); pageHost.setClipToPadding(false); targets = page.targets; currentScroll = page.scroll; pageHost.setVisibility(View.VISIBLE);
        libraryShade.setVisibility("Home".equals(state.page) ? View.GONE : View.VISIBLE);
        for (Map.Entry<String, View> item : tabs.entrySet()) {
            boolean selected = item.getKey().equals(state.page);
            if (item.getValue() instanceof TextView) {
                TextView label = (TextView) item.getValue(); label.setTextColor(selected ? TvTheme.TEXT : TvTheme.SECONDARY);
                label.setTypeface(null, selected ? Typeface.BOLD : Typeface.NORMAL);
            }
            item.getValue().setSelected(selected);
        }
        boolean weatherVisible = "Home".equals(state.page) && preferences.getBoolean("weather-icon-enabled", true);
        weatherButton.setVisibility(weatherVisible ? View.VISIBLE : View.GONE); weatherButton.setFocusable(weatherVisible);
        weatherButton.setContentDescription(weatherIconDescription());
        tabs.get("Inputs").setNextFocusRightId(weatherVisible ? weatherButton.getId() : tabs.get("Settings").getId());
        tabs.get("Settings").setNextFocusLeftId(weatherVisible ? weatherButton.getId() : tabs.get("Inputs").getId());
        if (!cached) {
            if ("Home".equals(state.page)) home();
            else if ("TV apps".equals(state.page)) tvApps();
            else if (LIBRARY.equals(state.page)) library(false);
            else if ("Inputs".equals(state.page)) inputs();
            else settings(null);
            page.scroll = currentScroll;
        } else restoreFocus(null);
        if (focusedTab != null) focusedTab.requestFocus();
        View selectedTab = tabs.get(state.page);
        if (selectedTab != null && !targets.isEmpty()) selectedTab.setNextFocusDownId(targets.values().iterator().next().getId());
        retainTabFocus = false;
        UiTimings.page(cached); UiTimings.surface(state.page, browser != null, openingPanel != null && openingPanel.getVisibility() == View.VISIBLE);
        if (refresh && LIBRARY.equals(state.page)) content.post(() -> {
            if (destroyed || !LIBRARY.equals(state.page) || browser != null) return;
            if (!catalogueLoaded || catalogueCheckedAt == 0 || android.os.SystemClock.elapsedRealtime() - catalogueCheckedAt >= (catalogueError == null ? 60000 : 5000)) {
                beginDiscovery(); if (!server.isEmpty()) refreshCatalogue();
            }
        });
    }
    private void prewarmPage(String name) {
        if (destroyed || browser != null || name.equals(state.page) || (pages.containsKey(name) && !dirtyPages.contains(name))) return;
        String previousPage = state.page; FrameLayout previousHost = pageHost; Map<String, View> previousTargets = targets; ScrollView previousScroll = currentScroll;
        boolean previousRetain = retainTabFocus;
        retainTabFocus = true;
        PageView old = pages.remove(name); if (old != null) content.removeView(old.host);
        PageView page = new PageView(new FrameLayout(this)); page.host.setVisibility(View.INVISIBLE);
        pages.put(name, page); content.addView(page.host, new FrameLayout.LayoutParams(-1, -1));
        state.page = name; pageHost = page.host; targets = page.targets; currentScroll = null;
        try {
            if (LIBRARY.equals(name)) library(false); else tvApps();
            page.scroll = currentScroll; dirtyPages.remove(name); UiTimings.page(false);
        } finally {
            state.page = previousPage; pageHost = previousHost; targets = previousTargets; currentScroll = previousScroll;
            retainTabFocus = previousRetain;
        }
    }
    private void refreshTvApps() {
        if (destroyed || packagesRefreshing) return;
        packagesRefreshing = true;
        packageWorker.execute(() -> {
            boolean changed = false;
            try { changed = tvApplications.refresh(); } catch (RuntimeException ignored) { /* Retain the last installed snapshot. */ }
            final boolean updated = changed;
            runOnUiThread(() -> {
                boolean firstLoad = !packagesLoaded;
                packagesRefreshing = false; packagesLoaded = true; if (destroyed) return;
                if (updated || nativeRefreshPending || firstLoad) {
                    dirtyPages.add("Home"); if (updated || nativeRefreshPending || firstLoad) dirtyPages.add("TV apps"); nativeRefreshPending = false;
                    if (browser == null && dirtyPages.contains(state.page) && ("Home".equals(state.page) || "TV apps".equals(state.page))) { savePosition(); showPage(false); }
                    android.os.Looper.myQueue().addIdleHandler(() -> { if (!destroyed) prewarmPage("TV apps"); return false; });
                }
            });
        });
    }
    private View remember(View view, String id, String label) {
        final String page = state.page;
        view.setId(View.generateViewId()); view.setTag(id);
        view.setFocusable(true); view.setClickable(true); view.setContentDescription(label);
        registerFocusHandler(view, (v, focused) -> {
            TvTheme.focus(v, focused);
            if (focused) state.focused.put(page, id);
        });
        view.setBackground(TvTheme.surface(this, TvTheme.SURFACE, false));
        targets.put(id, view);
        return view;
    }
    private void registerFocusHandler(View view, View.OnFocusChangeListener handler) {
        focusHandlers.put(view, handler); view.setOnFocusChangeListener(handler);
    }
    private void addFocusHandler(View view, View.OnFocusChangeListener additional) {
        View.OnFocusChangeListener previous = focusHandlers.get(view);
        registerFocusHandler(view, (target, focused) -> {
            if (previous != null) previous.onFocusChange(target, focused);
            additional.onFocusChange(target, focused);
        });
    }
    private void restoreFocus(String fallback) {
        if (retainTabFocus) return;
        String id = state.focused.get(state.page);
        View target = "Home".equals(state.page) && "home-weather-icon".equals(id)
                && weatherButton != null && weatherButton.getVisibility() == View.VISIBLE ? weatherButton : targets.get(id);
        if (target == null) target = targets.get(fallback);
        if (target == null && !targets.isEmpty()) target = targets.values().iterator().next();
        if (target != null) target.requestFocus();
        if (currentScroll != null) {
            int y = state.scroll.getOrDefault(state.page, 0);
            ScrollView scroll = currentScroll;
            scroll.post(() -> { if (currentScroll == scroll) scroll.scrollTo(0, y); });
        }
    }
    private List<ResolveInfo> installedApps() {
        return tvApplications.installed();
    }
    private View appTile(ResolveInfo app, boolean compact) {
        String identity = app.activityInfo.packageName;
        String label = tvApplications.label(app);
        FrameLayout tile = new FrameLayout(this); tile.setClipChildren(false); tile.setClipToPadding(false);
        int titleHeight = dp(24);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, TvTheme.SURFACE, false)); card.setClipToOutline(true);
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = titleHeight;
        tile.addView(card, cardParams);
        ImageView image = new ImageView(this); image.setScaleType(ImageView.ScaleType.CENTER_CROP); image.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        Drawable banner = tvApplications.artwork(app, getResources());
        image.setImageDrawable(banner);
        card.addView(image, new FrameLayout.LayoutParams(-1, -1));
        View shade = new View(this); shade.setBackground(new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{0x68071322, 0x00071322, 0x68071322}));
        card.addView(shade, new FrameLayout.LayoutParams(-1, -1));
        if (favoriteApps.contains(identity)) {
            ImageView favorite = new ImageView(this); favorite.setImageResource(R.drawable.ic_favorite);
            favorite.setImageTintList(ColorStateList.valueOf(TvTheme.ACCENT)); favorite.setContentDescription("Favorite");
            favorite.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            FrameLayout.LayoutParams favoriteParams = new FrameLayout.LayoutParams(dp(20), dp(20), Gravity.TOP | Gravity.RIGHT); favoriteParams.setMargins(0, dp(8), dp(8), 0);
            card.addView(favorite, favoriteParams);
        }
        TextView name = text(label, compact ? 18 : 17, TvTheme.TEXT); name.setGravity(Gravity.CENTER_VERTICAL | Gravity.LEFT); name.setMaxLines(1); name.setEllipsize(TextUtils.TruncateAt.END); name.setAlpha(0f);
        name.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        name.setShadowLayer(dp(3), 0, dp(1), 0xCC000000);
        FrameLayout.LayoutParams nameParams = new FrameLayout.LayoutParams(-1, titleHeight, Gravity.TOP); nameParams.leftMargin = dp(4); nameParams.rightMargin = dp(4);
        tile.addView(name, nameParams);
        remember(tile, "app:" + identity, label + (favoriteApps.contains(identity) ? ", favorite" : "") + ", hold OK for options");
        tile.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        registerFocusHandler(tile, (v, focused) -> {
            TvTheme.focus(card, focused);
            name.animate().cancel(); name.setAlpha(focused ? 1f : 0f);
            if (focused) state.focused.put(state.page, "app:" + identity);
        });
        tile.setOnLongClickListener(v -> { appOptions(app); return true; });
        tile.setOnKeyListener((v, key, event) -> {
            if (key != android.view.KeyEvent.KEYCODE_MENU) return false;
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) appOptions(app);
            return true;
        });
        tile.setOnClickListener(v -> {
            try {
                launchExternal(tvApplications.launch(app));
                nativeRefreshPending = true;
                recentApps.remove(identity); recentApps.add(0, identity);
                while (recentApps.size() > 128) recentApps.remove(recentApps.size() - 1);
                saveList("recent-apps", recentApps);
                dirtyPages.add("Home");
            }
            catch (Exception ignored) {
                nativeRefreshPending = true;
                refreshTvApps();
                notice("This app is unavailable. Refreshing your TV apps list.");
            }
        });
        return tile;
    }
    private void home() {
        LinearLayout body = column(); body.setGravity(Gravity.BOTTOM); body.setClipChildren(false); body.setClipToPadding(false);
        TextView title = text("Your apps", 18, TvTheme.TEXT); title.setContentDescription("Your apps"); title.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_YES);
        if (android.os.Build.VERSION.SDK_INT >= 28) title.setAccessibilityHeading(true);
        title.setPadding(dp(6), 0, 0, dp(14)); body.addView(title);
        HorizontalScrollView strip = new HorizontalScrollView(this); strip.setHorizontalScrollBarEnabled(false); strip.setClipToPadding(false); strip.setClipChildren(false); strip.setSmoothScrollingEnabled(true);
        LinearLayout apps = row(); apps.setPadding(dp(8), dp(5), dp(8), dp(5)); apps.setClipChildren(false); apps.setClipToPadding(false);
        List<ResolveInfo> installed = installedApps();
        Map<String, ResolveInfo> byPackage = new LinkedHashMap<>(); for (ResolveInfo app : installed) byPackage.put(app.activityInfo.packageName, app);
        List<String> identities = NavigationState.homeApps(new ArrayList<>(byPackage.keySet()), recentApps, favoriteApps);
        for (String identity : identities) {
            LinearLayout.LayoutParams tp = new LinearLayout.LayoutParams(dp(176), dp(100)); tp.rightMargin = dp(16);
            apps.addView(appTile(byPackage.get(identity), true), tp);
        }
        if (identities.isEmpty() && !packagesLoaded) {
            for (int i = 0; i < 5; i++) { LinearLayout.LayoutParams tp = new LinearLayout.LayoutParams(dp(176), dp(100)); tp.rightMargin = dp(16); apps.addView(appSkeletonTile(), tp); }
        }
        apps.addView(homeDestination("All TV apps", "all-tv", android.R.drawable.ic_menu_agenda, () -> navigate("TV apps")), homeCardParams());
        apps.addView(homeDestination("All Vrooli apps", "all-vrooli", R.drawable.portal, () -> {
            state.filter = ""; state.focused.remove(LIBRARY); state.scroll.put(LIBRARY, 0); dirtyPages.add(LIBRARY); navigate(LIBRARY);
        }), homeCardParams());
        for (int index = 0; index < apps.getChildCount(); index++) {
            View tile = apps.getChildAt(index);
            tile.setNextFocusLeftId(apps.getChildAt(Math.max(0, index - 1)).getId());
            tile.setNextFocusRightId(apps.getChildAt(Math.min(apps.getChildCount() - 1, index + 1)).getId());
        }
        strip.addView(apps, new HorizontalScrollView.LayoutParams(-2, -1));
        body.addView(strip, new LinearLayout.LayoutParams(-1, dp(114)));
        pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
        wireUpToNavigation(apps);
        if (identities.isEmpty()) { if (!retainTabFocus) tabs.get("Home").requestFocus(); }
        else restoreFocus("app:" + identities.get(0));
    }
    private LinearLayout.LayoutParams homeCardParams() {
        LinearLayout.LayoutParams value = new LinearLayout.LayoutParams(dp(176), dp(100)); value.rightMargin = dp(16); return value;
    }
    private View homeDestination(String label, String identity, int icon, Runnable open) {
        LinearLayout tile = column(); tile.setGravity(Gravity.CENTER); tile.setPadding(dp(10), dp(10), dp(10), dp(10));
        ImageView mark = new ImageView(this); mark.setImageResource(icon); mark.setScaleType(ImageView.ScaleType.FIT_CENTER); tile.addView(mark, new LinearLayout.LayoutParams(dp(44), dp(44)));
        TextView caption = text(label, 18, TvTheme.TEXT); caption.setGravity(Gravity.CENTER); tile.addView(caption);
        remember(tile, identity, label); tile.setOnClickListener(v -> open.run()); return tile;
    }
    private void heading(LinearLayout body, String title, String description) {
        TextView name = text(title, 28, TvTheme.TEXT); body.addView(name);
        if (description != null) { TextView subtitle = text(description, 16, TvTheme.SECONDARY); subtitle.setPadding(0, dp(6), 0, dp(12)); body.addView(subtitle); }
    }
    private ScrollView grid(LinearLayout body, List<View> cards, int columns, int height) {
        return grid(body, cards.size(), cards::get, columns, height, null, null);
    }
    private ScrollView grid(LinearLayout body, int count, java.util.function.IntFunction<View> createCard, int columns, int height, CatalogueWindow window) {
        return grid(body, count, createCard, columns, height, window, null);
    }
    private ScrollView grid(LinearLayout body, int count, java.util.function.IntFunction<View> createCard, int columns, int height, CatalogueWindow window, View upFocusTarget) {
        // The parent controls whether the ScrollView's render node clips to its
        // bounds. TvTheme.column disables it for focus effects; grid pages need
        // a real viewport so offscreen rows cannot cover the fixed controls.
        body.setClipChildren(true); body.setClipToPadding(true);
        ScrollView scroll = new ScrollView(this); scroll.setClipChildren(true); scroll.setClipToPadding(true); scroll.setFillViewport(false); scroll.setVerticalScrollBarEnabled(false);
        LinearLayout rows = column(); rows.setPadding(dp(8), dp(14), dp(8), dp(14));
        List<View> cards = new ArrayList<>();
        Runnable append = new Runnable() {
            @Override public void run() {
                if (window != null && !cards.isEmpty()) window.append();
                int end = window == null ? count : window.end();
                for (int offset = cards.size(); offset < end; offset += columns) {
                    LinearLayout line = row();
                    for (int col = 0; col < columns; col++) {
                        int index = offset + col;
                        View item = index < end ? createCard.apply(index) : new View(MainActivity.this);
                        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, dp(height), 1); if (col < columns - 1) lp.rightMargin = dp(16);
                        line.addView(item, lp);
                        if (index < end) {
                            cards.add(item);
                            addFocusHandler(item, (view, focused) -> {
                                if (focused && window != null && window.hasMore() && index >= cards.size() - columns * 2) run();
                            });
                        }
                    }
                    LinearLayout.LayoutParams rp = new LinearLayout.LayoutParams(-1, -2); rp.bottomMargin = dp(14); rows.addView(line, rp);
                }
                // Update the old last row as well, so D-pad Down crosses each batch boundary.
                for (int i = 0; i < cards.size(); i++) {
                    View item = cards.get(i);
                    if (i % columns > 0) item.setNextFocusLeftId(cards.get(i - 1).getId());
                    if (i % columns + 1 < columns && i + 1 < cards.size()) item.setNextFocusRightId(cards.get(i + 1).getId());
                    if (i >= columns) item.setNextFocusUpId(cards.get(i - columns).getId());
                    if (i + columns < cards.size()) item.setNextFocusDownId(cards.get(i + columns).getId());
                }
            }
        };
        append.run();
        if (upFocusTarget != null && upFocusTarget.getId() != View.NO_ID) {
            int topRowCount = CatalogueFocusPolicy.topRowFocusCount(cards.size(), columns);
            for (int i = 0; i < topRowCount; i++) cards.get(i).setNextFocusUpId(upFocusTarget.getId());
        }
        if (window != null) scroll.setOnScrollChangeListener((view, x, y, oldX, oldY) -> {
            if (currentScroll == scroll && window.hasMore() && y + scroll.getHeight() >= rows.getHeight() - dp((height + 14) * 2)) append.run();
        });
        scroll.addView(rows); body.addView(scroll, new LinearLayout.LayoutParams(-1, 0, 1)); currentScroll = scroll;
        return scroll;
    }
    private void wireUpToNavigation(ViewGroup group) {
        View tab = tabs.get(state.page);
        for (int i = 0; i < group.getChildCount(); i++) if (group.getChildAt(i).isFocusable() && tab != null) group.getChildAt(i).setNextFocusUpId(tab.getId());
    }
    private void tvApps() {
        LinearLayout body = column(); List<View> cards = new ArrayList<>();
        for (ResolveInfo app : NavigationState.libraryApps(installedApps(), value -> value.activityInfo.packageName, tvApplications::label, favoriteApps)) cards.add(appTile(app, false));
        if (cards.isEmpty() && !packagesLoaded) for (int i = 0; i < 10; i++) cards.add(appSkeletonTile());
        grid(body, cards, 5, 98); pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
        for (int i = 0; i < Math.min(5, cards.size()); i++) cards.get(i).setNextFocusUpId(tabs.get("TV apps").getId());
        if (!cards.isEmpty()) restoreFocus((String) cards.get(0).getTag());
    }
    private void appOptions(ResolveInfo app) {
        String identity = app.activityInfo.packageName;
        boolean favorite = favoriteApps.contains(identity);
        boolean system = (app.activityInfo.applicationInfo.flags & android.content.pm.ApplicationInfo.FLAG_SYSTEM) != 0;
        List<String> actions = new ArrayList<>(Arrays.asList(favorite ? "Remove from favorites" : "Add to favorites", "App info / Force stop"));
        if (!system) actions.add("Uninstall…");
        AlertDialog options = new AlertDialog.Builder(this).setTitle(tvApplications.label(app)).setItems(actions.toArray(new String[0]), (dialog, which) -> {
            if (which == 0) {
                if (favorite) favoriteApps.remove(identity); else favoriteApps.add(identity);
                saveList("favorite-apps", favoriteApps); dirtyPages.add("Home"); dirtyPages.add("TV apps"); savePosition(); render(false);
            } else {
                try {
                    launchExternal(new Intent(which == 1 ? android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS : Intent.ACTION_UNINSTALL_PACKAGE, Uri.parse("package:" + identity)));
                } catch (Exception ignored) {
                    try { launchExternal(new Intent(android.provider.Settings.ACTION_APPLICATION_DETAILS_SETTINGS, Uri.parse("package:" + identity))); }
                    catch (Exception unavailable) { notice("Open TV Settings → Apps to manage this app."); }
                }
            }
        }).setNegativeButton("Close", null).create();
        options.setOnShowListener(dialog -> {
            if (options.getWindow() != null) options.getWindow().setBackgroundDrawable(TvTheme.surface(this, TvTheme.INK, false));
            options.getListView().setSelection(0); options.getListView().requestFocus();
        });
        options.show();
    }
    private void library(boolean refresh) {
        LinearLayout body = column();
        LinearLayout toolbar = row();
        EditText search = new EditText(this); search.setId(View.generateViewId()); search.setSingleLine(true); search.setTextColor(TvTheme.TEXT); search.setTextSize(16); search.setHintTextColor(TvTheme.SECONDARY); search.setHint("Find an app"); search.setContentDescription("Find an app"); search.setText(state.filter); search.setSelectAllOnFocus(true); search.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        LinearLayout.LayoutParams ip = new LinearLayout.LayoutParams(0, dp(42), 1); ip.leftMargin = dp(12); toolbar.addView(search, ip);
        Runnable find = () -> { hideKeyboard(search); state.filter = search.getText().toString().trim(); state.scroll.put(LIBRARY, 0); state.focused.remove(LIBRARY); render(false); };
        search.setOnEditorActionListener((v, action, event) -> { if (action == EditorInfo.IME_ACTION_SEARCH) { find.run(); return true; } return false; });
        TextView findButton = TvTheme.action(this, "Find", find); LinearLayout.LayoutParams fp = new LinearLayout.LayoutParams(dp(68), dp(38)); fp.leftMargin = dp(8); toolbar.addView(findButton, fp);
        TextView clear = TvTheme.action(this, "Clear", () -> { search.setText(""); find.run(); }); clear.setContentDescription("Clear search");
        LinearLayout.LayoutParams clearParams = new LinearLayout.LayoutParams(dp(72), dp(38)); clearParams.leftMargin = dp(8); toolbar.addView(clear, clearParams);
        body.addView(toolbar);
        List<JSONObject> matches = new ArrayList<>();
        String query = state.filter.toLowerCase(Locale.ROOT);
        for (JSONObject app : NavigationState.libraryApps(catalogue, value -> value.optString("scenario"), value -> value.optString("label"), favoriteExperiences)) {
            String identity = app.optString("scenario"), label = app.optString("label");
            if (!(label + " " + app.optString("description") + " " + identity).toLowerCase(Locale.ROOT).contains(query)) continue;
            matches.add(app);
        }
        String status;
        if (server.isEmpty()) status = discoveryStatus;
        else if (catalogueError != null) status = catalogueError + (catalogueLoaded ? " Showing saved apps." : "");
        else if (!catalogueLoaded) status = "Connecting to Portal…";
        else if (matches.isEmpty()) status = "No matches";
        else status = (server.startsWith("http://") ? "Home LAN · unencrypted fallback · " : "Secure Portal · ") + (staleCatalogue ? "Saved library · reconnect to check availability" : "Connected");
        librarySummary = text(status, 14, TvTheme.SECONDARY); librarySummary.setPadding(dp(3), dp(12), 0, dp(9)); body.addView(librarySummary);
        int restoredIndex = -1;
        for (int i = 0; i < matches.size(); i++) if (("experience:" + matches.get(i).optString("scenario")).equals(state.focused.get(LIBRARY))) restoredIndex = i;
        boolean showCatalogueSkeleton = !catalogueLoaded && catalogueError == null && matches.isEmpty();
        if (showCatalogueSkeleton) {
            List<View> placeholders = new ArrayList<>();
            for (int i = 0; i < 6; i++) placeholders.add(experienceSkeletonTile());
            grid(body, placeholders, 3, 108);
        } else grid(body, matches.size(), index -> experienceTile(matches.get(index)), 3, 108,
                new CatalogueWindow(matches.size(), restoredIndex), search);
        LinearLayout footer = row();
        TextView retry = TvTheme.action(this, server.isEmpty() ? "Find Portal" : "Refresh", () -> { beginDiscovery(); if (!server.isEmpty()) { cancelRequest(); catalogueError = null; refreshCatalogue(); } });
        footer.addView(retry, new LinearLayout.LayoutParams(-2, dp(36)));
        TextView connectionSettings = TvTheme.action(this, "Connection", () -> navigate("Settings"));
        LinearLayout.LayoutParams csp = new LinearLayout.LayoutParams(-2, dp(36)); csp.leftMargin = dp(10); footer.addView(connectionSettings, csp);
        if (catalogueError != null && !server.isEmpty()) {
            TextView login = TvTheme.action(this, "Open Portal", () -> openWeb(server, true)); LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(-2, dp(36)); lp.leftMargin = dp(12); footer.addView(login, lp);
        }
        body.addView(footer);
        pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
        if (!matches.isEmpty()) restoreFocus("experience:" + matches.get(0).optString("scenario")); else if (!retainTabFocus) retry.requestFocus();
    }
    private View experienceSkeletonTile() {
        FrameLayout tile = new FrameLayout(this);
        tile.setBackground(TvTheme.surface(this, 0xB817293C, false));
        tile.setFocusable(false); tile.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        View art = new View(this); art.setBackground(TvTheme.surface(this, 0x553E566D, false));
        FrameLayout.LayoutParams artParams = new FrameLayout.LayoutParams(dp(78), dp(48), Gravity.TOP | Gravity.LEFT);
        artParams.setMargins(dp(14), dp(14), 0, 0); tile.addView(art, artParams);
        View title = new View(this); title.setBackground(TvTheme.surface(this, 0x554E657A, false));
        FrameLayout.LayoutParams titleParams = new FrameLayout.LayoutParams(dp(130), dp(9), Gravity.BOTTOM | Gravity.LEFT);
        titleParams.setMargins(dp(14), 0, 0, dp(20)); tile.addView(title, titleParams);
        View subtitle = new View(this); subtitle.setBackground(TvTheme.surface(this, 0x333C536A, false));
        FrameLayout.LayoutParams subtitleParams = new FrameLayout.LayoutParams(dp(92), dp(6), Gravity.BOTTOM | Gravity.LEFT);
        subtitleParams.setMargins(dp(14), 0, 0, dp(8)); tile.addView(subtitle, subtitleParams);
        return tile;
    }

    private View appSkeletonTile() {
        FrameLayout tile = new FrameLayout(this); tile.setFocusable(false);
        int titleHeight = dp(24);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, 0xB817293C, false));
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = titleHeight; tile.addView(card, cardParams);
        View art = new View(this); art.setBackground(TvTheme.surface(this, 0x553E566D, false));
        FrameLayout.LayoutParams artParams = new FrameLayout.LayoutParams(-1, -1); artParams.setMargins(dp(8), dp(8), dp(8), dp(8)); card.addView(art, artParams);
        View label = new View(this); label.setBackground(TvTheme.surface(this, 0x554E657A, false));
        FrameLayout.LayoutParams labelParams = new FrameLayout.LayoutParams(dp(92), dp(8), Gravity.TOP | Gravity.LEFT);
        labelParams.setMargins(dp(4), dp(7), 0, 0); tile.addView(label, labelParams);
        return tile;
    }

    private View experienceTile(JSONObject app) {
        String identity = app.optString("scenario"), label = app.optString("label", identity);
        PageView owner = pages.get(LIBRARY); PortalClient connection = client;
        FrameLayout tile = new FrameLayout(this); tile.setClipChildren(false); tile.setClipToPadding(false);
        int titleHeight = dp(24);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, TvTheme.SURFACE, false)); card.setClipToOutline(true);
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = titleHeight; tile.addView(card, cardParams);
        TextView letter = text(label.isEmpty() ? "V" : label.substring(0, 1).toUpperCase(Locale.ROOT), 38, TvTheme.ACCENT);
        letter.setGravity(Gravity.CENTER); letter.setBackgroundColor(0xFF15293A); letter.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO); card.addView(letter, new FrameLayout.LayoutParams(-1, -1));
        ImageView image = new ImageView(this); image.setScaleType(ImageView.ScaleType.CENTER_CROP); image.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO); card.addView(image, new FrameLayout.LayoutParams(-1, -1));
        if ("web-console".equals(identity)) { image.setImageResource(R.drawable.aquila); letter.setVisibility(View.GONE); }
        String icon = app.optString("iconPath");
        if (!icon.isEmpty()) artwork.load(connection, icon, bitmap -> { if (!destroyed && pages.get(LIBRARY) == owner && client == connection) { image.setImageBitmap(bitmap); letter.setVisibility(View.GONE); } });
        View shade = new View(this); shade.setBackground(new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{0x68071322, 0x00071322, 0x9A071322}));
        card.addView(shade, new FrameLayout.LayoutParams(-1, -1));
        TextView subtitle = text(app.optString("description"), 14, TvTheme.SECONDARY); subtitle.setMaxLines(1); subtitle.setEllipsize(TextUtils.TruncateAt.END);
        subtitle.setShadowLayer(dp(3), 0, dp(1), 0xCC000000);
        FrameLayout.LayoutParams subtitleParams = new FrameLayout.LayoutParams(-1, dp(22), Gravity.BOTTOM | Gravity.LEFT);
        subtitleParams.setMargins(dp(14), 0, dp(40), dp(10)); card.addView(subtitle, subtitleParams);
        boolean running = !staleCatalogue && "running".equals(app.optString("runtimeState"));
        String availability = staleCatalogue ? "Saved · availability unknown" : running ? "" : "Not running";
        if (!availability.isEmpty()) subtitle.setText(availability);
        subtitle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        if (running) { View marker = new View(this); marker.setBackgroundColor(TvTheme.ACCENT); FrameLayout.LayoutParams markerParams = new FrameLayout.LayoutParams(dp(3), -1, Gravity.LEFT); card.addView(marker, markerParams); }
        if (favoriteExperiences.contains(identity)) {
            ImageView favorite = new ImageView(this); favorite.setImageResource(R.drawable.ic_favorite);
            favorite.setImageTintList(ColorStateList.valueOf(TvTheme.ACCENT)); favorite.setContentDescription("Favorite");
            favorite.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            FrameLayout.LayoutParams star = new FrameLayout.LayoutParams(dp(20), dp(20), Gravity.TOP | Gravity.RIGHT); star.setMargins(0, dp(8), dp(8), 0); card.addView(favorite, star);
        }
        TextView title = text(label, 18, TvTheme.TEXT); title.setTypeface(null, Typeface.BOLD); title.setMaxLines(1); title.setEllipsize(TextUtils.TruncateAt.END); title.setAlpha(0f);
        title.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        title.setShadowLayer(dp(3), 0, dp(1), 0xCC000000);
        FrameLayout.LayoutParams titleParams = new FrameLayout.LayoutParams(-1, titleHeight, Gravity.TOP); titleParams.leftMargin = dp(4); titleParams.rightMargin = dp(4); tile.addView(title, titleParams);
        String accessibleStatus = availability;
        if (android.os.Build.VERSION.SDK_INT >= 30 && !availability.isEmpty()) accessibleStatus = "";
        else if (availability.isEmpty()) accessibleStatus = app.optString("description");
        remember(tile, "experience:" + identity, (running ? "Open " : "") + label
                + (favoriteExperiences.contains(identity) ? ", favorite" : "")
                + (accessibleStatus.isEmpty() ? "" : ", " + accessibleStatus));
        tile.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        registerFocusHandler(tile, (view, focused) -> {
            TvTheme.focus(card, focused);
            title.animate().cancel(); title.setAlpha(focused ? 1f : 0f);
            if (focused) state.focused.put(LIBRARY, "experience:" + identity);
        });
        if (android.os.Build.VERSION.SDK_INT >= 30 && !availability.isEmpty()) tile.setStateDescription(availability);
        tile.setOnClickListener(v -> {
            if (!running && !staleCatalogue) { unavailableApp(identity, label); return; }
            savePosition(); openApplication(identity);
        });
        tile.setOnLongClickListener(v -> {
            experienceOptions(app); return true;
        });
        return tile;
    }
    private void experienceOptions(JSONObject app) {
        String identity = app.optString("scenario");
        boolean pinned = favoriteExperiences.contains(identity);
        String[] options = ApplicationActionPolicy.options(identity, pinned);
        new AlertDialog.Builder(this).setTitle(app.optString("label")).setItems(options, (dialog, which) -> {
            if (ApplicationActionPolicy.isFavoriteSelection(which)) {
                if (pinned) favoriteExperiences.remove(identity); else favoriteExperiences.add(identity);
                saveList("favorite-experiences", new ArrayList<>(favoriteExperiences)); render(false);
            } else {
                String action = ApplicationActionPolicy.actionForSelection(identity, which);
                if (action.isEmpty()) return;
                if (!ApplicationActionPolicy.requiresConfirmation(action)) requestAppAction(identity, action, false);
                else new AlertDialog.Builder(this).setTitle(("stop".equals(action) ? "Stop " : "Restart ") + app.optString("label", identity) + "?")
                        .setPositiveButton("Continue", (d, w) -> requestAppAction(identity, action, false)).setNegativeButton("Cancel", null).show();
            }
        }).setNegativeButton("Cancel", null).show();
    }
    private void unavailableApp(String identity, String label) {
        AlertDialog.Builder dialog = new AlertDialog.Builder(this).setTitle(label).setMessage("This app is not running.")
                .setNegativeButton("Cancel", null);
        if (!"portal".equals(identity)) dialog.setPositiveButton("Start app", (d, w) -> requestAppAction(identity, "start", true));
        dialog.show();
    }
    private void requestAppAction(String identity, String action, boolean openAfter) {
        PortalClient connection = client;
        if (!connection.secure()) { notice("Connect to Portal over trusted HTTPS to manage apps."); return; }
        if (!connection.signedIn()) { operatorSignIn(connection, () -> requestAppAction(identity, action, openAfter)); return; }
        notice("Requesting app " + action + "…");
        network.execute(() -> {
            try {
                JSONObject result = connection.lifecycle(identity, action);
                JSONObject app = result.getJSONObject("application");
                String runtime = app.optString("runtimeState");
                boolean confirmed = ApplicationActionPolicy.interpretLifecycleResponse(
                        action, runtime, result.optString("outcome")) == ApplicationActionPolicy.LifecycleResult.CONFIRMED;
                runOnUiThread(() -> {
                    if (destroyed || connection != client) return;
                    catalogueCheckedAt = 0; refreshCatalogue();
                    if (openAfter && confirmed && "start".equals(action)) { savePosition(); openApplication(identity); }
                    else notice(confirmed ? "App " + action + " completed." : "App status is not yet confirmed. Refresh before retrying.");
                });
            } catch (Exception error) {
                String reason = error.getMessage();
                runOnUiThread(() -> {
                    if (destroyed || connection != client) return;
                    catalogueCheckedAt = 0; refreshCatalogue();
                    if ("http_401".equals(reason)) notice("Your app management sign-in expired. Sign in again.");
                    else if ("http_403".equals(reason)) notice("This account cannot manage apps.");
                    else notice("App action could not be confirmed. Refresh its status before retrying.");
                });
            }
        });
    }
    private void operatorSignIn(PortalClient connection, Runnable complete) {
        LinearLayout inputs = column(); inputs.setPadding(dp(24), 0, dp(24), 0);
        EditText email = new EditText(this); email.setHint("Email"); email.setSingleLine(true); email.setInputType(android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_EMAIL_ADDRESS); inputs.addView(email);
        EditText password = new EditText(this); password.setHint("Password"); password.setSingleLine(true); password.setInputType(android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_PASSWORD); inputs.addView(password);
        new AlertDialog.Builder(this).setTitle("Sign in to manage apps").setView(inputs).setNegativeButton("Cancel", null)
                .setPositiveButton("Sign in", (d, w) -> authenticateOperator(connection, email.getText().toString().trim(), password.getText().toString(), null, null, complete)).show();
    }
    private void authenticateOperator(PortalClient connection, String email, String password, String challenge, String code, Runnable complete) {
        notice("Signing in…");
        network.execute(() -> {
            try {
                JSONObject result = connection.signIn(email, password, challenge, code);
                runOnUiThread(() -> {
                    if (destroyed || connection != client) return;
                    if (result.optBoolean("mfaRequired")) {
                        EditText mfa = new EditText(this); mfa.setHint("Authenticator code"); mfa.setInputType(android.text.InputType.TYPE_CLASS_NUMBER); mfa.setSingleLine(true);
                        new AlertDialog.Builder(this).setTitle("Enter your sign-in code").setView(mfa).setNegativeButton("Cancel", null)
                                .setPositiveButton("Continue", (d, w) -> authenticateOperator(connection, email, password, result.optString("mfaChallenge"), mfa.getText().toString(), complete)).show();
                    } else complete.run();
                });
            } catch (Exception ignored) { runOnUiThread(() -> { if (!destroyed && connection == client) notice("Sign-in failed. Check your account and connection."); }); }
        });
    }
    private void beginDiscovery() {
        if (discovering || destroyed) return;
        discovering = true; discoveryStatus = "Looking for Portal on your home network…";
        discovery.start((origins, status) -> {
            if (destroyed) return;
            discovering = false; discoveredOrigins.clear(); discoveredOrigins.addAll(origins); discoveryStatus = status;
            String paired = preferences.getString("home-server", server);
            List<String> matches = new ArrayList<>();
            for (String origin : origins) if (PortalOrigin.sameHost(paired, origin) || (server.startsWith("http://") && PortalOrigin.secureUpgrade(paired, origin))) matches.add(origin);
            if (matches.isEmpty() && preferences.getBoolean("allow-home-http", false) && server.startsWith("http://")) for (String origin : origins) if (PortalOrigin.sameLocalFallback(paired, origin)) matches.add(origin);
            if (browser == null && LIBRARY.equals(state.page) && matches.size() == 1 && !server.equals(matches.get(0))) {
                cancelRequest(); fetchCatalogue(new PortalClient(matches.get(0), preferences.getBoolean("allow-home-http", false)), true);
            }
            if (browser == null && "Settings".equals(state.page) && !(getCurrentFocus() instanceof EditText)) { savePosition(); render(false); }
            else if (browser == null && LIBRARY.equals(state.page) && server.isEmpty() && librarySummary != null) librarySummary.setText(discoveryStatus);
        });
    }
    private void selectPortal(String origin, boolean home) {
        if (!server.equals(origin)) {
            cancelRequest(); server = origin; client = new PortalClient(origin, preferences.getBoolean("allow-home-http", false));
            catalogue.clear(); catalogueLoaded = false; staleCatalogue = false; catalogueError = null;
            dirtyPages.add(LIBRARY); catalogueCheckedAt = 0;
            preferences.edit().putString("server", origin).apply(); loadCachedCatalogue();
        }
        if (home) preferences.edit().putString("home-server", origin).apply();
    }
    private void refreshCatalogue() { if (!catalogueRefreshing) fetchCatalogue(client, false); }
    private void fetchCatalogue(PortalClient connection, boolean adopt) {
        final int generation = ++requestVersion;
        catalogueRefreshing = true;
        pending = network.submit(() -> {
            try {
                JSONArray values = connection.rpc("ListApplications", new JSONObject()).optJSONArray("applications");
                if (values == null || values.length() > 512) throw new JSONException("invalid_catalogue");
                List<JSONObject> apps = new ArrayList<>(); for (int i = 0; i < values.length(); i++) apps.add(values.getJSONObject(i));
                apps.sort((a, b) -> a.optString("label").compareToIgnoreCase(b.optString("label")));
                String payload = values.toString();
                runOnUiThread(() -> {
                    if (destroyed || generation != requestVersion) return;
                    catalogueRefreshing = false; catalogueCheckedAt = android.os.SystemClock.elapsedRealtime();
                    if (adopt) selectPortal(connection.origin, true);
                    boolean changed = !catalogueLoaded || staleCatalogue || catalogueError != null || !payload.equals(cataloguePayload);
                    savePosition(); catalogue.clear(); catalogue.addAll(apps); catalogueLoaded = true; staleCatalogue = false; catalogueError = null;
                    cataloguePayload = payload;
                    preferences.edit().putString("catalogue-origin", connection.origin).putString("catalogue", payload).apply();
                    if (changed) {
                        dirtyPages.add(LIBRARY);
                        if (LIBRARY.equals(state.page) && browser == null) showPage(false);
                        else android.os.Looper.myQueue().addIdleHandler(() -> { if (!destroyed) prewarmPage(LIBRARY); return false; });
                    }
                });
            } catch (Exception error) {
                String message = failure(error);
                runOnUiThread(() -> { if (!destroyed && generation == requestVersion) { catalogueRefreshing = false; catalogueCheckedAt = android.os.SystemClock.elapsedRealtime(); if (adopt) { discoveryStatus = "The discovered connection could not be verified. Keeping your saved connection."; } else { catalogueError = message; staleCatalogue = catalogueLoaded; } dirtyPages.add(LIBRARY); if (LIBRARY.equals(state.page) && browser == null) showPage(false); } });
            }
        });
    }
    private void inputs() {
        LinearLayout body = column();
        List<View> cards = new ArrayList<>();
        android.media.tv.TvInputManager manager = (android.media.tv.TvInputManager) getSystemService(TV_INPUT_SERVICE);
        List<android.media.tv.TvInputInfo> sources = manager == null ? new ArrayList<>() : new ArrayList<>(manager.getTvInputList());
        sources.sort(Comparator.comparingInt(android.media.tv.TvInputInfo::getType).reversed().thenComparing(input -> input.loadLabel(this).toString(), String.CASE_INSENSITIVE_ORDER));
        for (android.media.tv.TvInputInfo input : sources) {
            if (!input.isPassthroughInput() || input.isHidden(this)) continue;
            String label = input.loadLabel(this).toString();
            int inputState = manager.getInputState(input.getId());
            boolean connected = inputState == android.media.tv.TvInputManager.INPUT_STATE_CONNECTED;
            String connection = connected ? "Connected" : inputState == android.media.tv.TvInputManager.INPUT_STATE_CONNECTED_STANDBY ? "Standby" : "Disconnected";
            LinearLayout card = column(); card.setGravity(Gravity.CENTER); card.setPadding(dp(18), dp(14), dp(18), dp(14)); card.setDescendantFocusability(ViewGroup.FOCUS_BLOCK_DESCENDANTS);
            ImageView icon = new ImageView(this); icon.setImageResource(input.getType() == android.media.tv.TvInputInfo.TYPE_HDMI ? R.drawable.ic_hdmi : R.drawable.ic_input);
            icon.setImageTintList(ColorStateList.valueOf(connected ? TvTheme.ACCENT : TvTheme.SECONDARY));
            card.addView(icon, new LinearLayout.LayoutParams(dp(44), dp(44)));
            TextView name = text(label, 20, TvTheme.TEXT); name.setGravity(Gravity.CENTER); name.setSingleLine(true); name.setEllipsize(TextUtils.TruncateAt.END);
            LinearLayout.LayoutParams np = new LinearLayout.LayoutParams(-1, -2); np.topMargin = dp(12); card.addView(name, np);
            TextView status = text(connection, 14, TvTheme.SECONDARY); status.setPadding(0, dp(6), 0, 0); card.addView(status);
            remember(card, "input:" + input.getId(), label + ", " + connection.toLowerCase(Locale.ROOT));
            card.setOnClickListener(v -> { try { launchExternal(new Intent(Intent.ACTION_VIEW, android.media.tv.TvContract.buildChannelUriForPassthroughInput(input.getId()))); } catch (Exception ignored) { notice("Use the Input button on your TV remote."); } });
            cards.add(card);
        }
        if (cards.isEmpty()) body.addView(text("Your remote’s Input button remains available.", 18, TvTheme.SECONDARY));
        grid(body, cards, 4, 150); pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
        for (int i = 0; i < Math.min(4, cards.size()); i++) cards.get(i).setNextFocusUpId(tabs.get("Inputs").getId());
        restoreFocus(null);
    }
    private void settings(String proposed) {
        if (proposed != null) { connectionDraft = proposed; settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); }
        LinearLayout layout = row(); layout.setGravity(Gravity.TOP);
        LinearLayout sidebar = column(); sidebar.setPadding(dp(4), dp(6), dp(20), 0);
        TextView title = text("Settings", 23, TvTheme.TEXT); title.setPadding(dp(12), 0, 0, dp(24)); sidebar.addView(title);
        settingsPane = new FrameLayout(this); settingsCategories.clear();
        for (String section : BuildConfig.HOME_ENABLED ? new String[]{"Home", "Portal", "Preferences"} : new String[]{"Portal", "Preferences"}) {
            TextView category = TvTheme.action(this, section, () -> showSettingsSection(section));
            category.setGravity(Gravity.LEFT | Gravity.CENTER_VERTICAL);
            remember(category, "settings-category:" + section, section);
            category.setOnFocusChangeListener((view, focused) -> {
                TvTheme.focus(view, focused);
                if (focused) { state.focused.put("Settings", "settings-category:" + section); if (!section.equals(settingsSection)) showSettingsSection(section); }
            });
            LinearLayout.LayoutParams cp = new LinearLayout.LayoutParams(-1, dp(46)); cp.bottomMargin = dp(10); sidebar.addView(category, cp);
            settingsCategories.put(section, category);
        }
        sidebar.addView(new View(this), new LinearLayout.LayoutParams(1, 0, 1));
        TextView version = text("Vrooli TV  " + BuildConfig.VERSION_NAME, 13, TvTheme.SECONDARY); version.setPadding(dp(12), 0, 0, dp(8)); sidebar.addView(version);
        layout.addView(sidebar, new LinearLayout.LayoutParams(dp(180), -1));
        LinearLayout.LayoutParams pp = new LinearLayout.LayoutParams(0, -1, 1); pp.leftMargin = dp(26); layout.addView(settingsPane, pp);
        pageHost.addView(layout, new FrameLayout.LayoutParams(-1, -1));
        showSettingsSection(settingsSection);
        restoreFocus("settings-category:" + settingsSection);
    }
    private void showSettingsSection(String section) {
        settingsSection = section; targets.entrySet().removeIf(entry -> entry.getKey().startsWith("settings-control:"));
        for (Map.Entry<String, TextView> entry : settingsCategories.entrySet()) {
            boolean selected = entry.getKey().equals(section); entry.getValue().setSelected(selected);
            entry.getValue().setTextColor(selected ? TvTheme.ACCENT : TvTheme.TEXT);
        }
        settingsPane.removeAllViews(); LinearLayout body = column(); body.setPadding(dp(4), dp(6), dp(6), dp(6));
        if ("Home".equals(section)) {
            boolean active = homeIntegration.selected() || homeIntegration.overrideRequested() && homeIntegration.overrideConnected();
            String status = active ? "Home active" : homeIntegration.overrideRequested() ? homeIntegration.overrideAllowed() ? "Home override disconnected" : "Permission needed" : "Home override paused";
            settingsStatus(body, status, active ? TvTheme.ACCENT : TvTheme.SECONDARY);
            String pauseReason = preferences.getString("home-override-pause", "");
            String recovery = active ? "" : HomeOverrideRecoveryPolicy.message(pauseReason);
            if (!recovery.isEmpty()) settingsStatus(body, recovery, TvTheme.SECONDARY);
            if (homeIntegration.overrideRequested() && homeIntegration.overrideAllowed() && !homeIntegration.overrideConnected()) {
                settingsStatus(body, "Android has not connected the Home service. Open Accessibility to reconnect it.", TvTheme.SECONDARY);
            }
            if (homeIntegration.previousAvailable()) {
                boolean pause = homeIntegration.overrideRequested() && homeIntegration.overrideConnected();
                settingsAction(body, "override", pause ? "Pause override" : homeIntegration.overrideRequested() ? "Reconnect override" : "Enable override", pause ? "Open Google TV" : "Vrooli Home", () -> {
                    try { if (pause) homeIntegration.openPrevious(); else homeIntegration.enableOverride(); }
                    catch (Exception ignored) { notice("Open Android Home or accessibility settings."); }
                });
                if (homeIntegration.overrideRequested() && !pause) settingsAction(body, "pause-disconnected", "Pause override", "Open Google TV", () -> {
                    try { homeIntegration.openPrevious(); }
                    catch (Exception ignored) { notice("Open Android Home settings."); }
                });
            }
            settingsAction(body, "default-home", "Default Home app", "Android settings", () -> { try { homeIntegration.chooseHome(); } catch (Exception ignored) { notice("Open Android default app settings."); } });
            settingsAction(body, "accessibility", "Accessibility", "Android service settings", () -> { try { homeIntegration.openAccessibilitySettings(); } catch (Exception ignored) { notice("Open Android accessibility settings."); } });
        } else if ("Portal".equals(section)) {
            String status = server.isEmpty() ? "Not configured" : catalogueError != null ? "Unavailable" : catalogueLoaded && !staleCatalogue ? "Connected" : "Not connected";
            settingsStatus(body, status, "Connected".equals(status) ? TvTheme.ACCENT : TvTheme.SECONDARY);
            settingsStatus(body, ApplicationActionPolicy.managementGuidance(!server.isEmpty(), client.secure(), client.signedIn()), TvTheme.SECONDARY);
            settingsAction(body, "address", "Portal address", server.isEmpty() ? "Not set" : server, this::editPortalAddress);
            if (client.signedIn()) settingsAction(body, "operator-signout", "Sign out of app management", "This TV", () -> { client.signOut(); render(false); });
            settingsAction(body, "discovery", "Find Portal", discovering ? "Searching…" : discoveredOrigins.isEmpty() ? "Home network" : discoveredOrigins.size() + " found", () -> { beginDiscovery(); savePosition(); render(false); });
            if (!discoveredOrigins.isEmpty()) settingsAction(body, "found", "Available Portals", Integer.toString(discoveredOrigins.size()), this::chooseDiscoveredPortal);
            LinearLayout fallback = row(); fallback.setPadding(dp(18), dp(12), dp(18), dp(12));
            LinearLayout labels = column(); labels.addView(text("Home LAN fallback", 17, TvTheme.TEXT)); TextView detail = text("Unencrypted HTTP", 13, TvTheme.SECONDARY); detail.setPadding(0, dp(5), 0, 0); labels.addView(detail);
            fallback.addView(labels, new LinearLayout.LayoutParams(0, -2, 1));
            Switch toggle = new Switch(this); toggle.setChecked(preferences.getBoolean("allow-home-http", false)); toggle.setFocusable(false); toggle.setClickable(false); toggle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO); fallback.addView(toggle);
            remember(fallback, "settings-control:fallback", "Home LAN fallback, " + (toggle.isChecked() ? "on" : "off"));
            fallback.setOnClickListener(view -> { setHomeFallback(!toggle.isChecked()); render(false); });
            settingsRow(body, fallback);
        } else {
            String season = preferences.getString("wallpaper-season", "auto");
            String[] choices = new String[]{"auto", "spring", "summer", "autumn", "winter"};
            String[] labels = new String[]{"Automatic · " + automaticSeason(), "Spring", "Summer", "Autumn", "Winter"};
            int selected = 0; for (int i = 0; i < choices.length; i++) if (choices[i].equals(season)) selected = i;
            final int selectedIndex = selected;
            settingsAction(body, "wallpaper-season", "Seasonal wallpaper", labels[selected], () -> {
                int next = (selectedIndex + 1) % choices.length;
                preferences.edit().putString("wallpaper-season", choices[next]).apply();
                applyAmbientScene((ImageView) root.getChildAt(0));
                render(false);
            });
            boolean iconEnabled = preferences.getBoolean("weather-icon-enabled", true);
            settingsAction(body, "weather-icon", "Home weather icon", iconEnabled ? "Shown · focus it to open weather settings" : "Hidden", () -> {
                preferences.edit().putBoolean("weather-icon-enabled", !iconEnabled).apply();
                if (weatherButton != null) {
                    boolean visible = "Home".equals(state.page) && !iconEnabled;
                    weatherButton.setVisibility(visible ? View.VISIBLE : View.GONE); weatherButton.setFocusable(visible);
                }
                render(false);
            });
            String iconStyle = preferences.getString("weather-icon-style", "condition");
            settingsAction(body, "weather-icon-style", "Weather icon style",
                    "cloud".equals(iconStyle) ? "Simple cloud" : "sun".equals(iconStyle) ? "Fixed sun" : "Current conditions", () -> {
                        String next = "condition".equals(iconStyle) ? "cloud" : "cloud".equals(iconStyle) ? "sun" : "condition";
                        preferences.edit().putString("weather-icon-style", next).apply();
                        if (weatherButton != null) weatherButton.setImageResource(weatherIconResource(preferences.getString("weather-condition", "")));
                        render(false);
                    });
            String mode = weatherMode();
            String deviceLocationStatus = "device".equals(mode)
                    ? hasCoarseLocationPermission() ? "On · approximate location · tap to turn off" : "Permission off · tap to turn off or choose a city"
                    : hasCoarseLocationPermission() ? "Off · tap to enable" : "Off · tap to request approximate location";
            settingsAction(body, "weather-device-location", "Use device location", deviceLocationStatus, this::enableWeatherLocation);
            String query = preferences.getString("weather-query", "");
            settingsAction(body, "weather-location", "City or postal code", query.isEmpty() ? "Not set" : query, this::editWeatherLocation);
            String weatherLocation = preferences.getString("weather-place", "");
            String condition = preferences.getString("weather-condition", "");
            String weatherSummary = weatherLocation.isEmpty() ? "Weather off" : "Saved scene: " + conditionLabel(condition) + " · " + weatherLocation;
            if ("device".equals(mode) && !hasCoarseLocationPermission()) weatherSummary = "Location permission off · showing the saved scene";
            if (weatherRefreshing) weatherSummary = "Updating in background… · showing saved scene";
            else if (preferences.contains("weather-error")) weatherSummary = preferences.getString("weather-error", "Weather update unavailable") + (weatherLocation.isEmpty() ? "" : " · saved for " + weatherLocation);
            settingsStatus(body, weatherSummary, condition.isEmpty() ? TvTheme.SECONDARY : TvTheme.ACCENT);
            if (!weatherLocation.isEmpty()) settingsAction(body, "weather-refresh", "Refresh weather now", "Automatic refresh every 30 minutes", () -> { refreshWeather(true); render(false); });
            settingsAction(body, "weather-off", "Turn off weather scene", null, () -> {
                cancelWeatherRequest(); preferences.edit().putString("weather-location-mode", "none").remove("weather-query").apply();
                clearWeatherScene(); render(false);
            });
            settingsAction(body, "weather-attribution", "Weather data by Open-Meteo.com", "CC BY 4.0 · condition scene treatment", () -> {
                try { launchExternal(new Intent(Intent.ACTION_VIEW, Uri.parse("https://open-meteo.com/en/license"))); }
                catch (RuntimeException ignored) { notice("Open-Meteo provides the weather data under CC BY 4.0."); }
            });
            settingsAction(body, "geocoding-attribution", "Place names by GeoNames.org", "Open-Meteo geocoding", () -> {
                try { launchExternal(new Intent(Intent.ACTION_VIEW, Uri.parse("https://www.geonames.org/"))); }
                catch (RuntimeException ignored) { notice("Place names are provided by GeoNames.org."); }
            });
            settingsAction(body, "clear-recents", "Recent apps", recentApps.size() + " saved", () -> new AlertDialog.Builder(this).setTitle("Clear recent apps?").setPositiveButton("Clear", (dialog, which) -> { recentApps.clear(); saveList("recent-apps", recentApps); dirtyPages.add("Home"); render(false); }).setNegativeButton("Cancel", null).show());
        }
        ScrollView scroll = new ScrollView(this); scroll.setFillViewport(false); scroll.setClipToPadding(true); scroll.setVerticalScrollBarEnabled(false); scroll.addView(body); currentScroll = scroll;
        settingsPane.addView(scroll, new FrameLayout.LayoutParams(-1, -1));
        View category = settingsCategories.get(section), first = null;
        for (Map.Entry<String, View> entry : targets.entrySet()) if (entry.getKey().startsWith("settings-control:")) { entry.getValue().setNextFocusLeftId(category.getId()); if (first == null) first = entry.getValue(); }
        if (first != null) category.setNextFocusRightId(first.getId());
        for (TextView item : settingsCategories.values()) item.setNextFocusLeftId(item.getId());
        settingsCategories.values().iterator().next().setNextFocusUpId(tabs.get("Settings").getId());
    }
    private void settingsStatus(LinearLayout body, String value, int color) {
        TextView status = text(value, 20, color); status.setPadding(dp(14), dp(3), 0, dp(20)); body.addView(status);
    }
    private String conditionLabel(String condition) {
        switch (condition) {
            case "clear": return "clear";
            case "cloudy": return "cloudy";
            case "fog": return "foggy";
            case "rain": return "rain";
            case "snow": return "snow";
            case "storm": return "stormy";
            default: return "weather unavailable";
        }
    }
    private void editWeatherLocation() {
        EditText input = new EditText(this); input.setSingleLine(true); input.setHint("City or postal code");
        input.setFilters(new android.text.InputFilter[]{new android.text.InputFilter.LengthFilter(80)});
        input.setText(preferences.getString("weather-query", "")); input.setSelectAllOnFocus(true);
        AlertDialog dialog = new AlertDialog.Builder(this).setTitle("Weather city or postal code")
                .setMessage("The entered place is saved on this TV and sent to Open-Meteo to find local conditions. If several places match, add a state, region, or country. Device location permission is separate.")
                .setView(input).setNegativeButton("Cancel", null).setPositiveButton("Save", null).create();
        dialog.setOnShowListener(ignored -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(view -> {
                    String value = input.getText().toString().trim();
                    if (!value.isEmpty()) {
                        try { value = WeatherPolicy.normalizePlaceQuery(value); }
                        catch (IllegalArgumentException invalid) { notice("Enter at least 2 characters for a city or postal code."); input.requestFocus(); return; }
                    }
                    dialog.dismiss(); saveWeatherLocation(value);
                }));
        dialog.show();
    }
    private void saveWeatherLocation(String value) {
        cancelWeatherRequest();
        if (value.isEmpty()) {
            String nextMode = "device".equals(weatherMode()) ? "device" : "none";
            preferences.edit().remove("weather-query").putString("weather-location-mode", nextMode)
                    .remove("weather-attempted-at-ms").remove("weather-error").apply();
            if ("device".equals(nextMode)) refreshWeather(true); else clearWeatherScene();
            render(false); return;
        }
        preferences.edit().putString("weather-query", value).putString("weather-location-mode", "city")
                .remove("weather-attempted-at-ms").remove("weather-error").apply();
        refreshWeather(true); render(false);
    }
    private void settingsRow(LinearLayout body, View view) {
        LinearLayout.LayoutParams rp = new LinearLayout.LayoutParams(-1, dp(62)); rp.bottomMargin = dp(12); body.addView(view, rp);
    }
    private void settingsAction(LinearLayout body, String identity, String label, String value, Runnable action) {
        LinearLayout item = row(); item.setPadding(dp(18), dp(10), dp(18), dp(10)); item.setDescendantFocusability(ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        LinearLayout labels = column(); labels.addView(text(label, 17, TvTheme.TEXT));
        if (value != null && !value.isEmpty()) { TextView detail = text(value, 13, TvTheme.SECONDARY); detail.setSingleLine(true); detail.setEllipsize(TextUtils.TruncateAt.END); detail.setPadding(0, dp(5), 0, 0); labels.addView(detail); }
        item.addView(labels, new LinearLayout.LayoutParams(0, -2, 1)); TextView arrow = text("›", 25, TvTheme.SECONDARY); item.addView(arrow);
        remember(item, "settings-control:" + identity, label + (value == null ? "" : ", " + value)); item.setOnClickListener(view -> action.run()); settingsRow(body, item);
    }
    private void setHomeFallback(boolean allowed) {
        preferences.edit().putBoolean("allow-home-http", allowed).apply();
        if (!allowed && server.startsWith("http://")) { cancelRequest(); server = ""; preferences.edit().remove("server").apply(); catalogue.clear(); catalogueLoaded = false; staleCatalogue = false; catalogueError = null; }
        dirtyPages.add(LIBRARY);
        client = new PortalClient(server, allowed);
    }
    private void chooseDiscoveredPortal() {
        List<String> origins = new ArrayList<>();
        for (String origin : discoveredOrigins) if (!origin.startsWith("http://") || preferences.getBoolean("allow-home-http", false)) origins.add(origin);
        if (origins.isEmpty()) { notice("These Portals require the home LAN fallback."); return; }
        new AlertDialog.Builder(this).setTitle("Home Portals").setItems(origins.toArray(new String[0]), (dialog, which) -> { selectPortal(origins.get(which), true); navigate(LIBRARY); }).setNegativeButton("Cancel", null).show();
    }
    private void editPortalAddress() {
        EditText address = new EditText(this); address.setSingleLine(true); address.setTextColor(TvTheme.TEXT); address.setTextSize(18); address.setHintTextColor(TvTheme.SECONDARY); address.setHint("https://portal.example.com"); address.setText(connectionDraft == null ? server : connectionDraft); address.setSelectAllOnFocus(true);
        address.setInputType(android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_VARIATION_URI); address.setContentDescription("Portal address");
        address.addTextChangedListener(new android.text.TextWatcher() { public void beforeTextChanged(CharSequence value, int start, int count, int after) {} public void onTextChanged(CharSequence value, int start, int before, int count) { connectionDraft = value.toString(); } public void afterTextChanged(android.text.Editable value) {} });
        LinearLayout form = column(); form.setPadding(dp(24), dp(8), dp(24), dp(4)); form.addView(address, new LinearLayout.LayoutParams(-1, dp(56)));
        AlertDialog dialog = new AlertDialog.Builder(this).setTitle("Portal address").setView(form).setPositiveButton("Connect", null).setNegativeButton("Cancel", (d, which) -> hideKeyboard(address)).create();
        dialog.setOnShowListener(ignored -> { dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(view -> {
            try {
                String origin = PortalClient.validateOrigin(address.getText().toString(), BuildConfig.DEBUG, preferences.getBoolean("allow-home-http", false));
                hideKeyboard(address); connectionDraft = null; dialog.dismiss(); selectPortal(origin, false); navigate(LIBRARY);
            } catch (Exception invalid) { address.setError("Use HTTPS, or enable the private home LAN fallback."); }
        }); address.requestFocus(); });
        dialog.show();
    }
    @Override protected void onNewIntent(Intent intent) { super.onNewIntent(intent); setIntent(intent); handleConnection(intent); }
    private void handleConnection(Intent intent) {
        if (BuildConfig.HOME_ENABLED && intent != null && HomeOverrideService.SETTINGS_ACTION.equals(intent.getAction())) {
            cancelRequest(); closeWeb(false); settingsSection = "Home";
            String focus = homeIntegration.overrideRequested() ? "settings-control:override" : "settings-control:default-home";
            state.focused.put("Settings", focus); navigate("Settings"); return;
        }
        if (isHomeIntent(intent)) {
            savePosition(); cancelRequest(); closeWeb(false); state.systemHome(); showPage(false); refreshTvApps(); HomeOverrideService.homeArrived(); return;
        }
        Uri uri = intent == null ? null : intent.getData();
        if (uri != null && "vrooli-portal".equals(uri.getScheme()) && "connect".equals(uri.getHost())) {
            closeWeb(false); savePosition(); cancelRequest(); connectionDraft = uri.getQueryParameter("server"); settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); navigate("Settings");
        }
    }
    private boolean isHomeIntent(Intent intent) {
        return BuildConfig.HOME_ENABLED && intent != null && Intent.ACTION_MAIN.equals(intent.getAction()) &&
            (intent.hasCategory(Intent.CATEGORY_HOME) || (intent.getComponent() != null && "com.vrooli.portal.tv.HomeActivity".equals(intent.getComponent().getClassName())));
    }
    private void openApplication(String identity) {
        cancelRequest();
        state.appOpened();
        final int generation = ++requestVersion; final PortalClient connection = client;
        showLoading("Opening app…", () -> { cancelRequest(); closeWeb(false); });
        pending = network.submit(() -> {
            try {
                JSONObject request = new JSONObject(); request.put("scenario", identity); request.put("useGateway", true);
                String address = new URI(connection.origin + "/").resolve(connection.rpc("ResolveApplication", request).getString("url")).toString();
                runOnUiThread(() -> { if (!destroyed && generation == requestVersion) openWeb(address, false); });
            } catch (Exception error) {
                String message = failure(error);
                boolean unavailable = "http_412".equals(error.getMessage());
                runOnUiThread(() -> {
                    if (destroyed || generation != requestVersion) return;
                    if (unavailable) { closeWeb(false); unavailableApp(identity, identity.replace('-', ' ')); }
                    else showLoading(message, () -> { cancelRequest(); closeWeb(false); });
                });
            }
        });
    }
    private boolean safePage(String address) {
        try {
            URI uri = new URI(address); if (uri.getHost() == null || uri.getRawUserInfo() != null) return false;
            if ("https".equals(uri.getScheme())) return true;
            return "http".equals(uri.getScheme()) && preferences.getBoolean("allow-home-http", false) && server.startsWith("http://") && PortalOrigin.privateIPv4(uri.getHost()) && Objects.equals(new URI(server).getAuthority(), uri.getAuthority());
        } catch (Exception ignored) { return false; }
    }
    private void showLoading(String message, Runnable cancel) {
        if (browser == null) {
            browser = new FrameLayout(this); browser.setBackgroundColor(TvTheme.INK);
            openingPanel = column(); openingPanel.setGravity(Gravity.CENTER); openingPanel.setBackgroundColor(TvTheme.INK);
            openingCaption = text(message, 22, TvTheme.TEXT); openingCaption.setGravity(Gravity.CENTER); openingPanel.addView(openingCaption);
            openingCancel = TvTheme.action(this, "Return to library", cancel); LinearLayout.LayoutParams bp = new LinearLayout.LayoutParams(dp(220), dp(46)); bp.topMargin = dp(24); openingPanel.addView(openingCancel, bp);
            browser.addView(openingPanel, new FrameLayout.LayoutParams(-1, -1)); root.addView(browser, new FrameLayout.LayoutParams(-1, -1));
        }
        openingCaption.setText(message); openingCancel.setOnClickListener(view -> cancel.run()); openingPanel.setVisibility(View.VISIBLE);
        shell.setVisibility(View.GONE); openingCancel.requestFocus(); UiTimings.surface(state.page, true, true);
    }
    @SuppressWarnings("SetJavaScriptEnabled") private void openWeb(String address, boolean signIn) {
        if (!safePage(address)) { showLoading("This address cannot be opened safely.", () -> closeWeb(false)); return; }
        destroyWeb(); webIsSignIn = signIn;
        showLoading("Opening app…", () -> { cancelRequest(); closeWeb(true); });
        web = new WebView(this);
        if ((getApplicationInfo().flags & android.content.pm.ApplicationInfo.FLAG_DEBUGGABLE) != 0) WebView.setWebContentsDebuggingEnabled(true);
        WebSettings settings = web.getSettings(); settings.setJavaScriptEnabled(true); settings.setDomStorageEnabled(true); settings.setAllowFileAccess(false); settings.setAllowContentAccess(false); settings.setMixedContentMode(WebSettings.MIXED_CONTENT_NEVER_ALLOW);
        browser.addView(web, 0, new FrameLayout.LayoutParams(-1, -1));
        web.setWebViewClient(new WebViewClient() {
            private boolean failed;
            @Override public WebResourceResponse shouldInterceptRequest(WebView view, WebResourceRequest request) {
                Uri destination = request.getUrl();
                if ("http".equals(destination.getScheme()) && !safePage(destination.toString())) return new WebResourceResponse("text/plain", "utf-8", 403, "Blocked", Collections.emptyMap(), new java.io.ByteArrayInputStream(new byte[0]));
                return null;
            }
            @Override public void onPageCommitVisible(WebView view, String url) { if (!failed && view == web && browser != null) { openingPanel.setVisibility(View.GONE); view.requestFocus(); UiTimings.surface(state.page, true, false); } }
            @Override public boolean shouldOverrideUrlLoading(WebView view, WebResourceRequest request) { return !safePage(request.getUrl().toString()); }
            @Override public void onReceivedError(WebView view, WebResourceRequest request, WebResourceError error) {
                if (request.isForMainFrame() && view == web) { failed = true; showLoading("This app is unavailable. Return to your library to try again.", () -> { cancelRequest(); closeWeb(false); }); android.util.Log.w("PortalTV", "Web page error: " + error.getErrorCode()); }
            }
            @Override public void onReceivedHttpError(WebView view, WebResourceRequest request, WebResourceResponse response) {
                if (request.isForMainFrame() && view == web && response.getStatusCode() >= 400) { failed = true; showLoading("This app could not be opened. Your library is still available.", () -> { cancelRequest(); closeWeb(false); }); }
            }
            @Override public boolean onRenderProcessGone(WebView view, RenderProcessGoneDetail detail) { closeWeb(false); notice("The app closed. Your library is still available."); return true; }
        });
        web.setWebChromeClient(new WebChromeClient());
        web.loadUrl(address);
    }
    private void closeWeb(boolean retrySignIn) {
        if (browser == null) return;
        boolean retry = retrySignIn && webIsSignIn;
        if (web != null && !server.isEmpty()) client.setCookie(CookieManager.getInstance().getCookie(server));
        state.appReturned();
        destroyWeb(); root.removeView(browser); browser = null; openingPanel = null; openingCaption = null; openingCancel = null; shell.setVisibility(View.VISIBLE); webIsSignIn = false;
        restoreFocus(LIBRARY.equals(state.page) ? "experience:web-console" : "library");
        UiTimings.surface(state.page, false, false);
        if (retry && LIBRARY.equals(state.page)) { catalogueError = null; refreshCatalogue(); }
    }
    private void destroyWeb() { if (web != null) { WebView previous = web; web = null; previous.stopLoading(); if (previous.getParent() instanceof ViewGroup) ((ViewGroup) previous.getParent()).removeView(previous); previous.destroy(); } }
    private void cancelRequest() { ++requestVersion; catalogueRefreshing = false; if (pending != null) pending.cancel(true); pending = null; if (client != null) client.cancel(); }
    private String failure(Exception error) {
        String code = "request_failed", message = "Portal is unavailable. Your TV apps still work.";
        if (error instanceof java.net.SocketTimeoutException) { code = "timeout"; message = "Portal did not respond. Try again when it is available."; }
        else if (error instanceof java.net.UnknownHostException) { code = "unknown_host"; message = "The Portal address could not be found."; }
        else if (error instanceof javax.net.ssl.SSLException) { code = "tls_failed"; message = "Portal’s secure connection could not be verified."; }
        else if (error instanceof JSONException) { code = "invalid_response"; message = "Portal returned an unexpected response."; }
        else if (error.getMessage() != null && error.getMessage().matches("http_[1-5][0-9]{2}")) {
            code = error.getMessage(); message = code.matches("http_(30[12378]|401|403)") ? "Sign in to Portal to open your library." : "Portal is unavailable. Try again later.";
        }
        android.util.Log.w("PortalTV", "Library request: " + code + " (" + error.getClass().getSimpleName() + ")");
        return message;
    }
    private List<String> readList(String key, List<String> fallback) {
        if (!preferences.contains(key)) return new ArrayList<>(fallback);
        List<String> values = new ArrayList<>();
        try { JSONArray json = new JSONArray(preferences.getString(key, "[]")); for (int i = 0; i < Math.min(json.length(), 512); i++) { String value = json.getString(i); if (!values.contains(value)) values.add(value); } } catch (JSONException ignored) { return new ArrayList<>(fallback); }
        return values;
    }
    private void saveList(String key, List<String> values) { preferences.edit().putString(key, new JSONArray(values).toString()).apply(); }
    private void loadCachedCatalogue() {
        if (!server.equals(preferences.getString("catalogue-origin", ""))) return;
        try { cataloguePayload = preferences.getString("catalogue", "[]"); JSONArray values = new JSONArray(cataloguePayload); if (values.length() > 512) return; for (int i = 0; i < values.length(); i++) catalogue.add(values.getJSONObject(i)); catalogueLoaded = !catalogue.isEmpty(); staleCatalogue = catalogueLoaded; } catch (JSONException ignored) { catalogue.clear(); }
    }
    private void notice(String message) { Toast.makeText(this, message, Toast.LENGTH_LONG).show(); }
    private void hideKeyboard(View input) {
        android.view.inputmethod.InputMethodManager manager = (android.view.inputmethod.InputMethodManager) getSystemService(INPUT_METHOD_SERVICE);
        if (manager != null) manager.hideSoftInputFromWindow(input.getWindowToken(), 0);
    }
    @Override public void onBackPressed() {
        if (browser != null) { if (web != null && web.canGoBack()) web.goBack(); else { cancelRequest(); closeWeb(true); } }
        else if (!"Home".equals(state.page)) { String destination = state.back(); savePosition(); cancelRequest(); state.page = destination; render(false); }
        else if (state.exitsOnBack(BuildConfig.HOME_ENABLED)) super.onBackPressed();
    }
    @Override protected void onSaveInstanceState(Bundle out) {
        out.putString("appReturn", state.appReturn);
        savePosition(); out.putString("page", state.page); out.putString("libraryReturn", state.libraryReturn); out.putString("settingsReturn", state.settingsReturn); out.putString("settingsSection", settingsSection); out.putString("connectionDraft", connectionDraft); out.putString("filter", state.filter);
        Bundle focus = new Bundle(); for (Map.Entry<String, String> entry : state.focused.entrySet()) focus.putString(entry.getKey(), entry.getValue()); out.putBundle("focused", focus);
        Bundle scroll = new Bundle(); for (Map.Entry<String, Integer> entry : state.scroll.entrySet()) scroll.putInt(entry.getKey(), entry.getValue()); out.putBundle("scroll", scroll);
        super.onSaveInstanceState(out);
    }
    @Override protected void onPause() {
        if (preferences != null) preferences.edit().putBoolean("launcher.foreground", false)
                .putLong("launcher.last_paused_at_ms", System.currentTimeMillis()).apply();
        if (timeReceiverRegistered) { unregisterReceiver(timeChanged); timeReceiverRegistered = false; }
        savePosition(); if (web != null) web.onPause(); super.onPause();
    }
    @Override protected void onResume() {
        super.onResume();
        if (preferences != null) preferences.edit().putBoolean("launcher.foreground", true)
                .putLong("launcher.last_resumed_at_ms", System.currentTimeMillis()).apply();
        refreshTimeWash(); refreshWeather(false);
        if (!timeReceiverRegistered) {
            IntentFilter filter = new IntentFilter(Intent.ACTION_TIME_TICK);
            filter.addAction(Intent.ACTION_TIME_CHANGED); filter.addAction(Intent.ACTION_TIMEZONE_CHANGED);
            if (android.os.Build.VERSION.SDK_INT >= 33) registerReceiver(timeChanged, filter, android.content.Context.RECEIVER_NOT_EXPORTED);
            else registerReceiver(timeChanged, filter);
            timeReceiverRegistered = true;
        }
        if (web != null) web.onResume();
        else if (browser == null && content != null) {
            boolean returning = state.appReturn != null; String before = state.page; state.appReturned();
            if (returning || !before.equals(state.page)) showPage(false);
            // Package availability and banners may change while an app owns the
            // screen. Re-read only local native pages; never trigger Portal here.
            refreshTvApps();
            if ("Settings".equals(state.page)) render(false);
            else if (!(getCurrentFocus() instanceof NavigationTab)) {
                restoreFocus("library");
            }
        }
    }
    private void launchExternal(Intent intent) {
        savePosition(); state.appOpened();
        try { startActivity(intent); } catch (RuntimeException error) { state.appReturned(); throw error; }
    }
    @Override protected void onDestroy() {
        destroyed = true; cancelWeatherRequest(); discovery.stop(); cancelRequest(); network.shutdownNow(); packageWorker.shutdownNow(); weatherWorker.shutdownNow(); artwork.close(); destroyWeb(); super.onDestroy();
    }
}
