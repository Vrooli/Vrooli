package inference

import (
	"context"
	"net/http"
	"testing"

	"ai-gateway/internal/providers"
	"github.com/stretchr/testify/require"
)

func TestBindPrivacyConsentAcceptsReceiptOrReference(t *testing.T) {
	for _, tc := range []struct {
		name, header, value, want string
	}{
		{name: "receipt", header: "X-Vrooli-AI-Consent-Grant", value: "opaque-receipt", want: "opaque-receipt"},
		{name: "reference", header: PrivacyConsentReferenceHeader, value: "privacy-consent:grant-id", want: "privacy-consent:grant-id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := make(http.Header)
			headers.Set(tc.header, tc.value)
			ctx, err := bindPrivacyConsent(context.Background(), headers)
			require.NoError(t, err)
			require.Equal(t, tc.want, providers.PrivacyConsent(ctx))
		})
	}
}

func TestBindPrivacyConsentRejectsAmbiguousHeaders(t *testing.T) {
	headers := make(http.Header)
	headers.Set("X-Vrooli-AI-Consent-Grant", "receipt")
	headers.Set(PrivacyConsentReferenceHeader, "privacy-consent:grant-id")
	_, err := bindPrivacyConsent(context.Background(), headers)
	require.Error(t, err)
}
