package sessionprofile

import (
	"context"
	"strings"
	"testing"

	coredb "github.com/vrooli/api-core/database"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/services/session-profile/persistence"
)

func TestValidateExecutionHeaderGrant(t *testing.T) {
	const local = "http://127.0.0.1:8123"
	const marker = "X-Vrooli-Test-Mode"
	const lease = "X-Vrooli-Test-Lease-ID"
	ctx := t.Context()
	grant := map[string]string{marker: "1", lease: "test-lease"}
	route := func(id string, allowed bool) context.Context {
		return coredb.WithTestModeRequest(ctx, id, func(context.Context) bool { return allowed })
	}
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		origin  string
		headers map[string]string
		allow   bool
	}{
		{"exact delegated application", ctx, local, grant, true},
		{"scoped test owner", route("test-lease", true), local, grant, true},
		{"no implicit scope", route("test-lease", true), local, nil, false},
		{"foreign lease", route("other", true), local, grant, false},
		{"untrusted owner", route("test-lease", false), local, grant, false},
		{"unbound owner", coredb.WithTestMode(ctx), local, grant, false},
		{"missing lease", ctx, local, map[string]string{marker: "1"}, false},
		{"missing marker", ctx, local, map[string]string{lease: "test-lease"}, false},
		{"invalid lease", ctx, local, map[string]string{marker: "1", lease: "broken lease"}, false},
		{"nonlocal application", ctx, "https://example.org", grant, false},
		{"ambient header", ctx, "", map[string]string{"X-Probe": "private"}, false},
		{"credential scope", ctx, "https://example.org/", map[string]string{"Authorization": "private"}, true},
		{"browser controlled", ctx, local, map[string]string{"Origin": "private"}, false},
		{"duplicate", ctx, local, map[string]string{"X-Probe": "one", "x-probe": "private"}, false},
		{"invalid name", ctx, local, map[string]string{"x probe": "private"}, false},
		{"invalid value", ctx, local, map[string]string{"X-Probe": "private\x00"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := &persistence.BrowserProfile{ExtraHeaders: tc.headers}
			if tc.origin != "" {
				profile.HeaderOrigins = []string{tc.origin}
			}
			err := ValidateHeaderScope(tc.ctx, profile)
			if (err == nil) != tc.allow || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected admission: %v", err)
			}
		})
	}
}

// =============================================================================
// ValidateBrowserProfile Tests
// =============================================================================

func assertProfileValidation(t *testing.T, err error, wantError bool, wantSubstring string) {
	t.Helper()
	if !wantError {
		if err != nil {
			t.Errorf("unexpected validation error: %v", err)
		}
		return
	}
	if err == nil {
		t.Fatal("expected validation error")
	}
	if wantSubstring != "" && !strings.Contains(err.Error(), wantSubstring) {
		t.Errorf("error %q does not contain %q", err, wantSubstring)
	}
}

func TestValidateBrowserProfile_NilProfile(t *testing.T) {
	t.Parallel()

	err := ValidateBrowserProfile(nil)
	if err != nil {
		t.Errorf("expected nil error for nil profile, got: %v", err)
	}
}

func TestValidateBrowserProfile_EmptyProfile(t *testing.T) {
	t.Parallel()

	err := ValidateBrowserProfile(&persistence.BrowserProfile{})
	if err != nil {
		t.Errorf("expected nil error for empty profile, got: %v", err)
	}
}

