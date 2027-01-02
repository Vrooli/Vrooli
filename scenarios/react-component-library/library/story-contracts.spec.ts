import React from "react";
import { act, cleanup } from "@testing-library/react";
import * as Icons from "lucide-react";
import { afterEach, describe, expect, it } from "vitest";

import {
  hookEntryOf,
  hookFixture,
  isRenderableComponent,
  jsdomEnv,
  resolveFixtures,
  resolveStoryProps,
  runStory,
} from "../api/handlers/preview/assets/story-evaluator.js";
import {
  applyFieldDefaults,
  mountingPlan,
  type StoryField,
} from "./story-mounting";
import {
  isAuthoredVersion,
  isDeclared,
  staleDeclarations,
  versionLocation,
  type ReleasePointers,
  type StoryDeclarations,
} from "./story-scope";
import { setLocale } from "../ui/src/i18n";
import browserOnlyStories from "./jsdom-browser-only.json";
import expectedAdvisories from "./expected-advisories.json";
import { expectConsoleOutput } from "../ui/src/test-console-policy";
import { renderWithProviders as render } from "../ui/src/test-utils";
import App from "../ui/src/App";
import {
  pageStoryContracts,
  installPageAPIState,
} from "../ui/src/page-stories";

type StoryContract = {
  kind?: string;
  title?: string;
  args?: { fields?: StoryField[] };
  environment?: Parameters<typeof resolveFixtures>[0];
  stories?: Array<Record<string, unknown>>;
};
type StoryModule = Record<string, unknown>;

const previewHarnessModules = import.meta.glob(
  "../harnesses/**/versions/**/*.tsx",
  { eager: true },
) as Record<string, Record<string, unknown>>;

// A story's harness is whichever harness module exports the name it declares,
// as the preview bundle resolves it.
const harnessExport = (name: string | undefined) =>
  Object.values(previewHarnessModules)
    .map((module) => (name ? module[name] : undefined))
    .find(isRenderableComponent) as React.ElementType | undefined;

const manifests = import.meta.glob("./**/component.json", {
  eager: true,
  import: "default",
}) as Record<string, ReleasePointers>;
// Only the versions a failure can still be fixed in: latest release and draft.
const contracts = Object.fromEntries(
  Object.entries(
    import.meta.glob("./**/story.json", {
      eager: true,
      import: "default",
    }) as Record<string, StoryContract>,
  ).filter(([path]) => isAuthoredVersion(path, manifests)),
);
const modules = import.meta.glob("./**/versions/**/*.{ts,tsx}") as Record<
  string,
  () => Promise<StoryModule>
>;

/** Markers a component sets while asynchronous work is still settling. */
const PENDING_SELECTOR = '[data-highlighted="false"]';
const PENDING_WAIT_MS = 10_000;

describe("application page story contracts", () => {
  afterEach(() => cleanup());
  for (const [path, contract] of Object.entries(pageStoryContracts)) {
    for (const story of contract.stories) {
      it(`${path} > ${story.id}`, async () => {
        await setLocale("en");
        const restore = installPageAPIState(story.apiState ?? []);
        try {
          render(React.createElement(App), { route: contract.route });
          const result = await runStory(
            { ...story, kind: "page" },
            { document, window },
            {
              ...jsdomEnv,
              browser: true,
              queries: await import("@testing-library/react"),
              wait: async (milliseconds) => {
                await act(async () => {
                  await new Promise((resolve) =>
                    setTimeout(resolve, milliseconds),
                  );
                });
              },
              flush: async () => {
                await act(async () => {});
              },
            },
          );
          expect(result.failures).toEqual([]);
        } finally {
          cleanup();
          restore();
        }
      });
    }
  }
});

