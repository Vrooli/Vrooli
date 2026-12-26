package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

type fixtureHooks struct {
	validate    func(*http.Request) error
	getData     func() (interface{}, error)
	validateErr func(error) error
}

func installFixtureHooks(t *testing.T, hooks fixtureHooks) {
	t.Helper()
	previousValidate, previousGetData, previousValidateErr := validateFunc, getDataFunc, validateErrFunc
	validateFunc = hooks.validate
	getDataFunc = hooks.getData
	validateErrFunc = hooks.validateErr
	t.Cleanup(func() {
		validateFunc, getDataFunc, validateErrFunc = previousValidate, previousGetData, previousValidateErr
	})
}

func TestScannerHandlerFixtures(t *testing.T) {
	noError := func(*http.Request) error { return nil }
	noDataError := func() (interface{}, error) { return nil, nil }
	passValidation := func(err error) error { return err }
	serverError := func() (interface{}, error) { return nil, errors.New("storage unavailable") }

	cases := []struct {
		name     string
		method   string
		handler  http.HandlerFunc
		hooks    fixtureHooks
		status   int
		response map[string]string
	}{
		{name: "status from variable", method: http.MethodGet, handler: handleWithVariable, status: http.StatusOK, response: map[string]string{"ok": "true"}},
		{name: "status from function", method: http.MethodGet, handler: handleWithFunction, status: http.StatusNotFound, response: map[string]string{"error": "not found"}},
		{name: "conditional post", method: http.MethodPost, handler: handleConditional, status: http.StatusCreated, response: map[string]string{"status": "ok"}},
		{name: "conditional get", method: http.MethodGet, handler: handleConditional, status: http.StatusOK, response: map[string]string{"status": "ok"}},
		{name: "switch post", method: http.MethodPost, handler: handleSwitch, status: http.StatusCreated},
		{name: "switch delete", method: http.MethodDelete, handler: handleSwitch, status: http.StatusNoContent},
		{name: "switch default", method: http.MethodGet, handler: handleSwitch, status: http.StatusOK},
		{name: "custom error fixture", method: http.MethodGet, handler: handleCustomError, status: http.StatusOK, response: map[string]string{"error": "something went wrong"}},
		{name: "validation error selects bad request", method: http.MethodPost, handler: handleMultipleStatuses, hooks: fixtureHooks{validate: func(*http.Request) error { return errors.New("validation") }, getData: noDataError, validateErr: passValidation}, status: http.StatusBadRequest, response: map[string]string{"error": "validation"}},
		{name: "other error selects server error", method: http.MethodPost, handler: handleMultipleStatuses, hooks: fixtureHooks{validate: func(*http.Request) error { return errors.New("storage unavailable") }, getData: noDataError, validateErr: passValidation}, status: http.StatusInternalServerError, response: map[string]string{"error": "storage unavailable"}},
		{name: "multiple statuses success path", method: http.MethodGet, handler: handleMultipleStatuses, hooks: fixtureHooks{validate: noError, getData: noDataError, validateErr: passValidation}, status: http.StatusOK},
		{name: "different error name", method: http.MethodGet, handler: handleDifferentErrorName, hooks: fixtureHooks{validate: func(*http.Request) error { return errors.New("validation failed") }, getData: noDataError, validateErr: passValidation}, status: http.StatusOK, response: map[string]string{"error": "validation failed"}},
		{name: "different error name success", method: http.MethodGet, handler: handleDifferentErrorName, hooks: fixtureHooks{validate: noError, getData: noDataError, validateErr: passValidation}, status: http.StatusOK},
		{name: "nested validation error", method: http.MethodGet, handler: handleNestedErrors, hooks: fixtureHooks{validate: noError, getData: serverError, validateErr: func(error) error { return errors.New("invalid data") }}, status: http.StatusOK, response: map[string]string{"error": "invalid data"}},
		{name: "nested validation accepts error", method: http.MethodGet, handler: handleNestedErrors, hooks: fixtureHooks{validate: noError, getData: serverError, validateErr: func(error) error { return nil }}, status: http.StatusOK},
		{name: "nested no data error", method: http.MethodGet, handler: handleNestedErrors, hooks: fixtureHooks{validate: noError, getData: noDataError, validateErr: passValidation}, status: http.StatusOK},
		{name: "commented error", method: http.MethodGet, handler: handleCommentedError, status: http.StatusOK, response: map[string]string{"status": "ok"}},
		{name: "error word in message", method: http.MethodGet, handler: handleErrorString, status: http.StatusOK, response: map[string]string{"message": "No error occurred"}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			installFixtureHooks(t, tc.hooks)
			response := httptest.NewRecorder()
			tc.handler(response, httptest.NewRequest(tc.method, "/fixture", nil))
			if response.Code != tc.status {
				t.Fatalf("status mismatch: got %d, want %d; body=%s", response.Code, tc.status, response.Body.String())
			}
			if tc.response == nil {
				if response.Body.Len() != 0 {
					t.Fatalf("unexpected response body %s", response.Body.String())
				}
				return
			}
			var actual map[string]string
			if err := json.Unmarshal(response.Body.Bytes(), &actual); err != nil {
				t.Fatalf("decode response body: %v", err)
			}
			if !reflect.DeepEqual(actual, tc.response) {
				t.Fatalf("response mismatch: got %#v, want %#v", actual, tc.response)
			}
		})
	}
}
