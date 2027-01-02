package server

import (
	"context"
	"errors"
	"testing"
	"time"

	"deployment-manager/releases"
	instancev1 "github.com/vrooli/vrooli/packages/proto/gen/go/compute-manager/v1/instance"
)

func TestComputeManagerRechecksBeforeCreatingResources(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name                  string
		auth                  releases.ComputeAuthorization
		expected, exists      bool
		acquireErr, enrollErr error
	}{
		{"missing approval", nil, false, false, releases.ErrComputeApproval, releases.ErrComputeApproval},
		{"expired during readback", func(context.Context) error { return errors.New("expired") }, false, false, releases.ErrComputeApproval, releases.ErrComputeApproval},
		{"owner lost saved receipt", func(context.Context) error { return nil }, true, false, releases.ErrCloudAcquireAmbiguous, releases.ErrCloudEnrollmentAmbiguous},
		{"read existing without new authority", nil, true, true, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture, now := newAcquireCMFixture()
			if tc.exists {
				fixture.acquireReceipt = approvedAcquireReceipt("stable-acquire", "cm-fixture-1", now)
				fixture.receipt = fixture.acquireReceipt
				fixture.enrollment = readyOrPendingEnrollment("stable-enrollment", instancev1.EnrollmentState_ENROLLMENT_STATE_READY, "bridge-fixture-1")
				fixture.instance.BridgeMachineId = "bridge-fixture-1"
			}
			srv := acquireCMServer(t, fixture)
			defer srv.Close()
			owner := &cloudComputeLifecycle{tokens: testComputeTokens(), resolve: func(context.Context) (string, error) { return srv.URL, nil }, client: srv.Client(), now: func() time.Time { return now }}
			req := approvedAcquireRequest("stable-acquire")
			req.AuthorizationCheck, req.ReceiptExpected = tc.auth, tc.expected
			acq, err := owner.AcquireCloudCompute(ctx, req)
			if !errors.Is(err, tc.acquireErr) || (acq != nil) != tc.exists || fixture.acquireCalls != 0 {
				t.Fatalf("acquired=%v err=%v calls=%d", acq, err, fixture.acquireCalls)
			}
			enroll, err := owner.EnrollCloudCompute(ctx, releases.CloudEnrollmentRequest{
				AuthorizationCheck: tc.auth, ReceiptExpected: tc.expected, IdempotencyKey: "stable-enrollment", AcquisitionIdempotencyKey: req.IdempotencyKey, InstanceID: "cm-fixture-1",
			})
			if !errors.Is(err, tc.enrollErr) || (enroll != nil) != tc.exists || fixture.enrollCalls != 0 || fixture.enrollmentReads != 1 {
				t.Fatalf("enrolled=%v err=%v calls=%d reads=%d", enroll, err, fixture.enrollCalls, fixture.enrollmentReads)
			}
		})
	}
}
