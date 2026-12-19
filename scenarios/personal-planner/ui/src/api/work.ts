import { createClient } from "@connectrpc/connect";
import { WorkService } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";

import { transport } from "./client";

export const workClient = createClient(WorkService, transport);
