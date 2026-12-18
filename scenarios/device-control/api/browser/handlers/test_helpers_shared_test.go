package handlers

import (
	"github.com/sirupsen/logrus"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/hubmocks"
)

type MockHub = hubmocks.Hub

func NewMockHub() *MockHub { return hubmocks.New() }

// createTestHandler supplies isolated services for handler tests.
func createTestHandler() (*Handler, *MockCatalogService, *MockExecutionService, *MockRepository, *MockHub, *MockStorage) {
	repo := NewMockRepository()
	hub := NewMockHub()
	catalogSvc := NewMockCatalogService()
	execSvc := NewMockExecutionService()
	storageMock := NewMockStorage()
	log := logrus.New()
	log.SetLevel(logrus.ErrorLevel)

	handler := &Handler{
		catalogService:   catalogSvc,
		executionService: execSvc,
		repo:             repo,
		wsHub:            hub,
		storage:          storageMock,
		log:              log,
	}

	return handler, catalogSvc, execSvc, repo, hub, storageMock
}