const sourceForContract = (contractPath: string) => {
  const versionDirectory = contractPath.slice(0, contractPath.lastIndexOf("/"));
  const candidates = Object.entries(modules).filter(([path]) =>
    path.startsWith(`${versionDirectory}/`),
  );
  const preferred = pascalComponentName(contractPath);
  return (
    candidates.find(([path]) => path.endsWith(`/${preferred}.tsx`))?.[1] ??
    // A kebab-case asset (markdown-renderer) keeps its entry in a kebab-case file.
    candidates.find(
      ([path]) =>
        path.endsWith(".tsx") &&
        !path.endsWith("/story.tsx") &&
        fileStem(path).toLowerCase() === preferred.toLowerCase(),
    )?.[1] ??
    candidates.find(([path]) => !path.endsWith("/story.tsx"))?.[1]
  );
};

const fileStem = (path: string) =>
  (path.split("/").pop() ?? "").replace(/\.[^.]+$/, "").replace(/[-_]/g, "");

/** The component's export name for a kebab-case or snake_case asset folder. */
const pascalComponentName = (contractPath: string) =>
  componentNameForContract(contractPath)
    .split(/[-_]/)
    .map((part) => part.charAt(0).toUpperCase() + part.slice(1))
    .join("");

const storyModuleForContract = (contractPath: string) => {
  const versionDirectory = contractPath.slice(0, contractPath.lastIndexOf("/"));
  return Object.entries(modules).find(
    ([path]) => path === `${versionDirectory}/story.tsx`,
  )?.[1];
};

const componentNameForContract = (contractPath: string) => {
  const segments = contractPath.split("/");
  const versionsIndex = segments.lastIndexOf("versions");
  if (versionsIndex <= 0) return "";
  return segments[versionsIndex - 1] ?? "";
};

const componentFromModule = (module: StoryModule, contractPath: string) => {
  const preferredNames = [
    componentNameForContract(contractPath),
    pascalComponentName(contractPath),
  ].filter(Boolean);
  for (const preferredName of preferredNames) {
    if (isRenderableComponent(module[preferredName])) return module[preferredName];
  }
  if (isRenderableComponent(module.default)) return module.default;
  return Object.values(module).find(isRenderableComponent);
};

const browserOnly: StoryDeclarations = browserOnlyStories;
const advisoryExpected: StoryDeclarations = expectedAdvisories;

describe("story declarations", () => {
  it("name only authored stories, each with a reason", () => {
    // A story that cannot be mounted without layout is verified by the browser
    // harness instead, and a story that provokes the usage-contract advisory on
    // purpose must still provoke it. A declaration must not outlive the story it
    // excuses: once a version stops being the latest release or the draft, its
    // entry is stale and is reported here to be deleted.
    expect([
      ...staleDeclarations(browserOnly, contracts).map(
        (p) => `jsdom-browser-only: ${p}`,
      ),
      ...staleDeclarations(advisoryExpected, contracts).map(
        (p) => `expected-advisories: ${p}`,
      ),
    ]).toEqual([]);
  });
});

