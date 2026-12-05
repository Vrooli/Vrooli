import { CollectionPage, type CollectionPageProps } from "./CollectionPage";
import { useState } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";

const noop = () => undefined;

const showcaseStyles = `
      .collection-story { box-sizing:border-box; color:var(--color-foreground); max-width:880px; margin:auto; padding:clamp(16px,3vw,28px); }
      .collection-story-header { display:flex; align-items:center; justify-content:space-between; gap:12px; min-width:0; }
      .collection-story-header h1 { min-width:0; margin:0; font-size:clamp(25px,4vw,32px); letter-spacing:-.03em; overflow-wrap:anywhere; }
      .collection-story-search { box-sizing:border-box; width:100%; min-height:46px; border:1px solid var(--color-border); border-radius:9px; background:var(--color-surface); color:var(--color-foreground); padding:0 14px; font:inherit; }
      .collection-story-filters { display:flex; flex-wrap:wrap; align-items:center; gap:8px; margin-top:12px; min-width:0; }
      .collection-story-filter { min-height:44px; max-width:100%; padding:0 14px; border:1px solid var(--color-border); border-radius:999px; background:var(--color-surface); color:var(--color-foreground); font:inherit; overflow-wrap:anywhere; }
      .collection-story-filter[aria-pressed="true"] { background:var(--color-foreground); border-color:var(--color-foreground); color:var(--color-background); }
      .collection-story-count { color:var(--color-muted-foreground); font-size:13px; margin:0 0 10px; overflow-wrap:anywhere; }
      .collection-story-list { display:grid; gap:10px; margin:0; padding:0; list-style:none; }
      .collection-story-card { display:flex; justify-content:space-between; gap:14px; padding:16px; border:1px solid var(--color-border); border-radius:12px; background:var(--color-surface); }
      .collection-story-card > div { min-width:0; }
      .collection-story-card h2 { margin:0; font-size:16px; line-height:1.35; overflow-wrap:anywhere; }
      .collection-story-card p { margin:5px 0 0; color:var(--color-muted-foreground); font-size:14px; line-height:1.45; overflow-wrap:anywhere; }
      .collection-story-card small { flex:0 1 auto; min-width:0; color:var(--color-muted-foreground); font-size:12px; overflow-wrap:anywhere; }
      .collection-story-more { max-width:100%; margin-top:14px; min-height:44px; padding:0 16px; border:1px solid var(--color-border); border-radius:9px; background:var(--color-surface); color:var(--color-foreground); font:inherit; font-weight:600; overflow-wrap:anywhere; }
      @media (max-width:480px) { .collection-story-card { flex-direction:column; gap:8px; } }
    `;

/** The filter query and the mobile back button exist only when their handlers do, and args cannot carry handlers. */
export function WithHandlers({ args }: { args: CollectionPageProps }) {
  return (
    <CollectionPage
      {...args}
      onQueryChange={noop}
      onFilterSubmit={noop}
      onMobilePaneChange={noop}
    />
  );
}

/** A real browsing task with a continuation, suitable for phone and desktop review. */
export function CollectionShowcase({ args }: { args: CollectionPageProps }) {
  const [query, setQuery] = useState("");
  const [sharedOnly, setSharedOnly] = useState(false);
  const [limit, setLimit] = useState(3);
  const items = [
    {
      title: "Field notes",
      description: "A shared home for research and observations",
      updated: "Updated today",
      shared: true,
    },
    {
      title: "Product ideas",
      description: "Ideas to explore with the team",
      updated: "Updated yesterday",
      shared: true,
    },
    {
      title: "Reading list",
      description: "Articles and references saved for later",
      updated: "Updated Monday",
      shared: false,
    },
    {
      title: "Workshop plans",
      description: "Sessions and prompts for upcoming workshops",
      updated: "Updated Friday",
      shared: true,
    },
    {
      title: "Inspiration",
      description: "Examples to revisit",
      updated: "Updated last week",
      shared: false,
    },
  ];
  const filtered = items.filter(
    (item) =>
      (!sharedOnly || item.shared) &&
      `${item.title} ${item.description}`.toLowerCase().includes(query.toLowerCase()),
  );
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:CollectionPageShowcase"
        version="1.7.8-draft.1"
        css={showcaseStyles}
      />

      <div className="collection-story">
        <CollectionPage
          {...args}
          regions={{
            header: (
              <header className="collection-story-header">
                <h1>Your collections</h1>
              </header>
            ),
            filters: (
              <div>
                <input
                  className="collection-story-search"
                  type="search"
                  aria-label="Search collections"
                  placeholder="Search collections"
                  value={query}
                  onChange={(event) => {
                    setQuery(event.target.value);
                    setLimit(3);
                  }}
                />
                <div
                  className="collection-story-filters"
                  role="group"
                  aria-label="Filter collections"
                >
                  <button
                    className="collection-story-filter"
                    type="button"
                    aria-pressed={!sharedOnly}
                    onClick={() => {
                      setSharedOnly(false);
                      setLimit(3);
                    }}
                  >
                    All
                  </button>
                  <button
                    className="collection-story-filter"
                    type="button"
                    aria-pressed={sharedOnly}
                    onClick={() => {
                      setSharedOnly(true);
                      setLimit(3);
                    }}
                  >
                    Shared
                  </button>
                </div>
              </div>
            ),
            collection: (
              <section aria-label="Collections">
                <p className="collection-story-count">
                  {Math.min(limit, filtered.length)} of {filtered.length} collections
                </p>
                {filtered.length ? (
                  <ul className="collection-story-list">
                    {filtered.slice(0, limit).map((item) => (
                      <li className="collection-story-card" key={item.title}>
                        <div>
                          <h2>{item.title}</h2>
                          <p>{item.description}</p>
                        </div>
                        <small>{item.updated}</small>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p role="status">No collections match your search.</p>
                )}
              </section>
            ),
            continuation:
              limit < filtered.length ? (
                <button
                  className="collection-story-more"
                  type="button"
                  onClick={() => setLimit(filtered.length)}
                >
                  Load more
                </button>
              ) : undefined,
          }}
        />
      </div>
    </>
  );
}