func TestValidateBrowserProfile_Preset(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		preset    string
		wantErr   bool
		errSubstr string
		category  string
	}{
		// Valid presets
		{"empty_preset", "", false, "", "valid"},
		{"stealth_preset", "stealth", false, "", "valid"},
		{"balanced_preset", "balanced", false, "", "valid"},
		{"fast_preset", "fast", false, "", "valid"},
		{"none_preset", "none", false, "", "valid"},

		// Invalid presets
		{"invalid_preset", "invalid", true, "invalid preset", "error"},
		{"case_sensitive", "Stealth", true, "invalid preset", "error"},
		{"numeric_preset", "123", true, "invalid preset", "error"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{Preset: tc.preset}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_Fingerprint_ViewportWidth(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		width     int
		wantErr   bool
		errSubstr string
		category  string
	}{
		// Boundary values
		{"below_min", -1, true, "viewport_width", "boundary"},
		{"at_min", 0, false, "", "boundary"},
		{"above_min", 1, false, "", "boundary"},
		{"below_max", 7679, false, "", "boundary"},
		{"at_max", 7680, false, "", "boundary"},
		{"above_max", 7681, true, "viewport_width", "boundary"},

		// Common values
		{"common_1920", 1920, false, "", "valid"},
		{"common_1280", 1280, false, "", "valid"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Fingerprint: &persistence.FingerprintSettings{
					ViewportWidth: tc.width,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_Fingerprint_ViewportHeight(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		height    int
		wantErr   bool
		errSubstr string
	}{
		// Boundary values
		{"below_min", -1, true, "viewport_height"},
		{"at_min", 0, false, ""},
		{"at_max", 4320, false, ""},
		{"above_max", 4321, true, "viewport_height"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Fingerprint: &persistence.FingerprintSettings{
					ViewportHeight: tc.height,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_Fingerprint_DeviceScaleFactor(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		factor  float64
		wantErr bool
	}{
		{"below_min", -0.1, true},
		{"at_min", 0, false},
		{"common_1", 1, false},
		{"common_2", 2, false},
		{"at_max", 5, false},
		{"above_max", 5.1, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Fingerprint: &persistence.FingerprintSettings{
					DeviceScaleFactor: tc.factor,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Fingerprint_Geolocation(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		lat       float64
		lon       float64
		wantErr   bool
		errSubstr string
	}{
		// Valid coordinates
		{"origin", 0, 0, false, ""},
		{"nyc", 40.7128, -74.0060, false, ""},
		{"sydney", -33.8688, 151.2093, false, ""},

		// Latitude boundaries
		{"lat_at_min", -90, 0, false, ""},
		{"lat_below_min", -90.1, 0, true, "latitude"},
		{"lat_at_max", 90, 0, false, ""},
		{"lat_above_max", 90.1, 0, true, "latitude"},

		// Longitude boundaries
		{"lon_at_min", 0, -180, false, ""},
		{"lon_below_min", 0, -180.1, true, "longitude"},
		{"lon_at_max", 0, 180, false, ""},
		{"lon_above_max", 0, 180.1, true, "longitude"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Fingerprint: &persistence.FingerprintSettings{
					Latitude:  tc.lat,
					Longitude: tc.lon,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_Fingerprint_ColorScheme(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		scheme  string
		wantErr bool
	}{
		{"empty", "", false},
		{"light", "light", false},
		{"dark", "dark", false},
		{"no_preference", "no-preference", false},
		{"invalid", "auto", true},
		{"case_sensitive", "Light", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Fingerprint: &persistence.FingerprintSettings{
					ColorScheme: tc.scheme,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Behavior_TypingDelay(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		min       int
		max       int
		wantErr   bool
		errSubstr string
	}{
		// Valid ranges
		{"zero_both", 0, 0, false, ""},
		{"normal_range", 50, 150, false, ""},
		{"same_values", 100, 100, false, ""},

		// Boundary tests
		{"max_at_limit", 0, 5000, false, ""},
		{"max_over_limit", 0, 5001, true, "typing_delay_max"},
		{"min_negative", -1, 100, true, "typing_delay_min"},

		// Min > Max (only invalid when max > 0)
		{"min_exceeds_max", 200, 100, true, "cannot exceed"},
		{"min_exceeds_zero_max", 100, 0, false, ""}, // Zero max means "no max"
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Behavior: &persistence.BehaviorSettings{
					TypingDelayMin: tc.min,
					TypingDelayMax: tc.max,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_Behavior_TypingPasteThreshold(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		threshold int
		wantErr   bool
	}{
		{"always_paste", -1, false}, // -1 = always paste
		{"always_type", 0, false},   // 0 = always type
		{"threshold_100", 100, false},
		{"at_max", 10000, false},
		{"below_min", -2, true},
		{"above_max", 10001, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Behavior: &persistence.BehaviorSettings{
					TypingPasteThreshold: tc.threshold,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Behavior_MouseMovementStyle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		style   string
		wantErr bool
	}{
		{"empty", "", false},
		{"linear", "linear", false},
		{"bezier", "bezier", false},
		{"natural", "natural", false},
		{"invalid", "random", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Behavior: &persistence.BehaviorSettings{
					MouseMovementStyle: tc.style,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Behavior_ScrollStyle(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		style   string
		wantErr bool
	}{
		{"empty", "", false},
		{"smooth", "smooth", false},
		{"stepped", "stepped", false},
		{"invalid", "instant", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Behavior: &persistence.BehaviorSettings{
					ScrollStyle: tc.style,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Behavior_MicroPauseFrequency(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		freq    float64
		wantErr bool
	}{
		{"at_min", 0, false},
		{"mid_range", 0.5, false},
		{"at_max", 1, false},
		{"below_min", -0.1, true},
		{"above_max", 1.1, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				Behavior: &persistence.BehaviorSettings{
					MicroPauseFrequency: tc.freq,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_AntiDetection_AdBlockingMode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		mode    string
		wantErr bool
	}{
		{"empty", "", false},
		{"none", "none", false},
		{"ads_only", "ads_only", false},
		{"ads_and_tracking", "ads_and_tracking", false},
		{"invalid", "full", true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{
				AntiDetection: &persistence.AntiDetectionSettings{
					AdBlockingMode: tc.mode,
				},
			}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, "")
		})
	}
}

func TestValidateBrowserProfile_Proxy(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		proxy     *persistence.ProxySettings
		wantErr   bool
		errSubstr string
	}{
		{
			"nil_proxy",
			nil,
			false,
			"",
		},
		{
			"disabled_with_server",
			&persistence.ProxySettings{Enabled: false, Server: "http://proxy.example.com"},
			false,
			"",
		},
		{
			"enabled_no_server",
			&persistence.ProxySettings{Enabled: true, Server: ""},
			true,
			"proxy server is required",
		},
		{
			"enabled_http_proxy",
			&persistence.ProxySettings{Enabled: true, Server: "http://proxy.example.com:8080"},
			false,
			"",
		},
		{
			"enabled_https_proxy",
			&persistence.ProxySettings{Enabled: true, Server: "https://proxy.example.com:8080"},
			false,
			"",
		},
		{
			"enabled_socks5_proxy",
			&persistence.ProxySettings{Enabled: true, Server: "socks5://proxy.example.com:1080"},
			false,
			"",
		},
		{
			"invalid_protocol",
			&persistence.ProxySettings{Enabled: true, Server: "ftp://proxy.example.com"},
			true,
			"must start with http://",
		},
		{
			"no_protocol",
			&persistence.ProxySettings{Enabled: true, Server: "proxy.example.com:8080"},
			true,
			"must start with http://",
		},
		{
			"password_without_username",
			&persistence.ProxySettings{Enabled: true, Server: "http://proxy.example.com", Password: "secret"},
			true,
			"username is required when password is set",
		},
		{
			"username_with_password",
			&persistence.ProxySettings{Enabled: true, Server: "http://proxy.example.com", Username: "user", Password: "secret"},
			false,
			"",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{Proxy: tc.proxy}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

func TestValidateBrowserProfile_ExtraHeaders(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		headers   map[string]string
		wantErr   bool
		errSubstr string
	}{
		{
			"nil_headers",
			nil,
			false,
			"",
		},
		{
			"empty_headers",
			map[string]string{},
			false,
			"",
		},
		{
			"valid_custom_header",
			map[string]string{"X-Custom": "value"},
			false,
			"",
		},
		{
			"blocked_host",
			map[string]string{"Host": "evil.com"},
			true,
			"cannot be set",
		},
		{
			"blocked_host_lowercase",
			map[string]string{"host": "evil.com"},
			true,
			"cannot be set",
		},
		{
			"blocked_content_length",
			map[string]string{"Content-Length": "100"},
			true,
			"cannot be set",
		},
		{
			"blocked_cookie",
			map[string]string{"Cookie": "session=abc"},
			true,
			"cannot be set",
		},
		{
			"multiple_with_one_blocked",
			map[string]string{"X-Valid": "ok", "Host": "bad"},
			true,
			"cannot be set",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			bp := &persistence.BrowserProfile{ExtraHeaders: tc.headers, HeaderOrigins: []string{"https://example.com"}}
			assertProfileValidation(t, ValidateBrowserProfile(bp), tc.wantErr, tc.errSubstr)
		})
	}
}

// =============================================================================
// ValidateHistorySettings Tests
// =============================================================================

func TestValidateHistorySettings_Nil(t *testing.T) {
	t.Parallel()

	err := ValidateHistorySettings(nil)
	if err != nil {
		t.Errorf("expected nil error for nil settings, got: %v", err)
	}
}

func TestValidateHistorySettings_MaxEntries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		entries   int
		wantErr   bool
		errSubstr string
	}{
		{"below_min", -1, true, "max_entries"},
		{"at_min", 0, false, ""},
		{"common_value", 100, false, ""},
		{"at_max", 10000, false, ""},
		{"above_max", 10001, true, "max_entries"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			settings := &persistence.HistorySettings{MaxEntries: tc.entries}
			err := ValidateHistorySettings(settings)

			if tc.wantErr {
				if err == nil {
					t.Error("expected error")
					return
				}
				if !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("expected error containing %q, got: %v", tc.errSubstr, err)
				}
			} else if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

func TestValidateHistorySettings_RetentionDays(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		days      int
		wantErr   bool
		errSubstr string
	}{
		{"below_min", -1, true, "retention_days"},
		{"at_min", 0, false, ""},
		{"one_year", 365, false, ""},
		{"at_max_10_years", 3650, false, ""},
		{"above_max", 3651, true, "retention_days"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			settings := &persistence.HistorySettings{RetentionDays: tc.days}
			err := ValidateHistorySettings(settings)

			if tc.wantErr {
				if err == nil {
					t.Error("expected error")
					return
				}
				if !strings.Contains(err.Error(), tc.errSubstr) {
					t.Errorf("expected error containing %q, got: %v", tc.errSubstr, err)
				}
			} else if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}
