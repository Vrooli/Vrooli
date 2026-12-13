package buildinfo

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func TestSelfRebuildLocksAcquireWorkflowBeforeInstall(t *testing.T) {
	var order []string
	releaseWorkflow := func() { order = append(order, "release-workflow") }
	releaseInstall := func() { order = append(order, "release-install") }
	workflow := func(context.Context, string) (func(), error) {
		order = append(order, "workflow")
		return releaseWorkflow, nil
	}
	install := func(context.Context, string) (func(), error) {
		order = append(order, "install")
		return releaseInstall, nil
	}

	releaseOuter, releaseInner, err := acquireSelfRebuildLocksWith(context.Background(), "/runtime/bin/vrooli", true, workflow, install)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"workflow", "install"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("lock acquisition order = %v, want %v", order, want)
	}
	releaseInner()
	releaseOuter()
	if want := []string{"workflow", "install", "release-install", "release-workflow"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("lock release order = %v, want %v", order, want)
	}
}

func TestSelfRebuildDoesNotTakeInstallLockWhileWorkflowIsBusy(t *testing.T) {
	blocked := errors.New("workflow wait canceled")
	installCalled := false
	workflow := func(context.Context, string) (func(), error) { return nil, blocked }
	install := func(context.Context, string) (func(), error) {
		installCalled = true
		return func() {}, nil
	}
	_, _, err := acquireSelfRebuildLocksWith(context.Background(), "/runtime/bin/vrooli", true, workflow, install)
	if !errors.Is(err, blocked) {
		t.Fatalf("workflow failure = %v, want %v", err, blocked)
	}
	if installCalled {
		t.Fatal("self-rebuild acquired the binary install lock before the root workflow fence")
	}
}

func TestConcurrentSelfRebuildWaitsForRootWorkflowBeforeInstall(t *testing.T) {
	enteredWorkflow := make(chan struct{})
	allowWorkflow := make(chan struct{})
	installCalled := make(chan struct{}, 1)
	workflow := func(ctx context.Context, _ string) (func(), error) {
		close(enteredWorkflow)
		select {
		case <-allowWorkflow:
			return func() {}, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	install := func(context.Context, string) (func(), error) {
		installCalled <- struct{}{}
		return func() {}, nil
	}
	type result struct {
		releaseWorkflow func()
		releaseInstall  func()
		err             error
	}
	done := make(chan result, 1)
	go func() {
		workflowRelease, installRelease, err := acquireSelfRebuildLocksWith(context.Background(), "/runtime/bin/vrooli", true, workflow, install)
		done <- result{releaseWorkflow: workflowRelease, releaseInstall: installRelease, err: err}
	}()
	<-enteredWorkflow
	select {
	case <-installCalled:
		t.Fatal("concurrent self-rebuild entered binary installation while root workflow was held")
	default:
	}
	close(allowWorkflow)
	acquired := <-done
	if acquired.err != nil {
		t.Fatal(acquired.err)
	}
	select {
	case <-installCalled:
	default:
		t.Fatal("self-rebuild did not enter installation after workflow admission")
	}
	acquired.releaseInstall()
	acquired.releaseWorkflow()
}

func TestNonRootSelfRebuildDoesNotAcquireRootWorkflow(t *testing.T) {
	var order []string
	workflow := func(context.Context, string) (func(), error) {
		order = append(order, "workflow")
		return func() {}, nil
	}
	install := func(context.Context, string) (func(), error) {
		order = append(order, "install")
		return func() {}, nil
	}
	_, releaseInstall, err := acquireSelfRebuildLocksWith(context.Background(), "/tmp/scenario-cli", false, workflow, install)
	if err != nil {
		t.Fatal(err)
	}
	releaseInstall()
	if want := []string{"install"}; !reflect.DeepEqual(order, want) {
		t.Fatalf("non-root lock path = %v, want %v", order, want)
	}
}
