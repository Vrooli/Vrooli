import { Duplicates } from "./Duplicates";
import type { VaultItem } from "../../lib/passwordManagerApi";
import { useCallback, useEffect, useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { ShieldCheck, Wrench } from "lucide-react";
import { getCheckup, type CheckupReport } from "../../lib/passwordManagerApi";
import { buildChores } from "./checkup";
import { benchFromReport } from "./bench";
import { BenchPicture } from "./BenchPicture";

// Checkup: What to put right. The plain picture of the design's Checkup, drawn
// only from a real report the vault computes (shared passwords, old passwords).
export function CheckupPage({
  itemNames,
  onOpenItem,
  items,
  onChanged,
}: {
  items?: VaultItem[];
  onChanged?: () => void;
  itemNames: Map<string, string>;
  onOpenItem?: (id: string) => void;
}) {
  const [report, setReport] = useState<CheckupReport | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      setReport(await getCheckup());
      setError("");
    } catch (caught) {
      setReport(null);
      setError(caught instanceof Error ? caught.message : "Checkup could not be read. Unlock and try again.");
    } finally {
      setLoading(false);
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const chores = report ? buildChores(report, itemNames) : [];
  // The design's Checkup picture: the workbench, one door per login to put right.
  const bench = report ? benchFromReport(report, itemNames) : { doors: [], toPutRight: 0 };

  return (
    <section
      className="single-column"
      data-experience-region="checkup-workspace"
      data-experience-surface="checkup-workspace"
      data-experience-state={loading ? "loading" : "ready"}
    >
      <div className="section-intro">
        <div>
          <span className="eyebrow">CHECKUP</span>
          <h2>What to put right</h2>
          <p className="muted">Check old passwords and repeated logins.</p>
        </div>
        <RclButton data-testid="checkup-again" className="button button-quiet" onClick={() => void load()}>
          {loading ? "Checking…" : "Check again"}
        </RclButton>
      </div>
      {error && (
        <p className="inline-warning" role="alert" data-testid="checkup-error">
          {error}
        </p>
      )}
      {report && (
        <p className="muted" data-testid="checkup-scanned">
          {report.scanned} login{report.scanned === 1 ? "" : "s"} checked.
        </p>
      )}
      {report && (
        <p data-testid="breach-status">
          {report.breach_check === "checked"
            ? report.breached_passwords?.length
              ? "Checked against your local list of leaked passwords."
              : "No matches in your local list of leaked passwords."
            : report.breach_check === "unavailable"
              ? "Couldn’t read the local list. Password leaks weren’t checked."
              : "Password leaks weren’t checked. No local list is set up."}
        </p>
      )}
      {report && <BenchPicture bench={bench} onOpenItem={onOpenItem} />}
      {!report ? null : report.scanned === 0 ? (
        <div className="panel-card empty-state compact" data-testid="checkup-empty">
          <ShieldCheck size={24} />
          <h3>Nothing to check yet</h3>
          <p>Add a login and Checkup will look for what to put right.</p>
        </div>
      ) : chores.length === 0 ? (
        <div className="panel-card empty-state compact" data-testid="checkup-clear">
          <ShieldCheck size={24} />
          <h3>Nothing to put right</h3>
          <p>No shared passwords, and none older than a year.</p>
        </div>
      ) : (
        <div className="chore-list">
          {chores.map((chore) => (
            <article className="panel-card chore-card" data-testid={`chore-${chore.id}`} key={chore.id}>
              <div className="panel-heading">
                <Wrench size={18} />
                <div>
                  <h3>{chore.title}</h3>
                  <p>{chore.detail}</p>
                </div>
              </div>
              <ul className="chore-items">
                {chore.items.map((item) => (
                  <li key={item.id}>
                    <RclButton
                      className="button button-quiet"
                      disabled={!onOpenItem}
                      data-testid={`chore-item-${item.id}`}
                      onClick={() => onOpenItem?.(item.id)}
                    >
                      {item.name}
                    </RclButton>
                  </li>
                ))}
              </ul>
              {items && onChanged && chore.id.startsWith("duplicates-") && (
                <Duplicates
                  copies={items.filter((item) => chore.items.some((copy) => copy.id === item.id))}
                  onChanged={onChanged}
                />
              )}
            </article>
          ))}
        </div>
      )}
    </section>
  );
}
