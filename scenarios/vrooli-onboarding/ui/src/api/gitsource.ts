import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import {
  GitBuildTarget,
  GitSourceService,
  type ExecuteGitSourceResponse,
  type InspectGitSourceResponse,
  type PlanGitSourceResponse,
  RepositoryKind,
} from "@vrooli/proto-types/vrooli-onboarding/v1/gitsource/gitsource_pb";

/** The Git source flow is local-only. The server refuses another computer. */
export function gitSourceApi(transport: Transport, target: string) {
  const client = createClient(GitSourceService, transport);
  return {
    inspect: async (input: {
      repositoryKind: "official" | "personal";
      repository: string;
      reference: "default" | "branch" | "tag" | "commit";
      value: string;
      scenario: string;
      version: string;
      buildTarget: "package" | "desktop";
      platform: string;
    }, options?: CallOptions): Promise<InspectGitSourceResponse> => client.inspectGitSource({
      target,
      repositoryKind: input.repositoryKind === "personal" ? RepositoryKind.PERSONAL : RepositoryKind.OFFICIAL,
      repository: input.repositoryKind === "personal" ? input.repository : "",
      branch: input.reference === "branch" ? input.value : "",
      tag: input.reference === "tag" ? input.value : "",
      commit: input.reference === "commit" ? input.value : "",
      scenario: input.scenario,
      version: input.version,
      buildTarget: input.buildTarget === "desktop" ? GitBuildTarget.DESKTOP : GitBuildTarget.PACKAGE,
      platform: input.buildTarget === "desktop" ? input.platform : "",
    }, options),
    execute: async (reviewHandle: string, options?: CallOptions): Promise<ExecuteGitSourceResponse> =>
      client.executeGitSource({ target, reviewHandle }, options),
    bind: async (reviewHandle: string, entrySignedJson: string, componentArchiveBase64: string, startupJson?: string, options?: CallOptions): Promise<ExecuteGitSourceResponse> =>
      client.bindGitSource({
        target, reviewHandle, entrySignedJson, componentArchiveBase64,
        ...(startupJson ? { startupJson } : {}),
      }, options),
    plan: async (packageHandle: string, options?: CallOptions): Promise<PlanGitSourceResponse> =>
      client.planGitSource({ target, packageHandle }, options),
  };
}
