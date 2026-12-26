package googleauth

import "testing"

func TestProfileCallbackAndCustodyRules(t *testing.T) {
	web := Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "credential-ref", ClientSecretVersion: "v1", RedirectURI: "https://mail.example.test/oauth/callback"}
	desktop := Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:48123/oauth/callback"}
	tests := []struct {
		name    string
		profile Profile
		valid   bool
	}{
		{"web https", web, true},
		{"web loopback", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "http://localhost:8080/callback"}, true},
		{"desktop loopback", desktop, true},
		{"desktop ipv6 loopback", Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://[::1]:1234/callback"}, true},
		{"web insecure remote", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "http://example.test/callback"}, false},
		{"host suffix spoof", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "http://localhost.evil.test/callback"}, false},
		{"desktop remote", Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://192.0.2.1:1234/callback"}, false},
		{"desktop hostname", Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://localhost:1234/callback"}, false},
		{"desktop no port", Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1/callback"}, false},
		{"desktop zero port", Profile{Kind: DesktopClient, ClientID: "client", RedirectURI: "http://127.0.0.1:0/callback"}, false},
		{"port out of range", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test:65536/callback"}, false},
		{"credentials in uri", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://user@example.test/callback"}, false},
		{"query injection", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback?next=evil"}, false},
		{"fragment", Profile{Kind: WebClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: "https://example.test/callback#x"}, false},
		{"missing secret reference", Profile{Kind: WebClient, ClientID: "client", RedirectURI: "https://example.test/callback"}, false},
		{"desktop confidential secret", Profile{Kind: DesktopClient, ClientID: "client", ClientSecretRef: "ref", ClientSecretVersion: "v1", RedirectURI: desktop.RedirectURI}, false},
		{"missing client", Profile{Kind: DesktopClient, RedirectURI: desktop.RedirectURI}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.profile.Validate() == nil; got != tc.valid {
				t.Fatalf("valid = %v; want %v", got, tc.valid)
			}
		})
	}
}
