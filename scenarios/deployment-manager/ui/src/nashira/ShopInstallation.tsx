import type { Shop } from "./shops";
import type { DeploymentProfile } from "../api/profiles";
import { destination } from "./destinations";

export function ChromeInstall({
  shop,
}: {
  shop: Pick<Shop, "id" | "state" | "chrome_item" | "version">;
}) {
  const item = shop.chrome_item;
  if (
    shop.id !== "chrome" ||
    !["open", "listed"].includes(shop.state) ||
    !item ||
    !/^[a-p]{32}$/.test(item)
  )
    return null;
  return (
    <div className="install-check">
      <p>
        Use a fresh Chrome profile. Install from the store, then open Manage
        extensions and check the ID and version.
      </p>
      <p>
        Version <b>{shop.version}</b> · <code>{item}</code>
      </p>
      <a
        href={"https://chromewebstore.google.com/detail/" + item}
        target="_blank"
        rel="noopener noreferrer"
      >
        Open Chrome Web Store ↗
      </a>
      <small>
        Checking the public copy only verifies the listing. Installation stays
        unverified until there’s independent evidence.
      </small>
    </div>
  );
}

export function AssistantInstall({
  shop,
  profile,
}: {
  shop: Shop;
  profile: DeploymentProfile;
}) {
  const target = destination(profile);
  const pluginProfile = !target || target === "plugin";
  return (
    <section className="install-check" aria-label="Agent plugin">
      {shop.state === "listed" ? (
        <>
          <h2>Try the plugin in an assistant</h2>
          <ol className="line">
            <li className="done">
              <b>Registry listing confirmed</b>
              <small>
                Version {shop.version} matched the package at the last check.
              </small>
            </li>
            <li className="now">
              <b>Install the listed package</b>
              <small>
                Compare its SHA-256 with the value below. Follow the included
                INSTALL.md on a clean test computer.
              </small>
              <small>
                <code>{shop.digest}</code>
              </small>
            </li>
            <li>
              <b>Find the tool</b>
              <small>
                Start a fresh assistant session and ask it to list the plugin’s
                tools.
              </small>
            </li>
            <li>
              <b>Verify a result</b>
              <small>
                Try a read-only example from the skill. Compare the result with
                the app.
              </small>
            </li>
          </ol>
        </>
      ) : (
        <>
          <h2>Agent plugin</h2>
          <p>
            Check the private package, offline installation and tool discovery.
            After publishing, check the registry copy here.
          </p>
        </>
      )}
      <a
        className="b"
        href={
          pluginProfile
            ? "?page=plugin&" +
              new URLSearchParams({
                app: profile.scenario,
                profile: profile.id,
              }).toString()
            : "?page=deploy&" +
              new URLSearchParams({ pick: profile.scenario }).toString()
        }
      >
        {!pluginProfile
          ? "Choose plugin setup"
          : shop.approval_id
            ? "Review package"
            : "Set up plugin"}
      </a>
    </section>
  );
}
