package delivery

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestDeliveryFailureResponses(t *testing.T) {
	private := errors.New("open /home/private/source: permission denied")
	for _, tc := range []struct {
		body   string
		cause  error
		status int
		code   string
	}{
		{"{} {}", nil, 400, "invalid_request"},
		{"", nil, 400, "invalid_request"},
		{"{}", invalidDelivery("Choose an approved version."), 422, "invalid_delivery"},
		{"{}", errConflict, 409, "delivery_conflict"},
		{"{}", private, 500, "delivery_failed"},
		{"{}", errors.Join(errRollback, private), 500, "rollback_failed"},
	} {
		t.Run(tc.code, func(t *testing.T) {
			response := httptest.NewRecorder()
			handler(func(context.Context, request) (*receipt, error) {
				require.NotNil(t, tc.cause, "malformed request should never reach delivery")
				return nil, tc.cause
			})(response, httptest.NewRequest("POST", "/api/v1/delivery", strings.NewReader(tc.body)))
			require.Equal(t, tc.status, response.Code)
			require.NotContains(t, response.Body.String(), "/home/private")
			require.Contains(t, response.Body.String(), `"code":"`+tc.code+`"`)
		})
	}
}

func TestCancelledRequestCannotPublish(t *testing.T) {
	r := httptest.NewRequest("POST", "/api/v1/delivery", strings.NewReader("{}"))
	ctx, cancel := context.WithCancel(r.Context())
	cancel()
	handler(func(context.Context, request) (*receipt, error) {
		t.Fatal("cancelled delivery reached the installer")
		return nil, nil
	})(httptest.NewRecorder(), r.WithContext(ctx))
}

func TestApprovalNeverInheritsCallerArtworkOrDescription(t *testing.T) {
	q := request{Icon: "draft", Dark: "draft-dark", Description: "draft", Name: "draft"}
	require.ErrorContains(t, q.useApproved([]byte(`{"name":"Guide only"}`)), "Approve a new version")
	require.NoError(t, q.useApproved([]byte(`{"approvedIcon":"approved","name":"Studio"}`)))
	require.Equal(t, request{Icon: "approved", Name: "Studio"}, q)
}
