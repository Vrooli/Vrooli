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
    private final Set<String> homeFirstRowFocusTags = new HashSet<>();
    private boolean homeUpKeyPending;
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
    private VoiceOverlayHost voiceOverlay;
    private android.webkit.PermissionRequest pendingAppAudioPermission;
    private boolean voiceKeyDown;
    private AlertDialog voiceRemoteDialog;
    private String voiceRequestId;
    private final android.os.Handler voiceAssistHandler = new android.os.Handler(android.os.Looper.getMainLooper());
    private final android.os.Handler connectionHandler = new android.os.Handler(android.os.Looper.getMainLooper());
    private int catalogueFailures;
    private long lastSecureDiscoveryAt;
    private long lastSecureUpgradeAt;
    private final Runnable assistantVoiceRelease = () -> {
        if (voiceKeyDown) finishVoiceGesture();
    };
    private LinearLayout shell;
    private View libraryShade;
    private View ambientWash;
    private ImageView staticSceneImage;
    private LivingSceneView livingScene;
    private String appliedWallpaperSeason;
    private LinearLayout weatherButton;
    private LinearLayout weatherSegment;
    private ImageView weatherIconView;
    private View weatherDivider;
    private TextView weatherTemperatureView;
    private TextClock headerClock;
    private android.widget.PopupWindow weatherTimePopup;
    private boolean weatherCustomizeVisible;
    private AnalogClockFace popupAnalogClock;
    private TextClock popupDigitalClock;
    private TextView popupDateLabel;
    private java.time.LocalDate popupDate;
    private TextView timerDisplay, timerStatus, timerStartPause;
    private final android.os.Handler weatherTimeHandler = new android.os.Handler(android.os.Looper.getMainLooper());
    private boolean timerRunning;
    private boolean timerCompletionPending;
    private boolean timerPanelVisible;
    private boolean activityResumed;
    private long timerRemainingMs = 5 * 60 * 1000L;
    private long timerDeadlineElapsed;
    private final Runnable weatherTimeTick = new Runnable() {
        @Override public void run() {
            if (popupAnalogClock != null && weatherTimePopup != null && weatherTimePopup.isShowing()) popupAnalogClock.invalidate();
            if (popupDigitalClock != null && weatherTimePopup != null && weatherTimePopup.isShowing()) popupDigitalClock.invalidate();
            java.time.LocalDate today = java.time.LocalDate.now();
            if (popupDateLabel != null && !today.equals(popupDate)) { popupDate = today; popupDateLabel.setText(dateText(today)); }
            if (timerRunning) {
                if (timerRemainingNow() <= 0) finishTimer();
                else if (timerDisplay != null && timerPanelVisible) updateTimerDisplay();
            }
            if ((weatherTimePopup != null && weatherTimePopup.isShowing()) || timerRunning) weatherTimeHandler.postDelayed(this, 1000);
        }
    };
    private boolean weatherRefreshing;
    private volatile Thread weatherThread;
    private int weatherRequestVersion;
    private boolean timeReceiverRegistered;
    private android.os.CancellationSignal locationCancellation;
    private LocationListener legacyLocationListener;
    private Runnable locationTimeout;
    private android.os.Handler locationHandler;
    private static final int WEATHER_LOCATION_PERMISSION_REQUEST = 4701;
    private static final int APP_RECORD_AUDIO_REQUEST = 4802;
    private static final long WEATHER_LOCATION_MAX_AGE_MS = 30 * 60 * 1000L;
    private WebView web;
    private ScrollView currentScroll;
    private Future<?> pending;
    private Future<?> weatherPending;
    private volatile int requestVersion;
    private boolean destroyed, catalogueLoaded, staleCatalogue, webIsSignIn;
    private final Runnable connectionRetry = () -> { if (!destroyed && activityResumed) ensurePortalConnection(false); };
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
        @Override public void onReceive(android.content.Context context, Intent intent) { refreshTimeWash(); refreshSceneForCurrentTime(); refreshWeatherHeader(); refreshWeather(false); }
    };

    @Override public void onCreate(Bundle saved) {
        super.onCreate(saved);
        preferences = getSharedPreferences("portal-tv", MODE_PRIVATE);
        restoreTimerState();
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
        refreshVoiceOverlay();
        render(true);
        handleConnection(getIntent());
        maybeOfferAssistantRole();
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
        appliedWallpaperSeason = season;
        int image = R.drawable.horizon_dusk;
        if ("spring".equals(season)) image = R.drawable.horizon_spring;
        else if ("summer".equals(season)) image = R.drawable.horizon_summer;
        else if ("autumn".equals(season)) image = R.drawable.horizon_autumn;
        else if ("winter".equals(season)) image = R.drawable.horizon_winter;
        scene.setImageResource(image);
    }
    private String selectedSeason() {
        String selected = preferences.getString("wallpaper-season", "auto");
        return "auto".equals(selected) ? automaticSeason() : selected;
    }
    private void refreshSceneForCurrentTime() {
        String season = selectedSeason();
        if (staticSceneImage != null && !season.equals(appliedWallpaperSeason)) applyAmbientScene(staticSceneImage);
        if (livingScene != null) {
            livingScene.setScene(season, preferences.getString("weather-condition", ""));
            livingScene.refreshTimeOfDay();
        }
    }
    private boolean livingBackgroundEnabled() { return "scene".equals(preferences.getString("background-style", "scene")); }
    private void applyBackgroundStyle() {
        if (staticSceneImage == null || livingScene == null) return;
        applyAmbientScene(staticSceneImage);
        livingScene.setScene(selectedSeason(), preferences.getString("weather-condition", ""));
        boolean living = livingBackgroundEnabled();
        boolean waitingForScene = living && !livingScene.hasPresentedFrame();
        staticSceneImage.setVisibility(!living || waitingForScene ? View.VISIBLE : View.GONE);
        ambientWash.setVisibility(!living || waitingForScene ? View.VISIBLE : View.GONE);
        livingScene.setVisibility(living ? View.VISIBLE : View.GONE);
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
        staticSceneImage = new ImageView(this);
        applyAmbientScene(staticSceneImage);
        staticSceneImage.setScaleType(ImageView.ScaleType.CENTER_CROP);
        staticSceneImage.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        root.addView(staticSceneImage, new FrameLayout.LayoutParams(-1, -1));
        View wash = new View(this);
        ambientWash = wash;
        refreshTimeWash();
        root.addView(wash, new FrameLayout.LayoutParams(-1, -1));
        livingScene = new LivingSceneView(this);
        livingScene.setOnFirstFrameListener(() -> runOnUiThread(() -> {
            if (destroyed) return;
            boolean living = livingBackgroundEnabled();
            boolean waitingForScene = living && !livingScene.hasPresentedFrame();
            staticSceneImage.setVisibility(!living || waitingForScene ? View.VISIBLE : View.GONE);
            ambientWash.setVisibility(!living || waitingForScene ? View.VISIBLE : View.GONE);
        }));
        livingScene.setScene(selectedSeason(), preferences.getString("weather-condition", ""));
        root.addView(livingScene, new FrameLayout.LayoutParams(-1, -1));
        applyBackgroundStyle();
        libraryShade = new View(this); libraryShade.setBackgroundColor(0xE6081425);
        root.addView(libraryShade, new FrameLayout.LayoutParams(-1, -1));
        shell = column(); shell.setPadding(dp(48), dp(28), dp(48), dp(30)); shell.setClipChildren(false); shell.setClipToPadding(false);
        root.addView(shell, new FrameLayout.LayoutParams(-1, -1));
        LinearLayout navigation = row();
        for (String name : new String[]{"Home", "TV apps", LIBRARY, "Inputs"}) {
            TextView tab = new NavigationTab(this, name, navigationIcon(name));
            tab.setGravity(Gravity.CENTER); tab.setPadding(0, dp(4), 0, dp(4));
            tab.setFocusable(true); tab.setClickable(true); tab.setId(View.generateViewId());
            tab.setOnClickListener(v -> { if (!name.equals(state.page)) navigate(name); });
            tab.setOnKeyListener((view, key, event) -> {
                if (key != android.view.KeyEvent.KEYCODE_DPAD_LEFT && key != android.view.KeyEvent.KEYCODE_DPAD_RIGHT) return false;
                String next = NavigationState.adjacentTab(name, key == android.view.KeyEvent.KEYCODE_DPAD_LEFT ? -1 : 1);
                if (next == null) return false;
                if (event.getAction() == android.view.KeyEvent.ACTION_DOWN) { tabs.get(next).requestFocus(); navigate(next); }
                return true;
            });
            LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(dp(52), dp(46)); params.rightMargin = dp(12);
            navigation.addView(tab, params); tabs.put(name, tab);
        }
        View space = new View(this); navigation.addView(space, new LinearLayout.LayoutParams(0, 1, 1));
        weatherButton = row(); weatherButton.setId(View.generateViewId()); weatherButton.setGravity(Gravity.CENTER_VERTICAL);
        weatherButton.setFocusable(true); weatherButton.setClickable(true); weatherButton.setDescendantFocusability(ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        weatherButton.setPadding(dp(10), dp(5), dp(10), dp(5)); weatherButton.setBackground(null); weatherButton.setStateListAnimator(null);
        weatherSegment = row(); weatherSegment.setGravity(Gravity.CENTER_VERTICAL);
        weatherIconView = new ImageView(this); weatherIconView.setImageResource(weatherIconResource(preferences.getString("weather-condition", "")));
        weatherIconView.setScaleType(ImageView.ScaleType.FIT_CENTER); weatherIconView.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        weatherSegment.addView(weatherIconView, new LinearLayout.LayoutParams(dp(27), dp(27)));
        weatherTemperatureView = text("—", 18, TvTheme.SECONDARY); weatherTemperatureView.setGravity(Gravity.CENTER_VERTICAL); weatherTemperatureView.setPadding(dp(7), 0, dp(10), 0);
        weatherSegment.addView(weatherTemperatureView, new LinearLayout.LayoutParams(-2, dp(44)));
        weatherButton.addView(weatherSegment, new LinearLayout.LayoutParams(-2, dp(44)));
        weatherDivider = new View(this); weatherDivider.setBackgroundColor(0x557F94A9);
        LinearLayout.LayoutParams dividerParams = new LinearLayout.LayoutParams(dp(1), dp(24)); dividerParams.leftMargin = dp(3); dividerParams.rightMargin = dp(10);
        weatherButton.addView(weatherDivider, dividerParams);
        headerClock = new TextClock(this); headerClock.setFormat12Hour(clockFormat()); headerClock.setFormat24Hour(clockFormat());
        headerClock.setTextSize(18); headerClock.setIncludeFontPadding(false); headerClock.setTextColor(TvTheme.SECONDARY); headerClock.setGravity(Gravity.CENTER_VERTICAL);
        weatherButton.addView(headerClock, new LinearLayout.LayoutParams(-2, dp(44)));
        weatherButton.setOnFocusChangeListener((view, focused) -> {
            weatherButton.setBackground(TvTheme.navigationSelection(this, focused));
            weatherTemperatureView.setTextColor(focused ? TvTheme.FOCUS : TvTheme.SECONDARY);
            headerClock.setTextColor(focused ? TvTheme.FOCUS : TvTheme.SECONDARY);
            if (focused) state.focused.put(state.page, "header-weather-time");
        });
        weatherButton.setOnClickListener(view -> showWeatherTimePanel());
        navigation.addView(weatherButton, new LinearLayout.LayoutParams(-2, dp(46)));
        refreshWeatherHeader();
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

    private int navigationIcon(String name) {
        if ("Home".equals(name)) return R.drawable.ic_home;
        if ("TV apps".equals(name)) return R.drawable.ic_tv_apps;
        if (LIBRARY.equals(name)) return R.drawable.ic_vrooli_rabbit;
        return R.drawable.ic_input;
    }

    private void refreshTimeWash() {
        if (ambientWash == null) return;
        int hour = LocalTime.now().getHour();
        int sky = hour < 6 || hour >= 21 ? 0x80071322 : hour < 10 ? 0x602F3852 : hour < 16 ? 0x3019273A : hour < 20 ? 0x703A2939 : 0x80071322;
        ambientWash.setBackground(new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{sky, 0x00071322, 0xE0081320}));
    }
    private void applyWeatherVisuals(String condition) {
        if (livingScene != null) livingScene.setScene(selectedSeason(), condition);
    }
    private String weatherMode() {
        String mode = preferences.getString("weather-location-mode", "");
        if (!mode.isEmpty()) return mode;
        return preferences.getString("weather-query", "").trim().isEmpty() ? "none" : "city";
    }
    private boolean celsiusEnabled() { return "C".equals(preferences.getString("weather-temperature-unit", "F")); }
    private boolean clock24HourEnabled() { return preferences.getBoolean("clock-24-hour", false); }
    private String clockFormat() { return clock24HourEnabled() ? "HH:mm" : "h:mm a"; }
    private String dateText(java.time.LocalDate date) {
        return date.format(java.time.format.DateTimeFormatter.ofPattern("EEEE, MMMM d", Locale.getDefault()));
    }
    private String temperature(double celsius) {
        double value = celsiusEnabled() ? celsius : celsius * 9.0 / 5.0 + 32.0;
        return Math.round(value) + "°" + (celsiusEnabled() ? "C" : "F");
    }
    private String windSpeed(double kmh) {
        if (celsiusEnabled()) return Math.round(kmh) + " km/h";
        return Math.round(kmh * 0.621371) + " mph";
    }
    private void refreshWeatherHeader() {
        if (weatherButton == null) return;
        boolean shown = preferences.getBoolean("weather-icon-enabled", true);
        weatherSegment.setVisibility(shown ? View.VISIBLE : View.GONE);
        weatherDivider.setVisibility(shown ? View.VISIBLE : View.GONE);
        weatherIconView.setImageResource(weatherIconResource(preferences.getString("weather-condition", "")));
        weatherTemperatureView.setText(preferences.contains("weather-temperature-c")
                ? temperature(preferences.getFloat("weather-temperature-c", 0)) : "—");
        String time = headerClock == null ? "" : headerClock.getText().toString();
        String place = preferences.getString("weather-place", "");
        String condition = preferences.getString("weather-condition", "");
        String freshness = weatherRefreshing ? "updating weather · saved values shown" : preferences.contains("weather-error") ? "saved weather" : "";
        weatherButton.setContentDescription((shown ? weatherTemperatureView.getText() + " · " + conditionLabel(condition) + (place.isEmpty() ? "" : " · " + place) : "Weather hidden")
                + (freshness.isEmpty() ? "" : " · " + freshness)
                + " · " + time + " · open weather and clock details");
        weatherButton.setVisibility(View.VISIBLE); weatherButton.setFocusable(true);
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
    private String nextWeatherIconStyle() {
        String current = preferences.getString("weather-icon-style", "condition");
        return "condition".equals(current) ? "cloud" : "cloud".equals(current) ? "sun" : "condition";
    }
    private void cycleWeatherIconStyle() {
        preferences.edit().putString("weather-icon-style", nextWeatherIconStyle()).apply();
    }
    private void openWeatherSettings() {
        if (weatherTimePopup != null && weatherTimePopup.isShowing()) weatherTimePopup.dismiss();
        settingsSection = "Preferences";
        state.focused.put("Settings", "settings-control:weather-location");
        navigate("Settings");
    }
    private void showWeatherTimePanel() {
        if (weatherTimePopup != null && weatherTimePopup.isShowing()) { weatherTimePopup.dismiss(); return; }
        timerPanelVisible = false;
        weatherCustomizeVisible = false;
        View panel = weatherTimePanel();
        int screenWidth = getResources().getDisplayMetrics().widthPixels;
        int screenHeight = getResources().getDisplayMetrics().heightPixels;
        int[] anchorPosition = new int[2]; weatherButton.getLocationOnScreen(anchorPosition);
        int width = Math.min(dp(720), screenWidth - dp(48));
        int spaceBelowAnchor = screenHeight - anchorPosition[1] - weatherButton.getHeight() - dp(40);
        int height = Math.max(dp(220), Math.min(dp(500), spaceBelowAnchor));
        weatherTimePopup = new android.widget.PopupWindow(panel, width, height, true);
        weatherTimePopup.setBackgroundDrawable(TvTheme.overlay(this));
        weatherTimePopup.setElevation(dp(14)); weatherTimePopup.setOutsideTouchable(true); weatherTimePopup.setClippingEnabled(true);
        weatherTimePopup.setOnDismissListener(() -> {
            if (!timerRunning) weatherTimeHandler.removeCallbacks(weatherTimeTick);
            timerPanelVisible = false;
            popupAnalogClock = null; popupDigitalClock = null; popupDateLabel = null; popupDate = null;
            timerDisplay = null; timerStatus = null; timerStartPause = null;
            if (weatherButton != null && !destroyed) weatherButton.requestFocus();
        });
        int leftMargin = dp(24);
        int desiredLeft = anchorPosition[0] + weatherButton.getWidth() - width;
        int maxLeft = Math.max(leftMargin, screenWidth - width - leftMargin);
        int clampedLeft = Math.max(leftMargin, Math.min(desiredLeft, maxLeft));
        weatherTimePopup.showAsDropDown(weatherButton, clampedLeft - anchorPosition[0], dp(8), Gravity.START);
        weatherTimeHandler.removeCallbacks(weatherTimeTick); weatherTimeHandler.postDelayed(weatherTimeTick, 1000);
        View first = findTaggedView(panel, "panel-clock-card");
        if (first == null) first = findFirstFocusable(panel);
        if (first != null) first.requestFocus();
    }
    private View findFirstFocusable(View view) {
        if (view.isFocusable()) return view;
        if (view instanceof ViewGroup) {
            ViewGroup group = (ViewGroup) view;
            for (int i = 0; i < group.getChildCount(); i++) {
                View found = findFirstFocusable(group.getChildAt(i)); if (found != null) return found;
            }
        }
        return null;
    }
    private LinearLayout panelColumn() {
        LinearLayout panel = column(); panel.setPadding(dp(26), dp(22), dp(26), dp(22));
        panel.setClipChildren(false); panel.setClipToPadding(false); return panel;
    }
    private TextView panelLabel(String label, int size, int color) { return text(label, size, color); }
    private View panelMetric(String label, String value) {
        LinearLayout metric = column(); metric.setGravity(Gravity.CENTER_VERTICAL); metric.setPadding(dp(4), dp(8), dp(4), dp(8));
        metric.addView(panelLabel(label, 13, TvTheme.SECONDARY)); metric.addView(panelLabel(value, 17, TvTheme.TEXT)); return metric;
    }
    private View panelAction(String label, Runnable action) { return panelAction(label, null, action); }
    private View panelAction(String label, String focusTag, Runnable action) {
        TextView button = TvTheme.action(this, label, action);
        if (focusTag != null) button.setTag(focusTag);
        return button;
    }
    private void panelRow(LinearLayout panel, String label, String focusTag, Runnable action) {
        TextView row = (TextView) panelAction(label, focusTag, action);
        row.setGravity(Gravity.CENTER_VERTICAL | Gravity.LEFT);
        row.setPadding(dp(14), dp(8), dp(14), dp(8));
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(-1, dp(54));
        params.topMargin = dp(4);
        panel.addView(row, params);
    }
    private LinearLayout panelActions(View... controls) {
        LinearLayout line = row();
        for (int i = 0; i < controls.length; i++) {
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, dp(54), 1);
            if (i > 0) lp.leftMargin = dp(8);
            line.addView(controls[i], lp);
        }
        return line;
    }
    private View weatherTimePanel() {
        if (weatherCustomizeVisible) return weatherCustomizePanel();
        LinearLayout panel = panelColumn();
        LinearLayout top = row(); top.setGravity(Gravity.CENTER_VERTICAL);
        LinearLayout titleBlock = column();
        TextView heading = panelLabel("Weather & time", 23, TvTheme.TEXT);
        heading.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        titleBlock.addView(heading);
        titleBlock.addView(panelLabel("A quiet look at your day", 13, TvTheme.SECONDARY));
        top.addView(titleBlock, new LinearLayout.LayoutParams(0, -2, 1));
        top.addView(panelAction("Done", "panel-close", () -> weatherTimePopup.dismiss()), new LinearLayout.LayoutParams(dp(92), dp(44)));
        panel.addView(top);

        String place = preferences.getString("weather-place", "");
        String condition = preferences.getString("weather-condition", "");
        boolean hasWeather = preferences.contains("weather-temperature-c") && !place.isEmpty();
        LinearLayout columns = row(); columns.setGravity(Gravity.FILL_VERTICAL);
        LinearLayout weather = column(); weather.setPadding(dp(20), dp(18), dp(20), dp(16));
        weather.setBackground(TvTheme.surface(this, TvTheme.quietSurface(), false));
        LinearLayout weatherHeading = row(); weatherHeading.setGravity(Gravity.CENTER_VERTICAL);
        ImageView icon = new ImageView(this); icon.setImageResource(weatherIconResource(condition));
        icon.setScaleType(ImageView.ScaleType.FIT_CENTER); icon.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        weatherHeading.addView(icon, new LinearLayout.LayoutParams(dp(48), dp(48)));
        LinearLayout summary = column(); summary.setGravity(Gravity.CENTER_VERTICAL); summary.setPadding(dp(12), 0, 0, 0);
        summary.addView(panelLabel(hasWeather ? temperature(preferences.getFloat("weather-temperature-c", 0)) : "—", 32, TvTheme.TEXT));
        summary.addView(panelLabel(hasWeather ? conditionLabel(condition) : "Weather unavailable", 15, TvTheme.SECONDARY));
        weatherHeading.addView(summary, new LinearLayout.LayoutParams(0, -2, 1));
        weather.addView(weatherHeading);
        TextView location = panelLabel(hasWeather ? place : "Choose a city or enable device location", 14, TvTheme.SECONDARY);
        location.setSingleLine(true); location.setEllipsize(TextUtils.TruncateAt.END);
        LinearLayout.LayoutParams locationParams = new LinearLayout.LayoutParams(-1, dp(24)); locationParams.topMargin = dp(5); weather.addView(location, locationParams);
        if (hasWeather) {
            LinearLayout metrics = row(); metrics.setPadding(0, dp(12), 0, 0);
            metrics.addView(panelMetric("Feels like", temperature(preferences.getFloat("weather-feels-like-c", 0))), new LinearLayout.LayoutParams(0, dp(58), 1));
            metrics.addView(panelMetric("High / low", temperature(preferences.getFloat("weather-high-c", 0)) + " / " + temperature(preferences.getFloat("weather-low-c", 0))), new LinearLayout.LayoutParams(0, dp(58), 1));
            weather.addView(metrics);
            LinearLayout.LayoutParams metrics2Params = new LinearLayout.LayoutParams(-1, -2); metrics2Params.topMargin = dp(2);
            LinearLayout metrics2 = row();
            metrics2.addView(panelMetric("Humidity", preferences.getInt("weather-humidity", 0) + "%"), new LinearLayout.LayoutParams(0, dp(58), 1));
            metrics2.addView(panelMetric("Wind", windSpeed(preferences.getFloat("weather-wind-kmh", 0))), new LinearLayout.LayoutParams(0, dp(58), 1));
            weather.addView(metrics2, metrics2Params);
        } else {
            String error = preferences.getString("weather-error", "");
            if (!error.isEmpty()) { TextView message = panelLabel(error, 13, TvTheme.SECONDARY); LinearLayout.LayoutParams messageParams = new LinearLayout.LayoutParams(-1, -2); messageParams.topMargin = dp(12); weather.addView(message, messageParams); }
        }
        long fetched = preferences.getLong("weather-fetched-at-ms", 0);
        long ageMinutes = fetched <= 0 ? -1 : Math.max(0, (System.currentTimeMillis() - fetched) / 60000);
        String freshness = weatherRefreshing ? "Refreshing · saved conditions remain visible"
                : preferences.contains("weather-error") ? "Update unavailable · saved values shown"
                : ageMinutes < 0 ? "Waiting for the first weather update"
                : ageMinutes == 0 ? "Updated just now" : "Updated " + ageMinutes + " min ago";
        TextView freshnessLabel = panelLabel(freshness, 12, TvTheme.SECONDARY);
        LinearLayout.LayoutParams freshnessParams = new LinearLayout.LayoutParams(-1, -2); freshnessParams.topMargin = dp(10); weather.addView(freshnessLabel, freshnessParams);

        LinearLayout clockColumn = column();
        LinearLayout clockCard = column(); clockCard.setGravity(Gravity.CENTER); clockCard.setFocusable(true); clockCard.setClickable(true);
        clockCard.setTag("panel-clock-card"); clockCard.setPadding(dp(20), dp(18), dp(20), dp(16));
        clockCard.setBackground(TvTheme.surface(this, TvTheme.quietSurface(), false));
        clockCard.addView(panelLabel("LOCAL TIME", 12, TvTheme.SECONDARY));
        String face = preferences.getString("clock-face", "digital");
        if ("analog".equals(face)) {
            popupAnalogClock = new AnalogClockFace(this);
            LinearLayout.LayoutParams analogParams = new LinearLayout.LayoutParams(dp(144), dp(144)); analogParams.topMargin = dp(8);
            clockCard.addView(popupAnalogClock, analogParams);
        } else {
            popupDigitalClock = new TextClock(this);
            String fullClockFormat = clock24HourEnabled() ? "HH:mm" : "h:mm a";
            popupDigitalClock.setFormat12Hour(fullClockFormat); popupDigitalClock.setFormat24Hour(fullClockFormat);
            popupDigitalClock.setTextSize(40); popupDigitalClock.setIncludeFontPadding(false); popupDigitalClock.setTextColor(TvTheme.TEXT);
            popupDigitalClock.setTypeface(Typeface.create("sans-serif-light", Typeface.NORMAL));
            LinearLayout.LayoutParams timeParams = new LinearLayout.LayoutParams(-1, -2); timeParams.topMargin = dp(14);
            popupDigitalClock.setMinHeight(dp(90));
            popupDigitalClock.setGravity(Gravity.CENTER); clockCard.addView(popupDigitalClock, timeParams);
        }
        popupDate = java.time.LocalDate.now(); popupDateLabel = panelLabel(dateText(popupDate), 14, TvTheme.SECONDARY);
        LinearLayout.LayoutParams dateParams = new LinearLayout.LayoutParams(-1, dp(26)); dateParams.topMargin = dp(5);
        popupDateLabel.setGravity(Gravity.CENTER); clockCard.addView(popupDateLabel, dateParams);
        clockCard.setContentDescription("Local time " + (headerClock == null ? "" : headerClock.getText())
                + ", " + dateText(popupDate) + ". Press to open timer.");
        clockCard.setOnFocusChangeListener((view, focused) -> clockCard.setBackground(TvTheme.surface(this, focused ? TvTheme.focusSurface() : TvTheme.quietSurface(), focused)));
        clockCard.setOnClickListener(view -> showTimerPanel());
        clockColumn.addView(clockCard, new LinearLayout.LayoutParams(-1, -2));
        LinearLayout.LayoutParams timerActionParams = new LinearLayout.LayoutParams(-1, dp(48));
        timerActionParams.topMargin = dp(8);
        clockColumn.addView(panelAction("Open timer", "panel-open-timer", this::showTimerPanel), timerActionParams);

        boolean stacked = getResources().getDisplayMetrics().widthPixels < dp(800);
        if (stacked) columns.setOrientation(LinearLayout.VERTICAL);
        LinearLayout.LayoutParams weatherParams = stacked
                ? new LinearLayout.LayoutParams(-1, -2)
                : new LinearLayout.LayoutParams(0, -2, 1);
        LinearLayout.LayoutParams clockParams = stacked
                ? new LinearLayout.LayoutParams(-1, -2)
                : new LinearLayout.LayoutParams(0, -2, 1);
        if (stacked) clockParams.topMargin = dp(12); else clockParams.leftMargin = dp(12);
        columns.addView(weather, weatherParams); columns.addView(clockColumn, clockParams);
        LinearLayout.LayoutParams columnsParams = new LinearLayout.LayoutParams(-1, -2); columnsParams.topMargin = dp(14); panel.addView(columns, columnsParams);

        LinearLayout actions = panelActions(
                panelAction("Customize", "panel-customize", () -> { weatherCustomizeVisible = true; showWeatherTimePanelRefresh("panel-units"); }),
                panelAction(hasWeather ? "Refresh weather" : "Set up weather", hasWeather ? "panel-refresh-weather" : "panel-weather-setup", hasWeather
                        ? () -> { refreshWeather(true); showWeatherTimePanelRefresh("panel-refresh-weather"); }
                        : this::openWeatherSettings));
        LinearLayout.LayoutParams actionsParams = new LinearLayout.LayoutParams(-1, dp(54)); actionsParams.topMargin = dp(12); panel.addView(actions, actionsParams);
        ScrollView scroll = new ScrollView(this); scroll.setFillViewport(true); scroll.setVerticalScrollBarEnabled(false);
        scroll.setClipToPadding(true); scroll.addView(panel, new ScrollView.LayoutParams(-1, -2));
        return scroll;
    }
    private View weatherCustomizePanel() {
        LinearLayout panel = panelColumn();
        LinearLayout top = row();
        TextView heading = panelLabel("Customize", 22, TvTheme.TEXT);
        top.addView(heading, new LinearLayout.LayoutParams(0, dp(42), 1));
        top.addView(panelAction("Back", "panel-customize-back", () -> {
            weatherCustomizeVisible = false; showWeatherTimePanelRefresh("panel-customize");
        }), new LinearLayout.LayoutParams(dp(90), dp(42)));
        panel.addView(top);
        panel.addView(panelLabel("Weather and clock", 14, TvTheme.SECONDARY));
        panelRow(panel, "Temperature units · " + (celsiusEnabled() ? "Celsius" : "Fahrenheit"), "panel-units", () -> {
            preferences.edit().putString("weather-temperature-unit", celsiusEnabled() ? "F" : "C").apply();
            refreshWeatherHeader(); showWeatherTimePanelRefresh("panel-units");
        });
        panelRow(panel, "Clock face · " + ("analog".equals(preferences.getString("clock-face", "digital")) ? "Analog" : "Digital"), "panel-clock-face", () -> {
            preferences.edit().putString("clock-face", "analog".equals(preferences.getString("clock-face", "digital")) ? "digital" : "analog").apply();
            showWeatherTimePanelRefresh("panel-clock-face");
        });
        panelRow(panel, "Weather in header · " + (preferences.getBoolean("weather-icon-enabled", true) ? "Shown" : "Hidden"), "panel-weather-display", () -> {
            preferences.edit().putBoolean("weather-icon-enabled", !preferences.getBoolean("weather-icon-enabled", true)).apply();
            refreshWeatherHeader(); showWeatherTimePanelRefresh("panel-weather-display");
        });
        String currentIcon = preferences.getString("weather-icon-style", "condition");
        String iconLabel = "cloud".equals(currentIcon) ? "Cloud" : "sun".equals(currentIcon) ? "Sun" : "Conditions";
        panelRow(panel, "Weather icon · " + iconLabel, "panel-icon-style", () -> {
            cycleWeatherIconStyle(); refreshWeatherHeader(); showWeatherTimePanelRefresh("panel-icon-style");
        });
        panelRow(panel, "Time format · " + (clock24HourEnabled() ? "24 hour" : "12 hour"), "panel-time-format", () -> {
            preferences.edit().putBoolean("clock-24-hour", !clock24HourEnabled()).apply();
            if (headerClock != null) { headerClock.setFormat12Hour(clockFormat()); headerClock.setFormat24Hour(clockFormat()); }
            refreshWeatherHeader();
            showWeatherTimePanelRefresh("panel-time-format");
        });
        panelRow(panel, "Refresh weather", "panel-refresh-weather", () -> { refreshWeather(true); showWeatherTimePanelRefresh("panel-refresh-weather"); });
        panelRow(panel, "Location and weather settings", "panel-weather-settings", this::openWeatherSettings);
        ScrollView scroll = new ScrollView(this); scroll.setFillViewport(true); scroll.setVerticalScrollBarEnabled(false);
        scroll.setClipToPadding(true); scroll.addView(panel, new ScrollView.LayoutParams(-1, -2));
        return scroll;
    }
    private View findTaggedView(View view, String tag) {
        if (tag.equals(view.getTag())) return view;
        if (view instanceof ViewGroup) {
            ViewGroup group = (ViewGroup) view;
            for (int i = 0; i < group.getChildCount(); i++) {
                View found = findTaggedView(group.getChildAt(i), tag); if (found != null) return found;
            }
        }
        return null;
    }
    private void showWeatherTimePanelRefresh() { showWeatherTimePanelRefresh(null); }
    private void showWeatherTimePanelRefresh(String focusTag) {
        if (weatherTimePopup == null || !weatherTimePopup.isShowing()) return;
        timerPanelVisible = false;
        timerDisplay = null; timerStatus = null; timerStartPause = null;
        View panel = weatherTimePanel(); weatherTimePopup.setContentView(panel);
        View target = focusTag == null ? null : findTaggedView(panel, focusTag);
        if (target == null) target = findFirstFocusable(panel);
        if (target != null) target.requestFocus();
        weatherTimeHandler.removeCallbacks(weatherTimeTick); weatherTimeHandler.postDelayed(weatherTimeTick, 1000);
    }
    private void refreshOpenWeatherPanel() {
        if (weatherTimePopup == null || !weatherTimePopup.isShowing() || timerPanelVisible) return;
        View oldContent = weatherTimePopup.getContentView();
        View oldFocus = oldContent == null ? null : oldContent.findFocus();
        Object oldTag = oldFocus == null ? null : oldFocus.getTag();
        int oldScroll = oldContent instanceof ScrollView ? ((ScrollView) oldContent).getScrollY() : 0;
        View panel = weatherTimePanel(); weatherTimePopup.setContentView(panel);
        View target = oldTag instanceof String ? findTaggedView(panel, (String) oldTag) : null;
        if (target == null) target = findFirstFocusable(panel);
        if (target != null) target.requestFocus();
        if (panel instanceof ScrollView && oldScroll > 0) panel.post(() -> ((ScrollView) panel).scrollTo(0, oldScroll));
    }
    private void showTimerPanel() {
        if (weatherTimePopup == null || !weatherTimePopup.isShowing()) return;
        timerPanelVisible = true;
        popupAnalogClock = null; popupDigitalClock = null; popupDateLabel = null; popupDate = null;
        LinearLayout panel = panelColumn();
        LinearLayout top = row();
        top.addView(panelLabel("Timer", 23, TvTheme.TEXT), new LinearLayout.LayoutParams(0, dp(42), 1));
        top.addView(panelAction("Back", "panel-timer-back", () -> showWeatherTimePanelRefresh("panel-clock-card")), new LinearLayout.LayoutParams(dp(92), dp(42))); panel.addView(top);
        timerDisplay = panelLabel("", 62, TvTheme.TEXT); timerDisplay.setGravity(Gravity.CENTER); timerDisplay.setTypeface(Typeface.create("sans-serif-light", Typeface.NORMAL));
        LinearLayout.LayoutParams timerParams = new LinearLayout.LayoutParams(-1, dp(126)); timerParams.topMargin = dp(16); panel.addView(timerDisplay, timerParams);
        timerStatus = panelLabel("Countdown", 15, TvTheme.SECONDARY); timerStatus.setGravity(Gravity.CENTER);
        panel.addView(timerStatus, new LinearLayout.LayoutParams(-1, dp(30)));
        View minus = panelAction("− 1 minute", () -> adjustTimer(-60_000));
        View plus = panelAction("+ 1 minute", () -> adjustTimer(60_000));
        LinearLayout.LayoutParams adjustParams = new LinearLayout.LayoutParams(-1, -2); adjustParams.topMargin = dp(12); panel.addView(panelActions(minus, plus), adjustParams);
        timerStartPause = (TextView) panelAction(timerRunning ? "Pause" : "Start", this::toggleTimer);
        View reset = panelAction("Reset", this::resetTimer);
        LinearLayout.LayoutParams controlParams = new LinearLayout.LayoutParams(-1, -2); controlParams.topMargin = dp(10);
        panel.addView(panelActions(timerStartPause, reset), controlParams);
        weatherTimePopup.setContentView(panel);
        updateTimerDisplay(); timerStartPause.requestFocus();
        weatherTimeHandler.removeCallbacks(weatherTimeTick); weatherTimeHandler.postDelayed(weatherTimeTick, 1000);
    }
    private void restoreTimerState() {
        timerRunning = preferences.getBoolean("timer-running", false);
        timerRemainingMs = Math.max(0, preferences.getLong("timer-remaining-ms", 5 * 60 * 1000L));
        timerCompletionPending = preferences.getBoolean("timer-completion-pending", false);
        if (!timerRunning) return;
        long remaining = preferences.getLong("timer-deadline-wall-ms", 0) - System.currentTimeMillis();
        if (remaining <= 0) {
            timerRunning = false; timerRemainingMs = 0; timerCompletionPending = true; persistTimerState();
        } else {
            timerRemainingMs = remaining;
            timerDeadlineElapsed = android.os.SystemClock.elapsedRealtime() + remaining;
        }
    }
    private void persistTimerState() {
        long remaining = timerRunning ? Math.max(0, timerDeadlineElapsed - android.os.SystemClock.elapsedRealtime()) : timerRemainingMs;
        preferences.edit().putBoolean("timer-running", timerRunning).putLong("timer-remaining-ms", remaining)
                .putLong("timer-deadline-wall-ms", timerRunning ? System.currentTimeMillis() + remaining : 0)
                .putBoolean("timer-completion-pending", timerCompletionPending).apply();
    }
    private long timerRemainingNow() { return timerRunning ? Math.max(0, timerDeadlineElapsed - android.os.SystemClock.elapsedRealtime()) : timerRemainingMs; }
    private void deliverTimerCompletion() {
        if (!timerCompletionPending || !activityResumed) return;
        timerCompletionPending = false; persistTimerState(); notice("Timer complete");
    }
    private void finishTimer() {
        if (!timerRunning) return;
        timerRunning = false; timerRemainingMs = 0; timerDeadlineElapsed = 0; timerCompletionPending = true;
        persistTimerState(); renderTimerDisplay(0); deliverTimerCompletion();
    }
    private void renderTimerDisplay(long remaining) {
        if (timerDisplay == null) return;
        long seconds = (remaining + 999) / 1000;
        timerDisplay.setText(String.format(Locale.ROOT, "%02d:%02d", seconds / 60, seconds % 60));
        timerDisplay.setContentDescription("Timer " + seconds / 60 + " minutes " + seconds % 60 + " seconds");
        if (timerStatus != null) timerStatus.setText(remaining == 0 ? "Time is up" : timerRunning ? "Running" : "Ready");
        if (timerStartPause != null) timerStartPause.setText(timerRunning ? "Pause" : "Start");
    }
    private void updateTimerDisplay() {
        if (timerDisplay == null) return;
        long remaining = timerRemainingNow();
        if (timerRunning && remaining <= 0) { finishTimer(); return; }
        renderTimerDisplay(remaining);
    }
    private void toggleTimer() {
        if (timerRunning) { timerRemainingMs = timerRemainingNow(); timerRunning = false; }
        else { if (timerRemainingMs <= 0) timerRemainingMs = 5 * 60 * 1000L; timerDeadlineElapsed = android.os.SystemClock.elapsedRealtime() + timerRemainingMs; timerRunning = true; timerCompletionPending = false; }
        persistTimerState();
        updateTimerDisplay();
    }
    private void adjustTimer(long deltaMs) {
        long remaining = timerRemainingNow();
        timerRemainingMs = Math.max(0, Math.min(99 * 60 * 1000L, remaining + deltaMs));
        if (timerRunning) timerDeadlineElapsed = android.os.SystemClock.elapsedRealtime() + timerRemainingMs;
        persistTimerState();
        updateTimerDisplay();
    }
    private void resetTimer() { timerRunning = false; timerRemainingMs = 5 * 60 * 1000L; timerCompletionPending = false; persistTimerState(); updateTimerDisplay(); }
    private boolean voiceOverlayOriginAllowed() {
        if (client == null || server.isEmpty()) return false;
        if (client.secure()) return true;
        if (!BuildConfig.DEBUG) return false;
        try {
            URI origin = new URI(server);
            return "http".equals(origin.getScheme()) && ("localhost".equalsIgnoreCase(origin.getHost()) || "127.0.0.1".equals(origin.getHost()));
        } catch (Exception ignored) { return false; }
    }
    private void refreshVoiceOverlay() {
        if (voiceOverlay != null) { voiceOverlay.destroy(); voiceOverlay = null; }
        voiceKeyDown = false; voiceRequestId = null;
        if (root != null && voiceOverlayOriginAllowed()) {
            voiceOverlay = VoiceOverlayHost.create(this, root, server, BuildConfig.DEBUG);
        }
    }
    private void showVoiceRemoteSetup() {
        if (voiceRemoteDialog != null && voiceRemoteDialog.isShowing()) return;
        voiceRemoteDialog = new AlertDialog.Builder(this)
                .setTitle("Voice remote")
                .setMessage("Your remote's assistant button was recognized, but its microphone needs the Bluetooth remote paired.\n\n" +
                        "1. Keep the remote near the TV.\n2. Hold Back and Home together until the remote light pulses.\n3. Select your remote when it appears.\n\n" +
                        "Portal voice also needs a secure HTTPS connection to Portal.")
                .setPositiveButton("Pair remote", (dialog, which) -> openRemotePairing())
                .setNegativeButton("Close", null)
                .create();
        voiceRemoteDialog.setOnShowListener(ignored -> {
            android.widget.Button pair = voiceRemoteDialog.getButton(AlertDialog.BUTTON_POSITIVE);
            if (pair != null) pair.requestFocus();
        });
        voiceRemoteDialog.show();
    }
    private void openRemotePairing() {
        try { startActivity(new Intent("com.google.android.intent.action.CONNECT_INPUT")); return; }
        catch (RuntimeException ignored) { }
        try { startActivity(new Intent(android.provider.Settings.ACTION_SETTINGS)); return; }
        catch (RuntimeException ignored) { }
        notice("Open Android Remotes & accessories settings to pair the remote.");
    }
    private void maybeOfferAssistantRole() {
        if (!BuildConfig.HOME_ENABLED) return;
        boolean available = VoiceAssistantRole.available(this);
        boolean held = VoiceAssistantRole.held(this);
        boolean enabled = VoiceAssistantRole.enabled(this);
        boolean prompted = preferences.getBoolean(VoiceAssistantPolicy.PROMPTED, false);
        if (!VoiceAssistantPolicy.shouldOfferRole(enabled, available, held, prompted)) return;
        preferences.edit().putBoolean(VoiceAssistantPolicy.PROMPTED, true).apply();
        root.post(() -> { if (!destroyed && !isFinishing()) showAssistantSetupDialog(); });
    }
    // The assistant role is assigned by device setup; Android TV disables the
    // general role-request flow and its Default apps picker is incomplete here.
    private void showAssistantSetupDialog() {
        if (voiceRemoteDialog != null && voiceRemoteDialog.isShowing()) return;
        voiceRemoteDialog = new AlertDialog.Builder(this)
                .setTitle("Assistant button")
                .setMessage("To open Portal voice from the remote's assistant button, this TV needs Portal set as its Digital assistant app. Android TV does not allow apps to assign that role from inside Portal, so Vrooli setup applies it. Portal will take the button automatically once the role is active.")
                .setPositiveButton("Check again", (dialog, which) -> {
                    if (VoiceAssistantRole.held(this)) {
                        VoiceAssistantRole.setEnabled(this, true);
                        VoiceAssistantRole.setAssistActivityEnabled(this, true);
                        notice("Portal voice is your assistant button.");
                        if ("Settings".equals(state.page)) render(false);
                    } else notice("Portal is not the TV's Digital assistant app yet.");
                })
                .setNegativeButton("Close", null)
                .create();
        voiceRemoteDialog.setOnShowListener(ignored -> {
            android.widget.Button check = voiceRemoteDialog.getButton(AlertDialog.BUTTON_POSITIVE);
            if (check != null) check.requestFocus();
        });
        voiceRemoteDialog.show();
    }
    private void toggleAssistantButton() {
        if (!VoiceAssistantRole.available(this)) { notice("This TV does not support changing the assistant app."); return; }
        boolean active = VoiceAssistantRole.held(this) && VoiceAssistantRole.enabled(this) && VoiceAssistantRole.assistActivityEnabled(this);
        if (active) {
            VoiceAssistantRole.setEnabled(this, false);
            VoiceAssistantRole.setAssistActivityEnabled(this, false);
            notice("Google Assistant will handle the button.");
        } else {
            VoiceAssistantRole.setEnabled(this, true);
            VoiceAssistantRole.setAssistActivityEnabled(this, true);
            if (VoiceAssistantRole.held(this)) notice("Portal voice is your assistant button.");
            else showAssistantSetupDialog();
        }
        if ("Settings".equals(state.page)) render(false);
    }
    private void showVoiceAssistantUnavailable() {
        if (voiceRemoteDialog != null && voiceRemoteDialog.isShowing()) return;
        String message = voiceOverlayOriginAllowed()
                ? "Portal voice is unavailable right now. Try again, or switch the assistant button back to Google Assistant in Settings > Portal."
                : "The assistant button is set to Portal, but TV voice needs a secure HTTPS connection to Portal.\n\nConnect Portal over trusted HTTPS to use the voice overlay, or switch the assistant button back to Google Assistant in Settings > Portal.";
        voiceRemoteDialog = new AlertDialog.Builder(this)
                .setTitle("Portal Voice")
                .setMessage(message)
                .setPositiveButton("Portal settings", (dialog, which) -> {
                    settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); navigate("Settings");
                })
                .setNegativeButton("Close", null)
                .create();
        voiceRemoteDialog.setOnShowListener(ignored -> {
            android.widget.Button settings = voiceRemoteDialog.getButton(AlertDialog.BUTTON_POSITIVE);
            if (settings != null) settings.requestFocus();
        });
        voiceRemoteDialog.show();
    }
    private void dismissVoice() {
        voiceKeyDown = false;
        voiceRequestId = null;
        voiceAssistHandler.removeCallbacks(assistantVoiceRelease);
        if (voiceOverlay != null) voiceOverlay.dismiss();
    }
    /**
     * Start one assistant-button gesture. The platform only delivers the paired
     * remote's audio to the system voice surface, so Portal shows its own hold
     * surface and captures through the WebView; the TV's built-in microphone is
     * reported honestly when it yields no signal.
     */
    private void startVoiceGesture() {
        voiceKeyDown = true;
        voiceRequestId = RemoteVoiceKeyPolicy.newRequestId();
        voiceOverlay.show();
        voiceOverlay.sendKey(RemoteVoiceKeyPolicy.ACTION_KEY_DOWN, voiceRequestId);
    }
    /** Finish the gesture that was started on key-down. */
    private void finishVoiceGesture() {
        voiceKeyDown = false;
        String requestId = voiceRequestId;
        voiceRequestId = null;
        if (requestId != null && voiceOverlay != null) voiceOverlay.sendKey(RemoteVoiceKeyPolicy.ACTION_KEY_UP, requestId);
    }
    private void openVoiceFromAssistant() {
        if (!VoiceAssistantRole.enabled(this)) return;
        if (voiceOverlay == null) refreshVoiceOverlay();
        if (voiceOverlay == null) { showVoiceAssistantUnavailable(); return; }
        voiceAssistHandler.removeCallbacks(assistantVoiceRelease);
        if (voiceKeyDown) finishVoiceGesture();
        startVoiceGesture();
        // The system consumes KEYCODE_VOICE_ASSIST before app key-up dispatch, so
        // the overlay's VAD ends a spoken turn and this bounded release avoids a
        // permanently open listening surface when no speech arrives.
        voiceAssistHandler.postDelayed(assistantVoiceRelease, 20_000L);
    }
    @Override public boolean dispatchKeyEvent(android.view.KeyEvent event) {
        int keyCode = event.getKeyCode();
        if (browser != null && web != null) {
            View f = getCurrentFocus();
            android.util.Log.i("PortalKey", "dispatch key=" + keyCode + " action=" + event.getAction()
                + " src=" + event.getSource() + " focus=" + (f == null ? "null" : f.getClass().getSimpleName())
                + " webFocus=" + web.hasFocus());
        }
        if (voiceOverlay != null && voiceOverlay.isVisible() && (keyCode == android.view.KeyEvent.KEYCODE_BACK || keyCode == android.view.KeyEvent.KEYCODE_ESCAPE)) {
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) dismissVoice();
            return true;
        }
        boolean portalShell = RemoteVoiceKeyPolicy.portalSurface(browser == null, web == null ? null : web.getUrl(), server, BuildConfig.DEBUG);
        boolean portalSurfaceForVoice = voiceOverlay != null && portalShell;
        if (voiceOverlay != null && RemoteVoiceKeyPolicy.consume(keyCode, portalSurfaceForVoice)) {
            if (event.getAction() == android.view.KeyEvent.ACTION_DOWN) {
                if (RemoteVoiceKeyPolicy.shouldStart(voiceKeyDown, keyCode, event.getAction(), event.getRepeatCount(), portalSurfaceForVoice)) {
                    startVoiceGesture();
                }
                return true;
            }
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) {
                if (RemoteVoiceKeyPolicy.shouldFinish(voiceKeyDown, keyCode, event.getAction())) {
                    finishVoiceGesture();
                }
                return true;
            }
            return true;
        }
        // The TV remote sends the Hisense/MediaTek IR voice key (4355). When
        // the Portal voice overlay is unavailable (for example, daily HTTP),
        // guide setup in Portal instead of leaving only the stock pairing toast.
        if (voiceOverlay == null && keyCode == RemoteVoiceKeyPolicy.KEYCODE_IR_VOICE &&
                RemoteVoiceKeyPolicy.consume(keyCode, portalShell)) {
            if (event.getAction() == android.view.KeyEvent.ACTION_DOWN && event.getRepeatCount() == 0) {
                showVoiceAssistantUnavailable();
            }
            return true;
        }
        if (weatherTimePopup != null && weatherTimePopup.isShowing()
                && (event.getKeyCode() == android.view.KeyEvent.KEYCODE_BACK || event.getKeyCode() == android.view.KeyEvent.KEYCODE_ESCAPE)) {
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) {
                if (timerPanelVisible) showWeatherTimePanelRefresh("panel-clock-card");
                else if (weatherCustomizeVisible) {
                    weatherCustomizeVisible = false;
                    showWeatherTimePanelRefresh("panel-customize");
                } else weatherTimePopup.dismiss();
            }
            return true;
        }
        if (event.getKeyCode() == android.view.KeyEvent.KEYCODE_DPAD_UP && homeUpKeyPending) {
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) homeUpKeyPending = false;
            return true;
        }
        if ("Home".equals(state.page) && browser == null
                && event.getKeyCode() == android.view.KeyEvent.KEYCODE_DPAD_UP
                && event.getAction() == android.view.KeyEvent.ACTION_DOWN) {
            View focused = getCurrentFocus();
            Object focusTag = focused == null ? null : focused.getTag();
            if (focusTag instanceof String && homeFirstRowFocusTags.contains((String) focusTag)) {
                homeUpKeyPending = true;
                state.scroll.put("Home", 0);
                if (currentScroll != null) currentScroll.scrollTo(0, 0);
                View homeTab = tabs.get("Home");
                if (homeTab != null) homeTab.requestFocus();
                return true;
            }
        }
        // While an application is open in the WebView, the application owns
        // remote navigation. The WebView delivers an injected D-pad key to the
        // page, but not the physical remote's: Android's framework focus
        // traversal swallows the hardware arrow before the page sees it (the
        // native walk finds no target behind the full-screen web view). Merge
        // the two paths by re-emitting the arrow as the DOM key event the app's
        // spatial navigation already listens for, and consume the original.
        if (browser != null && web != null && arrowKeyName(keyCode) != null) {
            if (event.getAction() != android.view.KeyEvent.ACTION_UP) {
                String key = arrowKeyName(keyCode);
                web.evaluateJavascript("document.dispatchEvent(new KeyboardEvent('keydown',{key:'" + key
                    + "',code:'" + key + "',bubbles:true,cancelable:true}))", null);
                android.util.Log.i("PortalKey", "re-emit arrow " + key);
            }
            return true;
        }
        return super.dispatchKeyEvent(event);
    }

    private static String arrowKeyName(int keyCode) {
        switch (keyCode) {
            case android.view.KeyEvent.KEYCODE_DPAD_UP: return "ArrowUp";
            case android.view.KeyEvent.KEYCODE_DPAD_DOWN: return "ArrowDown";
            case android.view.KeyEvent.KEYCODE_DPAD_LEFT: return "ArrowLeft";
            case android.view.KeyEvent.KEYCODE_DPAD_RIGHT: return "ArrowRight";
            default: return null;
        }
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
            boolean hasDetails = preferences.contains("weather-temperature-c") && preferences.contains("weather-feels-like-c")
                    && preferences.contains("weather-humidity") && preferences.contains("weather-wind-kmh");
            if (hasDetails && successAge >= 0 && successAge < 30 * 60 * 1000L) return;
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
                            .putFloat("weather-temperature-c", (float) result.temperatureC)
                            .putFloat("weather-feels-like-c", (float) result.feelsLikeC)
                            .putFloat("weather-high-c", (float) result.highC).putFloat("weather-low-c", (float) result.lowC)
                            .putInt("weather-humidity", result.humidity).putFloat("weather-wind-kmh", (float) result.windKmh)
                            .putLong("weather-fetched-at-ms", System.currentTimeMillis()).remove("weather-attempted-at-ms").remove("weather-error").apply();
                    applyWeatherVisuals(result.condition);
                    refreshWeatherHeader();
                    refreshOpenWeatherPanel();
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
        refreshOpenWeatherPanel();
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
        if (voiceOverlay != null && voiceOverlay.onPermissionResult(requestCode, grantResults)) return;
        if (requestCode == APP_RECORD_AUDIO_REQUEST) {
            android.webkit.PermissionRequest request = pendingAppAudioPermission;
            pendingAppAudioPermission = null;
            if (request != null) {
                if (grantResults != null && grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
                    request.grant(new String[]{android.webkit.PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                } else request.deny();
            }
            return;
        }
        if (requestCode != WEATHER_LOCATION_PERMISSION_REQUEST) return;
        if (grantResults.length > 0 && grantResults[0] == PackageManager.PERMISSION_GRANTED) {
            preferences.edit().putString("weather-location-mode", "device").remove("weather-attempted-at-ms").remove("weather-error").apply();
            refreshWeather(true);
        } else preferences.edit().putString("weather-error", "Approximate location permission was declined").apply();
        if ("Settings".equals(state.page) && "Preferences".equals(settingsSection)) render(false);
    }
    private void clearWeatherScene() {
        preferences.edit().remove("weather-place").remove("weather-condition").remove("weather-temperature-c")
                .remove("weather-feels-like-c").remove("weather-high-c").remove("weather-low-c").remove("weather-humidity").remove("weather-wind-kmh").remove("weather-fetched-at-ms")
                .remove("weather-attempted-at-ms").remove("weather-error").apply();
        applyWeatherVisuals("");
        refreshWeatherHeader();
        refreshOpenWeatherPanel();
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
        refreshWeatherHeader();
        tabs.get("Inputs").setNextFocusRightId(weatherButton.getId());
        tabs.get("Settings").setNextFocusLeftId(weatherButton.getId());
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
            ensurePortalConnection(false);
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
        View target = "header-weather-time".equals(id) && weatherButton != null ? weatherButton : targets.get(id);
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
    private TextView focusedTitle(String label) {
        TextView title = text(label, 15, TvTheme.TEXT);
        title.setTypeface(Typeface.create("sans-serif-medium", Typeface.NORMAL));
        title.setGravity(Gravity.CENTER_VERTICAL);
        title.setPadding(dp(16), dp(4), dp(14), dp(4)); title.setMaxLines(1);
        title.setEllipsize(TextUtils.TruncateAt.END); title.setAlpha(0f);
        TvTheme.focusTitleTab(title, false);
        title.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        return title;
    }
    private int cardTopInset(int titleHeight) { return titleHeight - dp(4); }
    private TextView addFocusedTitle(FrameLayout tile, String label, int titleHeight) {
        TextView title = focusedTitle(label);
        FrameLayout.LayoutParams params = new FrameLayout.LayoutParams(-2, titleHeight + dp(4), Gravity.TOP | Gravity.LEFT);
        params.leftMargin = -dp(4);
        tile.addView(title, params);
        tile.addOnLayoutChangeListener((view, left, top, right, bottom, oldLeft, oldTop, oldRight, oldBottom) ->
                title.setMaxWidth(Math.max(dp(80), right - left - dp(8))));
        return title;
    }
    private void updateFocusedTitle(TextView title, boolean focused) {
        title.animate().cancel();
        title.setAlpha(focused ? 1f : 0f);
        TvTheme.focusTitleTab(title, focused);
    }
    private View appTile(ResolveInfo app, boolean compact) { return appTile(app, compact, false); }
    private View appTile(ResolveInfo app, boolean compact, boolean moreBelow) {
        String identity = app.activityInfo.packageName;
        String label = tvApplications.label(app);
        FrameLayout tile = new FrameLayout(this); tile.setClipChildren(false); tile.setClipToPadding(false);
        int titleHeight = dp(30);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, TvTheme.SURFACE, false)); card.setClipToOutline(true);
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = cardTopInset(titleHeight);
        tile.addView(card, cardParams);
        ImageView image = new ImageView(this); image.setScaleType(ImageView.ScaleType.CENTER_CROP); image.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
        Drawable banner = tvApplications.artwork(app, getResources());
        image.setImageDrawable(banner);
        card.addView(image, new FrameLayout.LayoutParams(-1, -1));
        View shade = new View(this); shade.setBackground(TvTheme.artworkShade(0x68071322));
        card.addView(shade, new FrameLayout.LayoutParams(-1, -1));
        if (favoriteApps.contains(identity)) {
            ImageView favorite = new ImageView(this); favorite.setImageResource(R.drawable.ic_favorite);
            favorite.setImageTintList(ColorStateList.valueOf(TvTheme.ACCENT)); favorite.setContentDescription("Favorite");
            favorite.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            FrameLayout.LayoutParams favoriteParams = new FrameLayout.LayoutParams(dp(20), dp(20), Gravity.TOP | Gravity.RIGHT); favoriteParams.setMargins(0, dp(8), dp(8), 0);
            card.addView(favorite, favoriteParams);
        }
        TextView name = addFocusedTitle(tile, label, titleHeight);
        TextView downHint = null;
        if (moreBelow) {
            downHint = text("⌄", 22, TvTheme.TEXT); downHint.setGravity(Gravity.CENTER); downHint.setAlpha(0.34f);
            downHint.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            FrameLayout.LayoutParams hintParams = new FrameLayout.LayoutParams(dp(28), dp(24), Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            hintParams.bottomMargin = dp(3); tile.addView(downHint, hintParams); downHint.setVisibility(View.INVISIBLE);
        }
        final TextView scrollHint = downHint;
        remember(tile, "app:" + identity, label + (favoriteApps.contains(identity) ? ", favorite" : "") + ", hold OK for options");
        tile.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        registerFocusHandler(tile, (v, focused) -> {
            TvTheme.focus(card, tile, focused);
            updateFocusedTitle(name, focused);
            if (scrollHint != null) {
                scrollHint.animate().cancel();
                if (focused) {
                    scrollHint.setVisibility(View.VISIBLE); scrollHint.setAlpha(0f); scrollHint.setTranslationY(dp(6));
                    scrollHint.animate().alpha(0.34f).translationY(0).setDuration(180).start();
                } else {
                    scrollHint.setAlpha(0f); scrollHint.setTranslationY(dp(6)); scrollHint.setVisibility(View.INVISIBLE);
                }
            }
            if (focused) state.focused.put(state.page, "app:" + identity);
        });
        tile.setOnLongClickListener(v -> { appOptions(app); return true; });
        tile.setOnKeyListener((v, key, event) -> {
            if (key != android.view.KeyEvent.KEYCODE_MENU) return false;
            if (event.getAction() == android.view.KeyEvent.ACTION_UP) appOptions(app);
            return true;
        });
        tile.setOnClickListener(v -> launchTvApp(app));
        return tile;
    }

    private void launchTvApp(ResolveInfo app) {
        String identity = app.activityInfo.packageName;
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
    }

    void openVoiceApplication(String key) {
        VoiceAssistantPolicy.ApplicationMatch match = new VoiceAssistantPolicy.ApplicationMatch(key);
        for (ResolveInfo app : installedApps()) {
            match.consider(app.activityInfo.packageName, tvApplications.label(app), () -> launchTvApp(app));
        }
        for (JSONObject app : catalogue) {
            String identity = app.optString("scenario");
            if ("portal".equals(identity)) continue;
            match.consider(identity, app.optString("label"), () -> {
                savePosition();
                openApplication(identity);
            });
        }
        if (!match.launchUnique()) notice("No unique app found. Check TV apps and the Portal library.");
    }
    private LauncherHealthPolicy.Health launcherHealth() {
        return LauncherHealthPolicy.evaluate(homeIntegration.selected(), homeIntegration.overrideRequested(),
                homeIntegration.overrideAllowed(), homeIntegration.overrideConnected(),
                preferences.getString("home-override-pause", "none"),
                preferences.getString("process.exit.reason", "unknown"),
                preferences.getLong("process.exit.timestamp_ms", 0), System.currentTimeMillis());
    }

    private void home() {
        LinearLayout body = column(); body.setClipChildren(false); body.setClipToPadding(false);
        LauncherHealthPolicy.Health launcher = launcherHealth();
        if (launcher.alert) {
            TextView warning = text(launcher.label + " · " + launcher.message, 14, TvTheme.TEXT);
            warning.setId(View.generateViewId());
            warning.setFocusable(true); warning.setClickable(true);
            warning.setTag("home-health");
            warning.setContentDescription("Launcher warning, " + launcher.message + ", open Home settings");
            warning.setPadding(dp(18), dp(12), dp(18), dp(12));
            warning.setBackground(TvTheme.surface(this, 0xCC6B3B32, false));
            warning.setOnFocusChangeListener((view, focused) -> {
                warning.setBackground(TvTheme.surface(this, focused ? 0xE0884A3E : 0xCC6B3B32, focused));
                if (focused) state.focused.put("Home", "home-health");
            });
            warning.setOnClickListener(v -> {
                settingsSection = "Home";
                state.focused.put("Settings", "settings-control:override");
                navigate("Settings");
            });
            targets.put("home-health", warning);
            LinearLayout.LayoutParams warningParams = new LinearLayout.LayoutParams(-1, -2);
            warningParams.leftMargin = dp(48); warningParams.rightMargin = dp(48);
            body.addView(warning, warningParams);
        }
        ScrollView viewport = new ScrollView(this); viewport.setFillViewport(false);
        viewport.setVerticalScrollBarEnabled(false); viewport.setClipToPadding(true); viewport.setClipChildren(true);
        LinearLayout grid = column(); grid.setPadding(dp(48), dp(12), dp(48), 0); grid.setClipChildren(false); grid.setClipToPadding(false);
        View topSpacer = new View(this); grid.addView(topSpacer, new LinearLayout.LayoutParams(1, 0));
        List<ResolveInfo> installed = installedApps();
        Map<String, ResolveInfo> byPackage = new LinkedHashMap<>(); for (ResolveInfo app : installed) byPackage.put(app.activityInfo.packageName, app);
        List<String> identities = NavigationState.homeApps(new ArrayList<>(byPackage.keySet()), recentApps, favoriteApps);
        int columns = 5;
        homeFirstRowFocusTags.clear();
        for (int i = 0; i < Math.min(columns, identities.size()); i++) homeFirstRowFocusTags.add("app:" + identities.get(i));
        List<View> cards = new ArrayList<>();
        for (int i = 0; i < identities.size(); i++) cards.add(appTile(byPackage.get(identities.get(i)), true, i + columns < identities.size()));
        if (identities.isEmpty() && !packagesLoaded) {
            for (int i = 0; i < columns; i++) cards.add(appSkeletonTile());
        }
        for (int offset = 0; offset < cards.size(); offset += columns) {
            LinearLayout line = row(); line.setClipChildren(false);
            for (int col = 0; col < columns; col++) {
                int index = offset + col;
                View card = index < cards.size() ? cards.get(index) : new View(this);
                LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, dp(128), 1);
                if (col < columns - 1) lp.rightMargin = dp(16);
                line.addView(card, lp);
                if (index < cards.size()) {
                    if (col > 0) card.setNextFocusLeftId(cards.get(index - 1).getId());
                    if (col + 1 < columns && index + 1 < cards.size()) card.setNextFocusRightId(cards.get(index + 1).getId());
                    if (index >= columns) card.setNextFocusUpId(cards.get(index - columns).getId());
                    if (index + columns < cards.size()) card.setNextFocusDownId(cards.get(index + columns).getId());
                }
            }
            LinearLayout.LayoutParams rp = new LinearLayout.LayoutParams(-1, -2);
            if (offset > 0) rp.topMargin = dp(14);
            grid.addView(line, rp);
        }
        viewport.addView(grid, new ScrollView.LayoutParams(-1, -2));
        LinearLayout.LayoutParams viewportParams = new LinearLayout.LayoutParams(-1, 0, 1);
        viewportParams.bottomMargin = dp(48);
        body.addView(viewport, viewportParams);
        pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
        viewport.setOnScrollChangeListener((view, x, y, oldX, oldY) -> state.scroll.put("Home", y));
        viewport.addOnLayoutChangeListener((view, left, top, right, bottom, oldLeft, oldTop, oldRight, oldBottom) -> {
            if (viewport.getChildCount() == 0) return;
            LinearLayout.LayoutParams spacer = (LinearLayout.LayoutParams) topSpacer.getLayoutParams();
            int firstRowHeight = grid.getChildCount() > 1 ? grid.getChildAt(1).getHeight() : 0;
            int wantedHeight = Math.max(0, viewport.getHeight() - grid.getPaddingTop() - grid.getPaddingBottom() - firstRowHeight);
            if (spacer.height != wantedHeight) { spacer.height = wantedHeight; topSpacer.setLayoutParams(spacer); }
            int scrollY = state.scroll.getOrDefault("Home", 0);
            if (scrollY > 0) viewport.scrollTo(0, scrollY);
        });
        for (int i = 0; i < Math.min(columns, cards.size()); i++) {
            View firstRowCard = cards.get(i);
            firstRowCard.setNextFocusUpId(tabs.get("Home").getId());
            addFocusHandler(firstRowCard, (view, focused) -> {
                if (focused && viewport.getScrollY() > 0) {
                    state.scroll.put("Home", 0);
                    viewport.scrollTo(0, 0);
                }
            });
        }
        if (identities.isEmpty()) { if (!retainTabFocus) tabs.get("Home").requestFocus(); }
        else {
            String remembered = state.focused.get("Home");
            for (int i = 0; i < Math.min(columns, identities.size()); i++) {
                if (("app:" + identities.get(i)).equals(remembered)) { state.scroll.put("Home", 0); break; }
            }
            restoreFocus("app:" + identities.get(0));
        }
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
        LinearLayout rows = column(); rows.setPadding(dp(48), dp(14), dp(48), dp(14));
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
        grid(body, cards, 5, 128); pageHost.addView(body, new FrameLayout.LayoutParams(-1, -1));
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
        else if (catalogueRefreshing || (staleCatalogue && catalogueFailures == 0)) status = "Refreshing Portal library…";
        else if (catalogueFailures > 0) status = "Reconnecting to Portal… · showing saved apps";
        else if (matches.isEmpty()) status = "No matches";
        else status = (server.startsWith("http://") ? "Home LAN · unencrypted fallback · " : "Secure Portal · ") + "Connected";
        librarySummary = text(status, 14, TvTheme.SECONDARY); librarySummary.setPadding(dp(3), dp(12), 0, dp(9)); body.addView(librarySummary);
        int restoredIndex = -1;
        for (int i = 0; i < matches.size(); i++) if (("experience:" + matches.get(i).optString("scenario")).equals(state.focused.get(LIBRARY))) restoredIndex = i;
        boolean showCatalogueSkeleton = !catalogueLoaded && catalogueError == null && matches.isEmpty();
        if (showCatalogueSkeleton) {
            List<View> placeholders = new ArrayList<>();
            for (int i = 0; i < 6; i++) placeholders.add(experienceSkeletonTile());
            grid(body, placeholders, 3, 108);
        } else grid(body, matches.size(), index -> experienceTile(matches.get(index)), 3, 132,
                new CatalogueWindow(matches.size(), restoredIndex), search);
        LinearLayout footer = row();
        TextView retry = TvTheme.action(this, server.isEmpty() ? "Find Portal" : "Refresh", () -> { beginDiscovery(); if (!server.isEmpty()) { cancelRequest(); catalogueError = null; refreshCatalogue(); } });
        footer.addView(retry, new LinearLayout.LayoutParams(-2, dp(36)));
        TextView connectionSettings = TvTheme.action(this, "Connection", () -> navigate("Settings"));
        LinearLayout.LayoutParams csp = new LinearLayout.LayoutParams(-2, dp(36)); csp.leftMargin = dp(10); footer.addView(connectionSettings, csp);
        if (catalogueError != null && !server.isEmpty()) {
            TextView login = TvTheme.action(this, "Open Portal", () -> openWeb(withDisplayParam(server), true)); LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(-2, dp(36)); lp.leftMargin = dp(12); footer.addView(login, lp);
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
        int titleHeight = dp(30);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, 0xB817293C, false));
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = cardTopInset(titleHeight); tile.addView(card, cardParams);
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
        int titleHeight = dp(30);
        FrameLayout card = new FrameLayout(this); card.setBackground(TvTheme.surface(this, TvTheme.SURFACE, false)); card.setClipToOutline(true);
        FrameLayout.LayoutParams cardParams = new FrameLayout.LayoutParams(-1, -1); cardParams.topMargin = cardTopInset(titleHeight); tile.addView(card, cardParams);
        TextView letter = text(label.isEmpty() ? "V" : label.substring(0, 1).toUpperCase(Locale.ROOT), 38, TvTheme.ACCENT);
        letter.setGravity(Gravity.CENTER); letter.setBackgroundColor(0xFF15293A); letter.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO); card.addView(letter, new FrameLayout.LayoutParams(-1, -1));
        ImageView image = new ImageView(this); image.setScaleType(ImageView.ScaleType.CENTER_CROP); image.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO); card.addView(image, new FrameLayout.LayoutParams(-1, -1));
        if ("web-console".equals(identity)) { image.setImageResource(R.drawable.aquila); letter.setVisibility(View.GONE); }
        String icon = app.optString("iconPath");
        if (!icon.isEmpty()) artwork.load(connection, icon, bitmap -> { if (!destroyed && pages.get(LIBRARY) == owner && client == connection) { image.setImageBitmap(bitmap); image.setScaleType(bitmap.getWidth() <= bitmap.getHeight() * 1.25f ? ImageView.ScaleType.CENTER_INSIDE : ImageView.ScaleType.CENTER_CROP); letter.setVisibility(View.GONE); } });
        View shade = new View(this); shade.setBackground(TvTheme.artworkShade(0x9A071322));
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
        TextView title = addFocusedTitle(tile, label, titleHeight);
        String accessibleStatus = availability;
        if (android.os.Build.VERSION.SDK_INT >= 30 && !availability.isEmpty()) accessibleStatus = "";
        else if (availability.isEmpty()) accessibleStatus = app.optString("description");
        remember(tile, "experience:" + identity, (running ? "Open " : "") + label
                + (favoriteExperiences.contains(identity) ? ", favorite" : "")
                + (accessibleStatus.isEmpty() ? "" : ", " + accessibleStatus));
        tile.setBackgroundColor(android.graphics.Color.TRANSPARENT);
        registerFocusHandler(tile, (view, focused) -> {
            TvTheme.focus(card, tile, focused);
            updateFocusedTitle(title, focused);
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
        if ("portal".equals(identity)) {
            new AlertDialog.Builder(this).setTitle(label).setMessage("This app is not running.").setNegativeButton("Close", null).show();
            return;
        }
        // Open should feel like one action: start a stopped app immediately
        // when the secure operator connection is ready, or ask for the one
        // missing prerequisite instead of leaving a dead end.
        if (client.secure()) {
            requestAppAction(identity, "start", true);
            return;
        }
        new AlertDialog.Builder(this).setTitle(label)
                .setMessage("This app is not running. Connect Portal over trusted HTTPS to start it from the TV.")
                .setPositiveButton("Portal settings", (d, w) -> {
                    settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); navigate("Settings");
                })
                .setNegativeButton("Cancel", null)
                .show();
    }
    private void requestAppAction(String identity, String action, boolean openAfter) {
        PortalClient connection = client;
        if (!connection.secure()) { showAppManagementRequiresSecure(); return; }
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
    private void ensurePortalConnection(boolean force) {
        if (destroyed || !activityResumed || browser != null) return;
        if (server.isEmpty()) {
            if (!discovering) beginDiscovery();
            return;
        }
        // A saved cleartext fallback is upgraded automatically when the same
        // host exposes HTTPS, and by discovery when the port or address moved.
        // Keep the saved library visible until the secure catalogue probe
        // confirms the new route.
        if (server.startsWith("http://")) {
            long now = android.os.SystemClock.elapsedRealtime();
            if (!discovering && (lastSecureUpgradeAt == 0 || now - lastSecureUpgradeAt >= 30_000L)) {
                String secure = PortalOrigin.secureSameAuthority(server);
                if (!secure.isEmpty()) {
                    lastSecureUpgradeAt = now;
                    boolean fallback = preferences.getBoolean("allow-home-http", false);
                    cancelRequest();
                    fetchCatalogue(new PortalClient(secure, fallback), true);
                    return;
                }
            }
            if (discovering) return;
            if (lastSecureDiscoveryAt == 0 || now - lastSecureDiscoveryAt >= 30_000L) {
                lastSecureDiscoveryAt = now;
                beginDiscovery();
                return;
            }
        }
        long age = catalogueCheckedAt == 0 ? Long.MAX_VALUE : android.os.SystemClock.elapsedRealtime() - catalogueCheckedAt;
        boolean stale = catalogueError != null || !catalogueLoaded || age >= 60_000L;
        if (force || stale) refreshCatalogue();
    }
    private void scheduleConnectionRetry() {
        connectionHandler.removeCallbacks(connectionRetry);
        if (destroyed || !activityResumed) return;
        long delay = Math.min(30_000L, 1_500L << Math.min(catalogueFailures, 4));
        connectionHandler.postDelayed(connectionRetry, delay);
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
            boolean fallback = preferences.getBoolean("allow-home-http", false);
            if (matches.isEmpty() && fallback && server.startsWith("http://")) for (String origin : origins) if (PortalOrigin.sameLocalFallback(paired, origin)) matches.add(origin);
            if (matches.isEmpty() && server.isEmpty()) {
                List<String> secure = new ArrayList<>();
                for (String origin : origins) if (origin.startsWith("https://")) secure.add(origin);
                if (secure.size() == 1) matches.add(secure.get(0));
                else if (secure.isEmpty() && fallback) for (String origin : origins) if (origin.startsWith("http://")) matches.add(origin);
            }
            if (browser == null && matches.size() == 1 && !server.equals(matches.get(0))) {
                cancelRequest(); fetchCatalogue(new PortalClient(matches.get(0), fallback), true);
            } else if (browser == null && server.startsWith("http://")) {
                refreshCatalogue();
            } else if (browser == null && LIBRARY.equals(state.page) && server.isEmpty() && librarySummary != null) {
                librarySummary.setText(discoveryStatus);
            }
            if (browser == null && "Settings".equals(state.page) && !(getCurrentFocus() instanceof EditText)) { savePosition(); render(false); }
            if (server.isEmpty() && matches.isEmpty() && origins.isEmpty()) connectionHandler.postDelayed(connectionRetry, 10_000L);
        });
    }
    private void selectPortal(String origin, boolean home) {
        if (!server.equals(origin)) {
            cancelRequest(); server = origin; client = new PortalClient(origin, preferences.getBoolean("allow-home-http", false));
            refreshVoiceOverlay();
            catalogue.clear(); catalogueLoaded = false; staleCatalogue = false; catalogueError = null;
            dirtyPages.add(LIBRARY); catalogueCheckedAt = 0;
            preferences.edit().putString("server", origin).apply(); loadCachedCatalogue();
        }
        if (home) preferences.edit().putString("home-server", origin).apply();
    }
    private void refreshCatalogue() { if (!catalogueRefreshing && !server.isEmpty()) fetchCatalogue(client, false); }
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
                    catalogueFailures = 0; connectionHandler.removeCallbacks(connectionRetry);
                    if (adopt) selectPortal(connection.origin, true);
                    boolean changed = !catalogueLoaded || staleCatalogue || catalogueError != null || !payload.equals(cataloguePayload);
                    savePosition(); catalogue.clear(); catalogue.addAll(apps); catalogueLoaded = true; staleCatalogue = false; catalogueError = null;
                    cataloguePayload = payload;
                    preferences.edit().putString("catalogue-origin", connection.origin).putString("catalogue", payload).apply();
                    if (changed) {
                        dirtyPages.add(LIBRARY);
                        if (LIBRARY.equals(state.page) && browser == null) showPage(false);
                        else android.os.Looper.myQueue().addIdleHandler(() -> { if (!destroyed) prewarmPage(LIBRARY); return false; });
                        if ("Settings".equals(state.page) && "Portal".equals(settingsSection)) { dirtyPages.add("Settings"); showPage(false); }
                    }
                });
            } catch (Exception error) {
                String message = failure(error);
                runOnUiThread(() -> {
                    if (destroyed || generation != requestVersion) return;
                    catalogueRefreshing = false; catalogueCheckedAt = android.os.SystemClock.elapsedRealtime();
                    catalogueFailures++;
                    if (adopt) {
                        discoveryStatus = "The discovered connection could not be verified. Keeping your saved connection.";
                        if (server.startsWith("http://") && connection.origin.startsWith("https://")) {
                            lastSecureDiscoveryAt = android.os.SystemClock.elapsedRealtime();
                            connectionHandler.post(() -> { if (!destroyed && activityResumed) { refreshCatalogue(); beginDiscovery(); } });
                        }
                    } else {
                        staleCatalogue = catalogueLoaded;
                        catalogueError = catalogueFailures >= 2 ? message : null;
                    }
                    dirtyPages.add(LIBRARY);
                    if (LIBRARY.equals(state.page) && browser == null && !(getCurrentFocus() instanceof EditText)) showPage(false);
                    else if ("Settings".equals(state.page) && "Portal".equals(settingsSection)) { dirtyPages.add("Settings"); showPage(false); }
                    scheduleConnectionRetry();
                });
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
            LauncherHealthPolicy.Health health = launcherHealth();
            settingsStatus(body, health.label, health.alert ? 0xFFFFB4AB : active ? TvTheme.ACCENT : TvTheme.SECONDARY);
            if (!health.message.isEmpty()) settingsStatus(body, health.message, TvTheme.SECONDARY);
            String pauseReason = preferences.getString("home-override-pause", "");
            String recovery = active && !health.alert ? "" : HomeOverrideRecoveryPolicy.message(pauseReason);
            if (!recovery.isEmpty() && !recovery.equals(health.message)) settingsStatus(body, recovery, TvTheme.SECONDARY);
            String exitReason = preferences.getString("process.exit.reason", "unknown");
            long exitAt = preferences.getLong("process.exit.timestamp_ms", 0);
            if (LauncherHealthPolicy.recentCrash(exitReason, exitAt, System.currentTimeMillis())) {
                String crashClass = preferences.getString("process.crash.class", "none");
                String stackHash = preferences.getString("process.crash.stack_hash", "none");
                settingsStatus(body, "Last process exit: " + exitReason + " · " + crashClass + " · signature " + stackHash, TvTheme.SECONDARY);
            }
            if (homeIntegration.overrideRequested() && homeIntegration.overrideAllowed() && !homeIntegration.overrideConnected()) {
                settingsStatus(body, "Android has not connected the Home service. Open Accessibility to reconnect it.", TvTheme.SECONDARY);
            }
            if (homeIntegration.previousAvailable()) {
                boolean overrideConnected = homeIntegration.overrideRequested() && homeIntegration.overrideConnected();
                settingsAction(body, "override", overrideConnected ? "Pause override" : homeIntegration.overrideRequested() ? "Reconnect override" : "Enable override", overrideConnected ? "Open Google TV" : "Vrooli Home", () -> {
                    try { if (overrideConnected) homeIntegration.openPrevious(); else homeIntegration.enableOverride(); }
                    catch (Exception ignored) { notice("Open Android Home or accessibility settings."); }
                });
                if (homeIntegration.overrideRequested() && !overrideConnected) settingsAction(body, "pause-disconnected", "Pause override", "Open Google TV", () -> {
                    try { homeIntegration.openPrevious(); }
                    catch (Exception ignored) { notice("Open Android Home settings."); }
                });
            }
            settingsAction(body, "default-home", "Default Home app", "Android settings", () -> { try { homeIntegration.chooseHome(); } catch (Exception ignored) { notice("Open Android default app settings."); } });
            settingsAction(body, "accessibility", "Accessibility", "Android service settings", () -> { try { homeIntegration.openAccessibilitySettings(); } catch (Exception ignored) { notice("Open Android accessibility settings."); } });
        } else if ("Portal".equals(section)) {
            String status = server.isEmpty() ? "Not configured"
                    : catalogueError != null ? "Unavailable"
                    : catalogueLoaded && !staleCatalogue ? "Connected"
                    : catalogueLoaded && catalogueFailures > 0 ? "Reconnecting…"
                    : "Connecting…";
            settingsStatus(body, status, "Connected".equals(status) ? TvTheme.ACCENT : TvTheme.SECONDARY);
            settingsStatus(body, ApplicationActionPolicy.managementGuidance(!server.isEmpty(), client.secure(), client.signedIn()), TvTheme.SECONDARY);
            settingsAction(body, "address", "Portal address", server.isEmpty() ? "Not set" : server, this::editPortalAddress);
            boolean assistantAvailable = VoiceAssistantRole.available(this);
            boolean assistantEnabled = VoiceAssistantRole.enabled(this) && VoiceAssistantRole.assistActivityEnabled(this);
            boolean assistantHeld = VoiceAssistantRole.held(this);
            String assistantStatus = VoiceAssistantPolicy.status(assistantAvailable, assistantEnabled, assistantHeld);
            LinearLayout assistantRow = row(); assistantRow.setPadding(dp(18), dp(12), dp(18), dp(12));
            LinearLayout assistantLabels = column(); assistantLabels.addView(text("Assistant button", 17, TvTheme.TEXT));
            TextView assistantDetail = text(assistantStatus, 13, TvTheme.SECONDARY); assistantDetail.setPadding(0, dp(5), 0, 0); assistantLabels.addView(assistantDetail);
            assistantRow.addView(assistantLabels, new LinearLayout.LayoutParams(0, -2, 1));
            Switch assistantToggle = new Switch(this);
            assistantToggle.setChecked(assistantEnabled && assistantHeld);
            assistantToggle.setFocusable(false); assistantToggle.setClickable(false); assistantToggle.setImportantForAccessibility(View.IMPORTANT_FOR_ACCESSIBILITY_NO);
            assistantRow.addView(assistantToggle);
            remember(assistantRow, "settings-control:assistant-button", "Assistant button, " + assistantStatus);
            assistantRow.setOnClickListener(view -> toggleAssistantButton());
            settingsRow(body, assistantRow);
            settingsAction(body, "voice-remote", "Voice remote", "Pair the Bluetooth remote for the assistant button", this::showVoiceRemoteSetup);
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
            settingsAction(body, "background-style", "Background style", livingBackgroundEnabled() ? "Living nature scene" : "Static seasonal wallpaper", () -> {
                preferences.edit().putString("background-style", livingBackgroundEnabled() ? "static" : "scene").apply();
                applyBackgroundStyle();
                render(false);
            });
            settingsAction(body, "wallpaper-season", "Scene season", labels[selected], () -> {
                int next = (selectedIndex + 1) % choices.length;
                preferences.edit().putString("wallpaper-season", choices[next]).apply();
                applyAmbientScene(staticSceneImage);
                livingScene.setScene(selectedSeason(), preferences.getString("weather-condition", ""));
                render(false);
            });
            boolean iconEnabled = preferences.getBoolean("weather-icon-enabled", true);
            settingsAction(body, "weather-icon", "Weather and temperature", iconEnabled ? "Shown in the header on every page" : "Weather hidden · clock remains available", () -> {
                preferences.edit().putBoolean("weather-icon-enabled", !iconEnabled).apply();
                refreshWeatherHeader();
                render(false);
            });
            String iconStyle = preferences.getString("weather-icon-style", "condition");
            settingsAction(body, "weather-icon-style", "Weather icon style",
                    "cloud".equals(iconStyle) ? "Simple cloud" : "sun".equals(iconStyle) ? "Fixed sun" : "Current conditions", () -> {
                        cycleWeatherIconStyle();
                        refreshWeatherHeader();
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
        refreshVoiceOverlay();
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
        Uri debugVoice = intent == null ? null : intent.getData();
        if (BuildConfig.DEBUG && debugVoice != null && "vrooli-portal".equals(debugVoice.getScheme()) &&
                "connect".equals(debugVoice.getHost()) && debugVoice.getQueryParameter("voice") != null) {
            // Debug voice intents drive the same down/up gesture as the remote
            // key. They must not dismiss an open surface before delivering the
            // gesture, otherwise up cannot collapse hold into the sidebar.
            handleDebugVoice(debugVoice.getQueryParameter("voice"));
            return;
        }
        if (voiceOverlay != null && voiceOverlay.isVisible()) dismissVoice();
        if (BuildConfig.HOME_ENABLED && intent != null && HomeOverrideService.SETTINGS_ACTION.equals(intent.getAction())) {
            cancelRequest(); closeWeb(false); settingsSection = "Home";
            String focus = homeIntegration.overrideRequested() ? "settings-control:override" : "settings-control:default-home";
            state.focused.put("Settings", focus); navigate("Settings"); return;
        }
        if (intent != null && VoiceAssistantPolicy.ACTION_OPEN.equals(intent.getAction())) {
            openVoiceFromAssistant();
            return;
        }
        if (isHomeIntent(intent)) {
            savePosition(); cancelRequest(); closeWeb(false); state.systemHome(); showPage(false); refreshTvApps(); HomeOverrideService.homeArrived(); return;
        }
        Uri uri = intent == null ? null : intent.getData();
        if (uri != null && "vrooli-portal".equals(uri.getScheme()) && "home".equals(uri.getHost())) {
            String action = uri.getQueryParameter("action");
            cancelRequest(); closeWeb(false); settingsSection = "Home";
            state.focused.put("Settings", "settings-control:override");
            try {
                if ("pause".equals(action)) { homeIntegration.pauseOverride(); return; }
                if ("resume".equals(action)) { homeIntegration.enableOverride(false); return; }
            } catch (Exception ignored) { notice("Open Android Home settings to review the launcher."); }
            navigate("Settings");
            return;
        }
        if (uri != null && "vrooli-portal".equals(uri.getScheme()) && "connect".equals(uri.getHost())) {
            closeWeb(false); savePosition(); cancelRequest(); connectionDraft = uri.getQueryParameter("server"); settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); navigate("Settings");
        }
    }
    private void handleDebugVoice(String action) {
        if (voiceOverlay == null) refreshVoiceOverlay();
        if (voiceOverlay == null) { notice("Voice overlay unavailable"); return; }
        if (RemoteVoiceKeyPolicy.ACTION_LEGACY_PRESS.equals(action)) {
            voiceOverlay.show();
            voiceOverlay.sendKey(RemoteVoiceKeyPolicy.ACTION_LEGACY_PRESS, RemoteVoiceKeyPolicy.newRequestId());
        } else if (RemoteVoiceKeyPolicy.ACTION_KEY_DOWN.equals(action)) {
            if (!voiceKeyDown) startVoiceGesture();
        } else if (RemoteVoiceKeyPolicy.ACTION_KEY_UP.equals(action)) {
            if (voiceKeyDown) finishVoiceGesture();
        } else if ("dismiss".equals(action)) {
            dismissVoice();
        }
    }
    private boolean isHomeIntent(Intent intent) {
        return BuildConfig.HOME_ENABLED && intent != null && Intent.ACTION_MAIN.equals(intent.getAction()) &&
            (intent.hasCategory(Intent.CATEGORY_HOME) || (intent.getComponent() != null && "com.vrooli.portal.tv.HomeActivity".equals(intent.getComponent().getClassName())));
    }
    private void showAppManagementRequiresSecure() {
        if (voiceRemoteDialog != null && voiceRemoteDialog.isShowing()) return;
        voiceRemoteDialog = new AlertDialog.Builder(this)
                .setTitle("Portal connection")
                .setMessage("Connect Portal over trusted HTTPS to start apps from this TV.")
                .setPositiveButton("Portal settings", (dialog, which) -> {
                    settingsSection = "Portal"; state.focused.put("Settings", "settings-category:Portal"); navigate("Settings");
                })
                .setNegativeButton("Close", null)
                .create();
        voiceRemoteDialog.show();
    }
    private void openApplication(String identity) {
        cancelRequest();
        state.appOpened();
        final int generation = ++requestVersion; final PortalClient connection = client;
        showLoading("Opening app…", () -> { cancelRequest(); closeWeb(false); });
        pending = network.submit(() -> {
            try {
                JSONObject request = new JSONObject(); request.put("scenario", identity); request.put("useGateway", true);
                String address = withDisplayParam(new URI(connection.origin + "/").resolve(connection.rpc("ResolveApplication", request).getString("url")).toString());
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
        if (livingScene != null) livingScene.setAnimationEnabled(false);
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
    // Portal's shared 10-foot layer activates from a `display=tv` signal; the TV
    // shell is the authoritative source for every WebView it opens, so append it
    // to both resolved app URLs and the Portal origin.
    private static String withDisplayParam(String address) {
        if (address == null || address.isEmpty()) return address;
        return Uri.parse(address).buildUpon().appendQueryParameter("display", "tv").build().toString();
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
        final WebView owner = web;
        web.setWebChromeClient(new WebChromeClient() {
            @Override public void onPermissionRequest(android.webkit.PermissionRequest request) {
                if (request == null) return;
                String origin = request.getOrigin() == null ? null : request.getOrigin().toString();
                // Grant only audio capture, only to the exact HTTPS origin this
                // shell loaded, so a scenario's own voice control can capture the
                // microphone while every other WebView permission stays denied.
                if (owner != web
                        || !WebViewAudioPermissionPolicy.isAudioCaptureRequest(request.getResources())
                        || !WebViewAudioPermissionPolicy.allowsAudioCapture(origin, owner.getUrl(), BuildConfig.DEBUG)) {
                    request.deny();
                    return;
                }
                if (checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED) {
                    request.grant(new String[]{android.webkit.PermissionRequest.RESOURCE_AUDIO_CAPTURE});
                    return;
                }
                if (pendingAppAudioPermission != null) pendingAppAudioPermission.deny();
                pendingAppAudioPermission = request;
                requestPermissions(new String[]{Manifest.permission.RECORD_AUDIO}, APP_RECORD_AUDIO_REQUEST);
            }

            @Override public void onPermissionRequestCanceled(android.webkit.PermissionRequest request) {
                if (pendingAppAudioPermission == request) pendingAppAudioPermission = null;
            }
        });
        web.loadUrl(address);
    }
    private void closeWeb(boolean retrySignIn) {
        if (browser == null) return;
        boolean retry = retrySignIn && webIsSignIn;
        if (web != null && !server.isEmpty()) client.setCookie(CookieManager.getInstance().getCookie(server));
        state.appReturned();
        destroyWeb(); root.removeView(browser); browser = null; openingPanel = null; openingCaption = null; openingCancel = null; shell.setVisibility(View.VISIBLE); webIsSignIn = false;
        if (livingScene != null) livingScene.setAnimationEnabled(activityResumed);
        restoreFocus(LIBRARY.equals(state.page) ? "experience:web-console" : "library");
        UiTimings.surface(state.page, false, false);
        if (retry && LIBRARY.equals(state.page)) { catalogueError = null; refreshCatalogue(); }
    }
    private void destroyWeb() { if (pendingAppAudioPermission != null) { pendingAppAudioPermission.deny(); pendingAppAudioPermission = null; } if (web != null) { WebView previous = web; web = null; previous.stopLoading(); if (previous.getParent() instanceof ViewGroup) ((ViewGroup) previous.getParent()).removeView(previous); previous.destroy(); } }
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
        if (voiceOverlay != null && voiceOverlay.isVisible()) { dismissVoice(); return; }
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
        activityResumed = false; connectionHandler.removeCallbacks(connectionRetry); persistTimerState();
        if (preferences != null) preferences.edit().putBoolean("launcher.foreground", false)
                .putLong("launcher.last_paused_at_ms", System.currentTimeMillis()).apply();
        if (timeReceiverRegistered) { unregisterReceiver(timeChanged); timeReceiverRegistered = false; }
        if (livingScene != null) livingScene.setAnimationEnabled(false);
        savePosition(); if (web != null) web.onPause(); super.onPause();
    }
    @Override protected void onResume() {
        super.onResume();
        if (livingScene != null) livingScene.setAnimationEnabled(true);
        activityResumed = true; deliverTimerCompletion();
        if (timerRunning) { weatherTimeHandler.removeCallbacks(weatherTimeTick); weatherTimeHandler.postDelayed(weatherTimeTick, 1000); }
        if (preferences != null) preferences.edit().putBoolean("launcher.foreground", true)
                .putLong("launcher.last_resumed_at_ms", System.currentTimeMillis()).apply();
        refreshTimeWash(); refreshSceneForCurrentTime(); refreshWeather(false);
        if (!timeReceiverRegistered) {
            IntentFilter filter = new IntentFilter(Intent.ACTION_TIME_TICK);
            filter.addAction(Intent.ACTION_TIME_CHANGED); filter.addAction(Intent.ACTION_TIMEZONE_CHANGED);
            if (android.os.Build.VERSION.SDK_INT >= 33) registerReceiver(timeChanged, filter, android.content.Context.RECEIVER_NOT_EXPORTED);
            else registerReceiver(timeChanged, filter);
            timeReceiverRegistered = true;
        }
        connectionHandler.removeCallbacks(connectionRetry);
        if (browser == null && activityResumed) connectionHandler.post(connectionRetry);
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
    @Override protected void onStop() {
        if (weatherTimePopup != null && weatherTimePopup.isShowing()) weatherTimePopup.dismiss();
        if (voiceOverlay != null && voiceOverlay.isVisible()) dismissVoice();
        super.onStop();
    }
    @Override protected void onDestroy() {
        destroyed = true; persistTimerState(); weatherTimeHandler.removeCallbacksAndMessages(null); voiceAssistHandler.removeCallbacksAndMessages(null); connectionHandler.removeCallbacksAndMessages(null);
        if (weatherTimePopup != null && weatherTimePopup.isShowing()) weatherTimePopup.dismiss();
        cancelWeatherRequest(); discovery.stop(); cancelRequest(); network.shutdownNow(); packageWorker.shutdownNow(); weatherWorker.shutdownNow(); artwork.close(); if (voiceOverlay != null) { voiceOverlay.destroy(); voiceOverlay = null; } destroyWeb(); super.onDestroy();
    }
}
