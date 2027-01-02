import { Wishes } from "./Wishes";
import { Message, type Question } from "./Message";
import type { Shop } from "./shops";
import { appName } from "./appNames";
import { useState } from "react";
import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus, X } from "lucide-react";
import { request } from "./shops";
import "./money.css";

import { Scope, type Props } from "./BusinessScope";
const categories = ["Review", "Request", "Refund", "Store refusal"];

// The composer owns its destination until the message is filed. Browsing
// another filter must not silently reassign an unfinished message.
function MessageApp({ names, scope }: Pick<Props, "names" | "scope">) {
  const [choice, select] = useState(scope);
  const known = names.has(choice);
  return (
    <>
      {names.size > 0 && (
        <label>
          App
          <select
            value={known ? choice : ""}
            onChange={(event) => select(event.target.value)}
            name={known ? "app" : undefined}
          >
            <option value="">Other app</option>
            {Array.from(names, ([key, name]) => (
              <option value={key} key={key}>
                {name}
              </option>
            ))}
          </select>
        </label>
      )}
      {!known && (
        <label>
          App key
          <input name="app" required defaultValue={choice} maxLength={160} />
        </label>
      )}
    </>
  );
}

export function People({
  scope,
  setScope,
  names,
  shops = [],
}: Props & { shops?: Shop[] }) {
  const client = useQueryClient();
  const [adding, show] = useState(false);
  const [kind, setKind] = useState("Review");
  const query = useQuery({
    queryKey: ["inbox"],
    queryFn: () => request<Question[]>("business/people"),
    retry: false,
    refetchInterval: 45000,
  });
  const add = useMutation({
    mutationFn: (data: FormData) => {
      const due = data.get("due");
      return request("business/people", {
        ...Object.fromEntries(data),
        stars: data.get("stars") ? Number(data.get("stars")) : undefined,
        due: typeof due === "string" && due ? new Date(due).toISOString() : "",
      });
    },
    onSuccess: async (_, data) => {
      const key = data.get("app");
      if (typeof key === "string") setScope(key.trim());
      show(false);
      await client.invalidateQueries({ queryKey: ["inbox"] });
    },
  });
  const items = (query.data ?? []).filter((i) => !scope || i.app === scope),
    waiting = items.filter((i) => !i.answered);
  return (
    <div className="pg business">
      <div className="row inbox-tools">
        <Scope
          apps={(query.data ?? []).map((i) => i.app)}
          scope={scope}
          setScope={setScope}
          names={names}
        />
        <button
          className="b"
          aria-label={adding ? "Cancel" : "Add a message"}
          aria-expanded={adding}
          onClick={() => show(!adding)}
        >
          {adding ? <X size={17} /> : <Plus size={17} />}
          <span>{adding ? "Cancel" : "Add a message"}</span>
        </button>
      </div>
      {adding && (
        <form
          className="voice compose"
          onSubmit={(event) => {
            event.preventDefault();
            add.mutate(new FormData(event.currentTarget));
          }}
        >
          <MessageApp names={names} scope={scope} />
          <label>
            Shop
            <input
              list="known-shops"
              name="shop"
              required
              key={kind}
              defaultValue={
                kind === "Store refusal" ? "App Store" : "Your website"
              }
              maxLength={128}
            />
          </label>
          <datalist id="known-shops">
            {shops.map((shop) => (
              <option key={shop.id} value={shop.name} />
            ))}
          </datalist>
          <label>
            Original message ID
            <input name="key" required maxLength={256} />
          </label>
          <label>
            Category
            <select
              name="kind"
              value={kind}
              onChange={(e) => setKind(e.target.value)}
            >
              {categories.map((k) => (
                <option key={k}>{k}</option>
              ))}
            </select>
          </label>
          {kind === "Review" && (
            <>
              <label>
                Public display name (optional)
                <input name="reviewer" maxLength={64} />
              </label>
              <label>
                Star rating
                <select name="stars">
                  <option value="">No rating</option>
                  {[1, 2, 3, 4, 5].map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
              </label>
            </>
          )}
          <label>
            Reply by, local time
            <input
              name="due"
              type="datetime-local"
              required={kind === "Refund"}
            />
          </label>
          <label>
            Message without private details
            <textarea required name="body" maxLength={4096} />
          </label>
          <label>
            Requested change (optional)
            <input
              name="wish"
              maxLength={100}
              placeholder="Use the same wording to group requests"
            />
          </label>
          <button className="b pri" disabled={add.isPending}>
            Add to inbox
          </button>
          {add.error && <p role="alert">{add.error.message}</p>}
        </form>
      )}
      {query.isError ? (
        <div className="ph0">
          <h1>Inbox unavailable</h1>
          <p role="alert">{query.error.message}</p>
          <button className="b" onClick={() => void query.refetch()}>
            Try again
          </button>
        </div>
      ) : !query.data ? (
        <p role="status">Checking your inbox…</p>
      ) : (
        <>
          <div className="ph0">
            <h1>
              {!items.length
                ? "No messages here yet"
                : waiting.length === 1
                  ? "One message needs an answer"
                  : waiting.length
                    ? String(waiting.length) + " messages need an answer"
                    : "Everyone has an answer"}
            </h1>
            {!items.length && (
              <p>
                Add reviews, refund questions and requests from your shops. Copy
                each draft to the original conversation to send it.
              </p>
            )}
          </div>
          <div className="two w ppl">
            <section>
              {items.map((item) => (
                <Message
                  item={item}
                  shopId={
                    names.has(item.app)
                      ? shops.find(
                          (shop) =>
                            shop.name.toLowerCase() === item.shop.toLowerCase(),
                        )?.id
                      : undefined
                  }
                  name={appName(names, item.app)}
                  key={String(item.id) + "-" + String(item.revision)}
                />
              ))}
            </section>
            <Wishes items={items} names={names} />
          </div>
        </>
      )}
    </div>
  );
}
