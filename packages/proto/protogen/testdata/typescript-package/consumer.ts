import { PermissionRegistryService } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";
import { LocalMaturityAssessmentSchema } from "@vrooli/proto-types/common/v1/maturity_pb";
import { AgentManagerService } from "@vrooli/proto-types/agent-manager/v1/api/service_pb";

// The first and third values are generated service descriptors used by
// Connect clients; the common schema exercises a shared generated message.
export const packageConsumerContract = {
  permissions: PermissionRegistryService,
  common: LocalMaturityAssessmentSchema,
  connect: AgentManagerService,
};
