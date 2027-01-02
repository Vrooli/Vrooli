import { createScenarioConnectTransport, resolveApiBase } from "@vrooli/api-base";

// Connect procedures are rooted at the scenario. REST callers supply
// their own version prefix. Both inherit the same tunnel or iframe mount.
export const scenarioApiBase = resolveApiBase();
export const scenarioTransport = createScenarioConnectTransport({ baseUrl: scenarioApiBase });
