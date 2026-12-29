import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  UserRound,
  KeyRound,
  Contact,
  ClipboardList,
  CheckCircle2,
  ChevronRight,
  Globe,
} from "lucide-react";
import { Folio } from "./Folio";
import { readShops, request } from "./shops";
import { useOffice, type OfficeData } from "./officeState";
import { PaperCard } from "./OfficePapers";
import { SellerCard } from "./OfficeSeller";
import { PlayProgress } from "./OpeningDays";
import { stages } from "./storeReview";
import { AppleExport } from "./AppleExport";
import { Submission } from "./StoreSubmission";
import { SigningIdentity, ManagedLinuxKey, type Signer } from "./StoreSigner";
import "./office.css";

const stores = {
  play: ["Google Play", "upload certificate"],
  ios: ["App Store", "Apple distribution certificate"],
  win: ["Microsoft Store", "package signing certificate"],
  mac: ["Mac App Store", "Mac App Store distribution certificate"],
  linux: ["Linux", "Linux release public key"],
} as const;

interface Props {
  initialStep?: string;
  app: string;
  profile: string;
  name: string;
  shop: string;
  onShop: (shop: string) => void;
  onAgent: (tasks: string[]) => void;
  onBuild: () => void;
  onListing: () => void;
  onProfile: () => void;
  onWebsite: () => void;
  back: () => void;
}

export function StoreSetup(props: Props) {
  const shop = Object.prototype.hasOwnProperty.call(stores, props.shop)
    ? (props.shop as keyof typeof stores)
    : "play";
  return (
    <Setup
      key={JSON.stringify([props.app, props.profile, shop])}
      {...props}
      shop={shop}
    />
  );
}

