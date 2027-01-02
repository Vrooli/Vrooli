package main

import (
	facets "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/facets/facets_v1connect"
	forest "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/forest/forest_v1connect"
	journal "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/journal/journal_v1connect"
	recall "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/recall/recall_v1connect"
	scopes "github.com/vrooli/vrooli/packages/proto/gen/go/vrooli-memory/v1/scopes/scopesv1connect"
)

func personalBrowserOperation(path string) bool {
	switch path {
	case "/health", "/api/v1/health",
		journal.JournalServiceRememberProcedure, journal.JournalServiceAppendEntryProcedure,
		journal.JournalServiceGetEntryProcedure, journal.JournalServiceListEntriesProcedure, journal.JournalServiceListClassificationNoticesProcedure,
		recall.RecallServiceRecallProcedure, recall.RecallServiceWakeProcedure, recall.RecallServiceZoomProcedure, recall.RecallServiceListSiblingEventsProcedure,
		forest.ForestServiceGetFrontierProcedure, forest.ForestServiceGetNodeProcedure,
		facets.FacetsServiceListFacetsProcedure,
		scopes.ScopesServiceListScopesProcedure:
		return true
	default:
		return false
	}
}
