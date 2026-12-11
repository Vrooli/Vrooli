package baseurl

import (
	"strings"
	"testing"
)

func TestNormalizeHTTPServiceBaseURL(t *testing.T) {
	got, err := Normalize(" https://search.example.test/service/// ")
	if err != nil || got != "https://search.example.test/service" {
		t.Fatalf("normalized=%q err=%v", got, err)
	}
}

func TestNormalizeRejectsUnsafeOrUnsupportedEndpointsWithoutEcho(t *testing.T) {
	for _, value := range []string{
		"relative/path", "ftp://search.example.test", "http://user:secret@search.example.test",
		"https://search.example.test/?token=private", "https://search.example.test/#private", "http:///missing-host",
	} {
		t.Run(value, func(t *testing.T) {
			got, err := Normalize(value)
			if err == nil || got != "" {
				t.Fatalf("normalized=%q err=%v", got, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatalf("validation error exposed endpoint contents: %v", err)
			}
		})
	}
}
