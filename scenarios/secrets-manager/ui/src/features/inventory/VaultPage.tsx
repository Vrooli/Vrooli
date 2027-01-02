import { namedRequests } from "../asking/namedRequests";
import { askPlaces } from "../asking/askWords";
import { useEffect, useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Plus, Search } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { listAccessRequests, type VaultItem } from "../../lib/passwordManagerApi";
import { itemLabels } from "./itemLabels";
import { ItemDetail } from "./ItemDetail";
import { ProjectKeyInventory } from "./ProjectKeyInventory";

export function VaultPage({
  revision,
  onAnswer,
  experienceState,
  items,
  query,
  onQueryChange,
  selected,
  onSelect,
  onBack,
  locked,
  onCreate,
  onReveal,
  onEdit,
  onTrash,
}: {
  revision: number;
  onAnswer: (id: string) => void;
  experienceState: "loading" | "ready";
  items: VaultItem[];
  query: string;
  onQueryChange: (value: string) => void;
  selected: VaultItem | null;
  onSelect: (item: VaultItem | null) => void;
  onBack: () => void;
  locked: boolean;
  onCreate: () => void;
  onReveal: (item: VaultItem) => void;
  onEdit: (item: VaultItem) => void;
  onTrash: (item: VaultItem) => void;
}) {
  const [filter, setFilter] = useState("all");
  const [pending, setPending] = useState<Awaited<ReturnType<typeof listAccessRequests>>["requests"]>([]);
  useEffect(() => {
    let active = true;
    if (revision > 0)
      void namedRequests()
        .then((r) => {
          if (active) setPending((r.requests || []).filter((req) => req.status === "pending"));
        })
        .catch(() => undefined);
    else setPending([]);
    return () => {
      active = false;
    };
  }, [revision]);
  const askingFor = (id: string) => pending.filter((r) => askPlaces(r).some((place) => place.itemId === id));
  const visible = items.filter(
    (item) =>
      (filter === "all" || item.type === filter) &&
      [item.name, item.username, item.uri, item.folder, ...(item.tags ?? [])]
        .join(" ")
        .toLowerCase()
        .includes(query.trim().toLowerCase()),
  );
  const navigate = useNavigate();
  return (
    <section
      data-experience-region="vault-collection"
      data-experience-surface="vault-collection"
      data-experience-state={experienceState}
    >
      {selected ? (
        <>
          {askingFor(selected.id).map((r) => (
            <RclButton key={r.id} className="alarm" onClick={() => onAnswer(r.id)}>
              {r.displayName || r.requested_by} is asking · Answer
            </RclButton>
          ))}
          <ItemDetail
            key={selected.id}
            item={selected}
            locked={locked}
            onBack={onBack}
            onReveal={onReveal}
            onEdit={onEdit}
            onTrash={onTrash}
          />
        </>
      ) : (
        <>
          <ProjectKeyInventory />
          <div className="panel-heading">
            <h1>Passwords</h1>
            <RclButton data-testid="vault-new-item" className="button-primary" onClick={onCreate}>
              <Plus size={16} />
              New item
            </RclButton>
          </div>
          <div className="toolbar">
            <RclInput
              type="search"
              value={query}
              onChange={(e) => onQueryChange(e.target.value)}
              placeholder="Find a login or key"
              aria-label="Search passwords"
            />
            <SelectControl
              value={filter}
              onChange={(e) => setFilter(e.target.value)}
              aria-label="Filter item type"
            >
              <option value="all">All types</option>
              {Object.entries(itemLabels).map(([value, label]) => (
                <option value={value} key={value}>
                  {label}
                </option>
              ))}
            </SelectControl>
          </div>
          <div data-testid="password-count">
            {query.trim() || filter !== "all"
              ? `${visible.length} of ${items.length} doors`
              : `Your logins (${items.length})`}
          </div>
          {!visible.length ? (
            <div className="empty-state" data-testid="password-empty">
              {items.length
                ? "No door matches the search."
                : "Add your first login or import your passwords."}
            </div>
          ) : (
            visible.map((item) => (
              <button
                type="button"
                className="item-row"
                data-testid={"vault-item-" + item.id}
                key={item.id}
                onClick={() => onSelect(item)}
              >
                <span className="item-icon">{item.name.slice(0, 1).toUpperCase()}</span>
                <span>
                  <strong>{item.name}</strong>
                  {askingFor(item.id).map((r) => (
                    <small className="asking" key={r.id}>
                      {r.displayName || r.requested_by} is asking
                    </small>
                  ))}
                  <small>{item.username || item.uri || itemLabels[item.type]}</small>
                </span>
                <span>›</span>
              </button>
            ))
          )}
          <RclButton onClick={() => navigate("/recovery")}>Bin and import</RclButton>
        </>
      )}
    </section>
  );
}