function Setup({
  app,
  name,
  profile,
  shop,
  onShop,
  onBuild,
  onListing,
  onWebsite,
  onProfile,
  initialStep,
  onAgent,
  back,
}: Props & { shop: keyof typeof stores }) {
  const [destination, certificate] = stores[shop];
  const [requested, open] = useState(initialStep ?? "");
  const [ipa, selectIPA] = useState<{ version: string; sha256: string }>();
  const office = useOffice();
  const client = useQueryClient();
  const catalog = useQuery({
    queryKey: ["shops", app, profile],
    queryFn: () => readShops(app, profile),
    retry: false,
  });
  const target = catalog.data?.shops.find((item) => item.id === shop);
  const review = shop === "mac" ? target?.mac_app_store : target?.store_review;
  const scope = { app, profile, shop: shop === "mac" ? "mas" : shop };
  const path = "shops/signer?" + new URLSearchParams(scope).toString();
  const signer = useQuery({
    queryKey: [path],
    queryFn: () => request<Signer>(path),
    enabled: !!profile,
    retry: false,
  });
  const data = office.data;
  const setup = target?.store_setup;
  const account = data?.papers.find((p) => p.id === setup?.account);
  const papers =
    data?.papers.filter((p) => setup?.business.includes(p.id)) ?? [];
  function affectedStores(ids: string[]) {
    const names = ids.map((id) =>
      Object.prototype.hasOwnProperty.call(stores, id)
        ? stores[id as keyof typeof stores][0]
        : (catalog.data?.shops.find((s) => s.id === id)?.name ?? id),
    );
    return names.join(", ");
  }
  const play = target?.opening?.play;
  const fields =
    target?.parts.filter((part) => part.field || part.question_id) ?? [];
  const save = useMutation({
    mutationFn: (edit: object) =>
      request<OfficeData>(
        "office",
        { ...edit, revision: data?.revision },
        "PUT",
      ),
    onSuccess: async (value) => {
      client.setQueryData(["office"], value);
      await Promise.all(
        ["shops", "office-parts"].map((key) =>
          client.invalidateQueries({ queryKey: [key] }),
        ),
      );
      open("");
    },
  });
  const entries = [
    {
      title: shop === "linux" ? "Download website" : "Developer account",
      icon: shop === "linux" ? Globe : UserRound,
      tone: "",
      detail:
        play?.pending && account && ["ok", "soon"].includes(account.state)
          ? "Check Play testing and production access"
          : shop === "linux"
            ? "Confirm the web address"
            : "Link or enroll a seller",
      ready:
        !!account && ["ok", "soon"].includes(account.state) && !play?.pending,
    },
    {
      title: "Signing key",
      icon: KeyRound,
      tone: "mode",
      detail: signer.error
        ? "Couldn’t check signing · Retry"
        : "Choose a signing identity",
      ready: !!signer.data?.fingerprint && !signer.isError,
    },
    {
      title: "Business details",
      icon: Contact,
      tone: "checks",
      detail: "Confirm the seller profile",
      ready:
        !!data?.seller.kind &&
        papers.length === setup?.business.length &&
        papers.every((p) => ["ok", "soon"].includes(p.state)),
    },
    {
      title: "Store listing",
      icon: ClipboardList,
      tone: "staging",
      detail: "Check the listing and assets",
      ready: !!target && !fields.length,
    },
  ];
  const missing = entries.filter((row) => !row.ready);
  const loading = office.isPending || catalog.isPending || signer.isLoading;
  const error = office.error ?? catalog.error;
  function go(next: string) {
    save.reset();
    if (next !== "Review submission") selectIPA(undefined);
    open(next);
  }
  const step =
    (shop === "ios" && requested === "Export IPA") ||
    requested === "Review submission" ||
    entries.some((row) => row.title === requested)
      ? requested
      : "";
  const active = entries.find((entry) => entry.title === step);
  const submission = step === "Review submission";
  function delegate(tasks: typeof entries) {
    onAgent(
      tasks.map(
        (task) => destination + " · " + task.title + " · " + task.detail,
      ),
    );
  }
  return (
    <Folio
      page={submission ? "submission" : "store"}
      title={submission ? "Review " + destination : step || "Store setup"}
      sub={name}
      back={step ? () => go("") : back}
      backLabel={step ? "Store setup" : "Deploy"}
      stub={
        <div className="stub">
          <b>{destination}</b>
          <span>
            {loading
              ? "Checking…"
              : error || !target || !setup
                ? "Unavailable"
                : String(entries.length - missing.length) + " of 4 ready"}
          </span>
        </div>
      }
    >
      {!step && (
        <div className="edition">
          <h2>Destination</h2>
          <select
            aria-label="Store"
            value={shop}
            onChange={(e) => onShop(e.target.value)}
          >
            {Object.entries(stores).map(([id, [label]]) => (
              <option key={id} value={id}>
                {label}
              </option>
            ))}
          </select>
        </div>
      )}
      {loading ? (
        <p role="status">Checking store requirements…</p>
      ) : error || !data || !target || !setup ? (
        <p role="alert">
          {error?.message ?? "Store requirements unavailable."}{" "}
          <button
            className="b"
            onClick={() => {
              void office.refetch();
              void catalog.refetch();
            }}
          >
            Try again
          </button>
        </p>
      ) : !step ? (
        <>
          {entries.map(({ title, icon: Icon, tone, detail, ready }) => (
            <button key={title} className="shortcut" onClick={() => go(title)}>
              <span className={"sign " + tone}>
                {ready ? <CheckCircle2 size={24} /> : <Icon size={23} />}
              </span>
              <span>
                <b>{title}</b>
                <small>
                  {ready
                    ? title === "Store listing"
                      ? "Draft checked"
                      : title === "Signing key"
                        ? shop === "linux"
                          ? "Managed key configured"
                          : "Fingerprint recorded"
                        : "On file"
                    : detail}
                </small>
              </span>
              <ChevronRight size={20} />
            </button>
          ))}
          {review?.latest && (
            <button
              className="shortcut"
              onClick={() => go("Review submission")}
            >
              <span className="sign">
                <ClipboardList />
              </span>
              <span>
                <b>{stages[review.latest.stage]}</b>
                <small>
                  {destination} · {review.latest.version} · Manual report
                </small>
              </span>
              <ChevronRight />
            </button>
          )}
          <div className="dbtn">
            {missing.length > 0 ? (
              <button className="b pri" onClick={() => delegate(missing)}>
                Resolve together
              </button>
            ) : shop === "linux" ? (
              <button className="b pri" onClick={onWebsite}>
                Review website
              </button>
            ) : (
              <button className="b pri" onClick={() => go("Review submission")}>
                Review submission
              </button>
            )}
            <button className="b" onClick={onBuild}>
              Prepare build
            </button>
            {shop === "ios" && (
              <button className="b" onClick={() => go("Export IPA")}>
                Export IPA
              </button>
            )}
          </div>
          {review && !review.latest && missing.length > 0 && (
            <details>
              <summary>Already submitted?</summary>
              <button className="b" onClick={() => go("Review submission")}>
                Record store status
              </button>
            </details>
          )}
        </>
      ) : step === "Export IPA" ? (
        profile ? (
          <AppleExport
            app={app}
            profile={profile}
            name={name}
            onAgent={onAgent}
            onReview={(record) => {
              selectIPA(record);
              go("Review submission");
            }}
          />
        ) : (
          <button className="b pri" onClick={onProfile}>
            Set up a build profile
          </button>
        )
      ) : submission ? (
        !profile ? (
          <button className="b pri" onClick={onProfile}>
            Set up a build profile
          </button>
        ) : review ? (
          <Submission scope={scope} review={review} ipa={ipa} />
        ) : (
          <p role="alert">Store history unavailable.</p>
        )
      ) : (
        <>
          <div className="office" key={data.revision}>
            {step === entries[0]?.title && (
              <>
                {account ? (
                  <PaperCard
                    paper={account}
                    shops={affectedStores(account.shops)}
                    save={(edit) => save.mutate(edit)}
                    busy={save.isPending}
                  />
                ) : (
                  <p role="alert">Enrollment record unavailable.</p>
                )}
                {play?.required && <PlayProgress test={play} app={app} />}
                {shop === "linux" && (
                  <button className="b" onClick={onWebsite}>
                    Open website
                  </button>
                )}
              </>
            )}
            {step === "Signing key" &&
              (!profile ? (
                <p>Prepare a build profile before choosing a signer.</p>
              ) : signer.error ? (
                <p role="alert">
                  {signer.error.message}{" "}
                  <button className="b" onClick={() => void signer.refetch()}>
                    Retry
                  </button>
                </p>
              ) : (
                signer.data &&
                (shop === "linux" ? (
                  <ManagedLinuxKey
                    seller={data.seller}
                    path={path}
                    signer={signer.data}
                  />
                ) : (
                  <SigningIdentity
                    key={signer.data.revision}
                    path={path}
                    signer={signer.data}
                    label={certificate}
                    done={() => go("")}
                  />
                ))
              ))}
            {step === "Business details" && (
              <>
                <SellerCard
                  seller={data.seller}
                  planning={data.planning}
                  tracked={Object.keys(data.play ?? {}).length}
                  busy={save.isPending}
                  save={(seller, reset) =>
                    save.mutate({
                      kind: "seller",
                      seller,
                      confirm_play_reset: reset,
                    })
                  }
                />
                {papers.map((p) => (
                  <details key={p.id}>
                    <summary>
                      {p.name} · {p.state}
                    </summary>
                    <PaperCard
                      paper={p}
                      shops={affectedStores(
                        p.id === "applepay" ? [...p.shops, "mac"] : p.shops,
                      )}
                      save={(edit) => save.mutate(edit)}
                      busy={save.isPending}
                    />
                  </details>
                ))}
              </>
            )}
            {step === "Store listing" && (
              <>
                {fields.length ? (
                  <ul>
                    {fields.map((field, i) => (
                      <li key={i}>{field.what}</li>
                    ))}
                  </ul>
                ) : (
                  <p>Saved fields pass the local listing checks.</p>
                )}
                <button className="b pri" onClick={onListing}>
                  Edit listing
                </button>
              </>
            )}
            {save.error && (
              <p role="alert">
                {save.error.message}{" "}
                <button className="b" onClick={() => void office.refetch()}>
                  Reload
                </button>
              </p>
            )}
          </div>
          <div className="dbtn">
            {active && (
              <button className="b" onClick={() => delegate([active])}>
                Ask an agent
              </button>
            )}
            {!profile && step === "Signing key" && (
              <button className="b" onClick={onProfile}>
                Set up a build profile
              </button>
            )}
          </div>
        </>
      )}
    </Folio>
  );
}
