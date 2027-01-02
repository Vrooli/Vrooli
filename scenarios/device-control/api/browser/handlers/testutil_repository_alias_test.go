package handlers

import "github.com/vrooli/vrooli/scenarios/device-control/api/browser/internal/testutil/databasemocks"

type MockRepository = databasemocks.MockRepository

func NewMockRepository() *MockRepository {
	return databasemocks.NewMockRepository()
}
