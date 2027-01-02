package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	downloadhttp "landing-page-business-suite-api/handlers/delivery"
	"landing-page-business-suite-api/internal/commerce"
	"landing-page-business-suite-api/internal/delivery"
)

// downloadAdminDependencies is the production composition boundary for delivery HTTP transport.
func downloadAdminDependencies(hosting *delivery.Service, plans *commerce.PlanService) downloadhttp.AdminDependencies {
	return downloadhttp.AdminDependencies{
		BundleKey: plans.BundleKey, SettingsSnapshot: hosting.SettingsSnapshot, SaveSettings: hosting.SaveSettings,
		TestConnection: hosting.TestConnection, ValidateStorage: hosting.ValidateStorage,
		ListArtifacts: hosting.ListArtifacts, ListArtifactsByApp: hosting.ListArtifactsByApp,
		PresignUpload: hosting.PresignUpload, CommitArtifact: hosting.CommitArtifact, GetArtifact: hosting.GetArtifact,
		PresignGetArtifact: hosting.PresignGetArtifact, DecodeJSON: decodeJSONBody, PathInt64: getPathParamInt64,
		WriteSuccessData: writeJSONSuccessData, WriteSuccessSimple: writeJSONSuccessSimple, WriteError: writeJSONError,
		WriteValidation: writeJSONStatus,
	}
}

func downloadAdminAssetDependencies(downloads *delivery.CatalogService, hosting *delivery.Service, plans *commerce.PlanService) downloadhttp.AdminDependencies {
	deps := downloadAdminDependencies(hosting, plans)
	deps.PromoteChannel = downloads.PromoteChannel
	deps.GetChannelHead = downloads.GetChannelHead
	deps.SetChannelHalt = downloads.SetChannelHalt
	deps.RecoverChannel = downloads.RecoverChannel
	return deps
}

func componentRegistrationDependencies(downloads *delivery.CatalogService, hosting *delivery.Service, plans *commerce.PlanService) downloadhttp.ComponentRegistrationDependencies {
	return downloadhttp.ComponentRegistrationDependencies{
		BundleKey: plans.BundleKey, GetArtifact: hosting.GetArtifact,
		UpsertAsset: func(ctx context.Context, asset delivery.Asset) (*delivery.Asset, error) {
			return downloads.UpsertAsset(ctx, asset)
		},
		SaveAppRelease: downloads.SaveAppRelease,
		DecodeJSON:     decodeJSONBody, WriteError: writeJSONError, WriteData: writeJSONSuccessData,
	}
}

// appListDependencies is the production composition of the list of apps.
func appListDependencies(downloads *delivery.CatalogService, hosting *delivery.Service, plans *commerce.PlanService) downloadhttp.AppListDependencies {
	return downloadhttp.AppListDependencies{
		BundleKey: plans.BundleKey, Catalog: downloads, Storage: hosting, Now: time.Now,
		PublicKey: func() ([]byte, error) {
			return os.ReadFile(filepath.Join(os.Getenv("VROOLI_ROOT"), "install", "vrooli-release.pub"))
		},
	}
}
