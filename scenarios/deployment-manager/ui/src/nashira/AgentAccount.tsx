import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { useOffice } from "./officeState";
import { request } from "./shops";
import { storeEntry } from "./storeEntry";

const shops = new Map([
  ["Google Play", "play"],
  ["App Store", "ios"],
  ["Mac App Store", "mac"],
  ["Microsoft Store", "win"],
]);

type Links = {
  account: string;
  dashboard: string;
  url: string;
  vault_url?: string;
  settings_url?: string;
};

const enrollment = {
  ok: "In place",
  soon: "Expiring soon",
  waiting: "Pending",
  missing: "Missing",
  expired: "Expired",
};

export function AgentAccount({
  tasks,
  manual,
}: {
  tasks: string[];
  manual?: (issue: string) => void;
}) {
  const [open, setOpen] = useState(false);
  const issue = tasks.find(
    (task) => storeEntry(task)?.requirement === "Developer account",
  );
  const entry = issue && storeEntry(issue);
  const shop = entry && shops.get(entry.destination);
  if (!shop || !issue || !entry) return null;
  return (
    <section className="wh-account">
      <button
        type="button"
        className="b"
        aria-expanded={open}
        onClick={() => setOpen(!open)}
      >
        <KeyRound size={16} />{" "}
        {open
          ? "Hide account setup"
          : "Set up " + entry.destination + " sign-in"}
      </button>
      {open && (
        <AccountLinks
          shop={shop}
          record={manual ? () => manual(issue) : undefined}
        />
      )}
    </section>
  );
}

function AccountLinks({ shop, record }: { shop: string; record?: () => void }) {
  const path = "agent/provider/" + shop;
  const provider = useQuery({
    queryKey: [path],
    queryFn: () => request<Links>(path),
    retry: false,
  });
  const office = useOffice();
  const links = provider.data;
  if (provider.error)
    return (
      <p role="alert">
        Couldn’t load sign-in options.{" "}
        <button className="b" onClick={() => void provider.refetch()}>
          Retry
        </button>
      </p>
    );
  if (!links) return <p role="status">Finding the store console…</p>;
  const paper = office.data?.papers.find((row) => row.id === links.account);
  return (
    <div className="wh-summary">
      <b>Sign in on the store’s site</b>
      <p className="wh-note">
        Use the Secrets Manager extension in that tab. Choose{" "}
        <strong>This site</strong> for a saved login or <strong>Add</strong> for
        a new one. Finish enrollment there. The agent can’t see this tab.
      </p>
      <a
        className="b pri"
        href={links.url}
        target="_blank"
        rel="noopener noreferrer"
      >
        Open {links.dashboard} ↗
      </a>
      <details>
        <summary>Connect a private login</summary>
        <p className="wh-note">
          Choose <strong>Open private logins</strong> in the extension. If
          prompted, approve the pairing code under Settings → Devices →
          Extension in Secrets Manager. Confirm in the extension and unlock.
        </p>
        {links.vault_url && links.settings_url ? (
          <div className="wh-flex">
            <a
              className="b"
              href={links.settings_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              Secrets Manager settings ↗
            </a>
            <a
              className="b"
              href={links.vault_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              Manage saved logins ↗
            </a>
          </div>
        ) : (
          <p className="wh-note">
            Secrets Manager links are unavailable here. Open it on your computer
            or sign in directly with the provider.
          </p>
        )}
      </details>
      <p className="wh-note" role="status">
        Office record ·{" "}
        {office.isPending
          ? "Checking…"
          : paper && !office.error
            ? enrollment[paper.state] + (paper.ends ? " · " + paper.ends : "")
            : "Unconfirmed"}
      </p>
      {record && (
        <button className="b" onClick={record}>
          Record enrollment
        </button>
      )}
    </div>
  );
}
