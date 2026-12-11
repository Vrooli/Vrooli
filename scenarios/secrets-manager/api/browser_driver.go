package main

import (
	"context"
	"sync"
	"time"

	"github.com/vrooli/api-core/discovery"
	"github.com/vrooli/api-core/protectedbrowser"
)

// browserDriverBinding is the only driver state retained by Secrets Manager.
// The driver session and observed document binding are intentionally opaque to
// callers and are never placed in workflow or HTTP state.
type browserDriverBinding struct {
	client    *protectedbrowser.Client
	driver    protectedbrowser.Session
	document  protectedbrowser.Document
	selectors map[string]string
}

type browserDriverExecutor struct {
	mu         sync.Mutex
	bindings   map[string]browserDriverBinding
	resolveURL func(context.Context, string, string) (string, error)
}

const protectedBrowserCleanupTimeout = 30 * time.Second

func newBrowserDriverExecutor() *browserDriverExecutor {
	return &browserDriverExecutor{
		bindings:   make(map[string]browserDriverBinding),
		resolveURL: discovery.ResolveScenarioURL,
	}
}

// Prepare creates a fresh driver lease, navigates it to the caller-authorized
// target, and records only the driver's observed document binding. The caller's
// document ID is never used as an authority.
func (e *browserDriverExecutor) Prepare(ctx context.Context, session browserSession, input browserUseInput) (string, error) {
	if e.resolveURL == nil {
		return "", errBrowserExecutorFailed
	}
	endpoint, err := e.resolveURL(ctx, "browser-automation-studio", "PLAYWRIGHT_DRIVER_PORT")
	if err != nil {
		return "", errBrowserExecutorFailed
	}
	client, err := protectedbrowser.New(endpoint)
	if err != nil {
		return "", errBrowserExecutorFailed
	}
	driver, err := client.Open(ctx, session.Expires)
	if err != nil {
		return "", errBrowserExecutorFailed
	}

	cleanup := func() {
		// Preparation cleanup must still run when the request context was
		// canceled. The driver client has its own bounded request timeout.
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), protectedBrowserCleanupTimeout)
		defer cancel()
		_ = client.Close(cleanupCtx, driver)
	}

	document, err := client.Navigate(ctx, driver, input.TargetURL)
	if err != nil || document.Origin != session.Origin || document.DocumentID == "" {
		cleanup()
		return "", errBrowserExecutorFailed
	}

	selectors := make(map[string]string, len(input.Selectors))
	for name, selector := range input.Selectors {
		selectors[name] = selector
	}
	e.mu.Lock()
	if e.bindings == nil {
		e.bindings = make(map[string]browserDriverBinding)
	}
	e.bindings[session.ID] = browserDriverBinding{
		client: client, driver: driver, document: document, selectors: selectors,
	}
	e.mu.Unlock()
	return document.DocumentID, nil
}

func (e *browserDriverExecutor) Fill(ctx context.Context, session browserSession, fields map[string]string) error {
	binding, ok := e.binding(session.ID)
	if !ok || session.DocumentID == "" || binding.document.DocumentID != session.DocumentID || binding.document.Origin != session.Origin {
		return errBrowserExecutorFailed
	}
	request := make([]protectedbrowser.Field, 0, len(fields))
	for name, value := range fields {
		selector, ok := binding.selectors[name]
		if !ok {
			return errBrowserExecutorFailed
		}
		request = append(request, protectedbrowser.Field{Name: name, Selector: selector, Value: value})
	}
	if err := binding.client.Fill(ctx, binding.driver, binding.document, request); err != nil {
		return errBrowserExecutorFailed
	}
	return nil
}

func (e *browserDriverExecutor) Clear(ctx context.Context, session browserSession, fields []string) error {
	binding, ok := e.binding(session.ID)
	if !ok || session.DocumentID == "" || binding.document.DocumentID != session.DocumentID || binding.document.Origin != session.Origin {
		return errBrowserExecutorFailed
	}
	request := make([]protectedbrowser.Field, 0, len(fields))
	for _, name := range fields {
		selector, ok := binding.selectors[name]
		if !ok {
			return errBrowserExecutorFailed
		}
		request = append(request, protectedbrowser.Field{Name: name, Selector: selector})
	}
	if err := binding.client.Clear(ctx, binding.driver, binding.document, request); err != nil {
		return errBrowserExecutorFailed
	}
	return nil
}

func (e *browserDriverExecutor) Submit(ctx context.Context, session browserSession) protectedbrowser.Submission {
	binding, ok := e.binding(session.ID)
	if !ok || binding.document.DocumentID != session.DocumentID || binding.document.Origin != session.Origin || session.SubmitSelector == "" {
		return protectedbrowser.SubmissionRefused
	}
	return binding.client.Submit(ctx, binding.driver, binding.document, session.SubmitSelector)
}

func (e *browserDriverExecutor) Confirm(ctx context.Context, session browserSession) protectedbrowser.Confirmation {
	binding, ok := e.binding(session.ID)
	if !ok || binding.document.Origin != session.Origin || session.SuccessSelector == "" {
		return protectedbrowser.ConfirmationUncertain
	}
	return binding.client.Confirm(ctx, binding.driver, session.Origin, session.SuccessSelector)
}

func (e *browserDriverExecutor) Close(ctx context.Context, session browserSession) error {
	binding, ok := e.binding(session.ID)
	if !ok {
		return nil
	}
	if err := binding.client.Close(ctx, binding.driver); err != nil {
		return errBrowserExecutorFailed
	}
	e.mu.Lock()
	delete(e.bindings, session.ID)
	e.mu.Unlock()
	return nil
}

func (e *browserDriverExecutor) binding(sessionID string) (browserDriverBinding, bool) {
	e.mu.Lock()
	binding, ok := e.bindings[sessionID]
	e.mu.Unlock()
	return binding, ok
}
