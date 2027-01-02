import { create } from "@bufbuild/protobuf";
import { GetRepoStatsRequestSchema } from "@vrooli/proto-types/git-control-tower/v1/repo/repo_pb";
import { repoClient } from "./connect";

export interface RepoStats {
  revision: string;
  lines: number;
  files: number;
  languages: { language: string; lines: number; files: number }[];
  weeks: { start: string; commits: number }[];
}

export async function getRepoStats(repositoryId: string, signal?: AbortSignal): Promise<RepoStats> {
  const result = await repoClient.getRepoStats(
    create(GetRepoStatsRequestSchema, { repositoryId }),
    { signal },
  );
  return {
    revision: result.revision,
    lines: Number(result.lines),
    files: Number(result.files),
    languages: result.languages.map(({ language, lines, files }) => ({
      language, lines: Number(lines), files: Number(files),
    })),
    weeks: result.weeks.map(({ start, commits }) => ({ start, commits })),
  };
}
