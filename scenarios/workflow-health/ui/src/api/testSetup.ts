import { createClient } from "@connectrpc/connect";

import { WorkflowSearchService, type SearchTestSetupResponse } from "@vrooli/proto-types/workflow-health/v1/workflows/workflows_pb";

import { transport } from "./client";

const workflowClient = createClient(WorkflowSearchService, transport);

export function searchTestSetup(scenario: string, query: string, limit = 10): Promise<SearchTestSetupResponse> {
  return workflowClient.searchTestSetup({ scenario, query, limit });
}