describe("live library story contracts", () => {
  afterEach(() => cleanup());

  for (const [contractPath, contract] of Object.entries(contracts)) {
    for (const story of contract.stories || []) {
      const storyName = String(story.name || story.id || "unnamed");
      // Name the version so a failure points at the asset@version to fix.
      const subject = `${contract.title || componentNameForContract(contractPath)}@${versionLocation(contractPath)?.version ?? "?"}`;
      const run = isDeclared(browserOnly, contractPath, story.id)
        ? it.skip
        : it;
      run(`${subject} > ${storyName}`, async () => {
        // Only a story declared to provoke the usage-contract advisory may emit
        // it, and it must: any other advisory is a misuse to fix in the story.
        if (isDeclared(advisoryExpected, contractPath, story.id)) {
          expectConsoleOutput(/\[RCL usage contract\]/, { required: true });
        }
        const loader = sourceForContract(contractPath);
        expect(
          loader,
          `missing component source for ${contractPath}`,
        ).toBeDefined();
        const component = componentFromModule(await loader!(), contractPath);
        const log = () => undefined;
        const plan = mountingPlan({ ...story, kind: contract.kind });
        // The same values the harness mounts: the API's field defaults, then the
        // harness's own value resolution. Nothing is added to make a story mount;
        // a story the browser cannot mount does not mount here either.
        const environment = (story.environment ?? {}) as Record<
          string,
          unknown
        >;
        const args = resolveStoryProps(
          React,
          Icons as Record<string, unknown>,
          log,
          applyFieldDefaults(
            (story.args ?? {}) as Record<string, unknown>,
            contract.args?.fields,
          ),
        );
        const fixtures = resolveFixtures(contract.environment, environment);
        const composition = story.composition as
          | {
              harness?: { export?: string; config?: Record<string, unknown> };
              specimen?: { export?: string };
            }
          | undefined;
        const storyLoader = storyModuleForContract(contractPath);
        const storyModule = storyLoader ? await storyLoader() : {};
        const specimen = composition?.specimen?.export
          ? storyModule[composition.specimen.export]
          : undefined;
        await setLocale("en");

        await act(async () => {
          if (plan === "harness") {
            const harness = harnessExport(composition?.harness?.export);
            expect(
              harness,
              `missing harness export ${composition?.harness?.export}`,
            ).toBeDefined();
            expect(
              component,
              `missing renderable subject for ${contractPath}`,
            ).toBeDefined();
            render(
              React.createElement(harness as React.ElementType, {
                subject: component,
                args,
                config: composition?.harness?.config ?? {},
                environment,
                fixtures,
                log,
              }),
            );
          } else if (plan === "specimen") {
            expect(
              specimen,
              `missing specimen export ${composition?.specimen?.export} for ${contractPath}`,
            ).toBeTypeOf("function");
            render(
              React.createElement(specimen as React.ElementType, {
                args,
                environment,
                fixtures,
                log,
              }),
            );
          } else if (plan === "hook") {
            const entry = hookEntryOf(await loader!());
            expect(entry, `${contractPath} exports no use* hook`).toBeDefined();
            render(
              React.createElement(
                hookFixture(
                  React,
                  entry!,
                  args,
                  environment,
                ) as React.ElementType,
              ),
            );
          } else {
            expect(
              component,
              `missing renderable export for ${contractPath}`,
            ).toBeDefined();
            render(React.createElement(component as React.ElementType, args));
          }
        });
        // The browser harness gives mounted effects a short settling window
        // before it begins interactions. Keep that window inside React's act
        // boundary so legitimate delayed effects do not become test warnings.
        await act(async () => {
          await new Promise((resolve) => window.setTimeout(resolve, 60));
        });
        // Components that finish work asynchronously (lazy syntax highlighting)
        // publish a not-ready marker; wait for it inside act, within a bound.
        const pendingDeadline = Date.now() + PENDING_WAIT_MS;
        while (document.querySelector(PENDING_SELECTOR) && Date.now() < pendingDeadline) {
          await act(async () => {
            await new Promise((resolve) => window.setTimeout(resolve, 20));
          });
        }

        const result = await runStory(
          {
            ...story,
            kind: contract.kind || "component",
            expect: story.expect || [],
          },
          { document, window },
          {
            ...jsdomEnv,
            queries: await import("@testing-library/dom"),
            actInteraction: async (dispatch: () => void) => {
              await act(async () => {
                dispatch();
              });
            },
            wait: async (milliseconds: number) => {
              await act(async () => {
                await new Promise((resolve) =>
                  window.setTimeout(resolve, milliseconds),
                );
              });
            },
            flush: async () => {
              await act(async () => {});
            },
          },
        );
        if (!Array.isArray(story.expect) || story.expect.length === 0) {
          expect(document.body.firstElementChild).not.toBeNull();
        }
        expect(result.failures, JSON.stringify(result.failures)).toEqual([]);
      });
    }
  }
});
