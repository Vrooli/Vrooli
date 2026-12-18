import { CollectionList } from "@vrooli/react-component-library/CollectionList/1";

export interface Run {
  id: string;
  scenario: string;
  reason: string;
  project: string;
  outcome: string;
}

export function RunQueue({ runs, query, open }: {
  runs: readonly Run[];
  query: string;
  open: (run: Run) => void;
}) {
  return (
    <CollectionList
      label="Test runs"
      appearance="rows"
      items={runs}
      fields={{ key: "id", title: "scenario", description: "reason", meta: "project", status: "outcome" }}
      query={query}
      searchFields={["scenario", "project", "reason"]}
      onOpen={open}
      empty={query ? "No matching runs" : "No runs yet"}
    />
  );
}
