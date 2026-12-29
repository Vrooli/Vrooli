import { ReferenceKind } from "@vrooli/proto-types/vrooli-onboarding/v1/gitsource/gitsource_pb";
import { cleanup, expectNoA11yViolations, renderAt, screen, waitFor } from "../test-utils";

afterEach(cleanup);

async function fillBasics(user: ReturnType<typeof renderAt>["user"], scenario = "paint-box") {
  await user.type(await screen.findByLabelText("App ID"), scenario);
}

describe("the Git source flow", () => {
  it("pins an official source, builds the reviewed revision, and plans through an opaque handle", async () => {
    const { user } = renderAt("/apps/git");
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    expect(screen.getByText("Resolved exact version")).toBeInTheDocument();
    expect(screen.getByText("1.4.0")).toBeInTheDocument();
    expect(screen.getByText("b".repeat(40))).toBeInTheDocument();
    expect(screen.getByText("workspace-sandbox protected")).toBeInTheDocument();
    const build = screen.getByRole("button", { name: "Build reviewed source" });
    await waitFor(() => { expect(build).toBeEnabled(); });
    await user.click(build);
    expect(await screen.findByRole("heading", { name: "Signed and ready to review" })).toBeInTheDocument();
    expect(screen.getByText("Review the installation to see what will change before anything is added.")).toBeInTheDocument();
    expect(screen.getByText("Release details")).toBeInTheDocument();
    expect(screen.getByText("artifact_verified")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "artifact_verified" })).toBeNull();
    const review = screen.getByRole("button", { name: "Review installation" });
    await waitFor(() => { expect(review).toBeEnabled(); });
    await user.click(review);
    expect(await screen.findByText("Paint Box moves in.")).toBeInTheDocument();
    expect(window.location.search).toMatch(/[?&]review=git-plan-1/);
    const kept = [window.location.href, JSON.stringify(window.history.state), JSON.stringify(window.localStorage), JSON.stringify(window.sessionStorage)].join("\n");
    expect(kept).not.toContain("https://");
  });

  it("never puts a personal repository locator in the address or browser storage", async () => {
    const { user } = renderAt("/apps/git");
    const secret = "https://user:token@example.invalid/private.git";
    await user.click(await screen.findByRole("radio", { name: "Personal" }));
    await user.type(screen.getByLabelText("Repository URL"), secret);
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    expect(screen.queryByText(secret)).toBeNull();
    const kept = [window.location.href, JSON.stringify(window.history.state), JSON.stringify(window.localStorage), JSON.stringify(window.sessionStorage)].join("\n");
    expect(kept).not.toContain("example.invalid");
    expect(kept).not.toContain("token");
  });

  it("explains missing tools on a lightweight computer", async () => {
    const { user } = renderAt("/apps/git", {
      gitSourceInspection: {
        requirements: [
          { id: "git", satisfied: false, detail: "git is required for source acquisition" },
          { id: "workspace-sandbox", satisfied: false, detail: "protected isolation is required" },
        ],
      },
    });
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByText(/This computer does not have the tools a source build needs yet/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Build reviewed source" })).toBeDisabled();
  });

  it("refuses unsigned results and sends the person back to another source", async () => {
    const { user } = renderAt("/apps/git", {
      gitSourceResult: {
        status: "staged_needs_release_signing",
        packageHandle: "",
        artifact: {
          kind: "unsigned-app-package",
          name: "component.tar.gz",
          sha256: "e".repeat(64),
          sizeBytes: 40n,
          entryName: "entry.json",
          entrySha256: "f".repeat(64),
          signed: false,
          appId: "paint-box",
          appVersion: "1.4.0",
          appOs: "linux",
          appArch: "amd64",
          startupProof: false,
        },
        outstanding: ["release_signing"],
        guidance: "The package was built, but it is not signed yet. Nothing can be installed until the release signing owner is available.",
      },
    });
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    await screen.findByRole("heading", { name: "Source review" });
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    expect(screen.getByText("If the release owner signed this exact build, add the matching release files below.")).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "staged_needs_release_signing" })).toBeNull();
    expect(screen.getByText("staged_needs_release_signing")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review installation" })).toBeNull();
    await user.click(screen.getByText("Add signed release files"));
    expect(screen.queryByLabelText("Startup proof")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Check another source" }));
    expect(await screen.findByRole("button", { name: "Review source" })).toBeInTheDocument();
  });

  it("does not ask for a version before resolving the pinned manifest", async () => {
    const { user } = renderAt("/apps/git");
    expect(await screen.findByLabelText("App ID")).toBeInTheDocument();
    expect(screen.queryByLabelText("Exact version")).toBeNull();
    await fillBasics(user);
    expect(screen.getByRole("button", { name: "Review source" })).toBeEnabled();
  });

  it("requires a full exact commit when commit revision is selected", async () => {
    const { user } = renderAt("/apps/git");
    await fillBasics(user);
    await user.click(await screen.findByRole("radio", { name: "Commit" }));
    const field = screen.getByLabelText("Commit ID");
    await user.type(field, "abc1234");
    expect(screen.getByRole("button", { name: "Review source" })).toBeDisabled();
    await user.clear(field);
    await user.type(field, "b".repeat(40));
    await waitFor(() => { expect(screen.getByRole("button", { name: "Review source" })).toBeEnabled(); });
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
  });

  it("shows a refusal without leaving the source form", async () => {
    const { user } = renderAt("/apps/git", { gitSourceRefusal: "That repository cannot be used for a source build." });
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("That repository cannot be used for a source build.");
    expect(screen.queryByRole("heading", { name: "Source review" })).toBeNull();
  });

  it("keeps the repository default distinct from a selected branch and has no hardcoded branch name", async () => {
    const { user, container } = renderAt("/apps/git");
    expect(await screen.findByText("Uses the repository's own default branch.")).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Default" })).toBeChecked();
    expect(screen.queryByText(/agi/)).toBeNull();
    await expectNoA11yViolations(container);
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByText("Branch: agi")).toBeInTheDocument();
  });

  it("shows a repository default resolved by the producer without calling it a named branch", async () => {
    const { user } = renderAt("/apps/git", {
      gitSourceInspection: { reference: { kind: ReferenceKind.DEFAULT, name: "trunk", commit: "b".repeat(40) } },
    });
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByText("Repository default (trunk)")).toBeInTheDocument();
  });

  it("suggests real library apps for the official repository and keeps an explicit ID for a private one", async () => {
    const { user } = renderAt("/apps/git");
    await user.click(await screen.findByRole("button", { name: "Library" }));
    await user.click(await screen.findByRole("menuitemradio", { name: /Paint Box/ }));
    expect(screen.getByLabelText("App ID")).toHaveValue("paint-box");
    await user.click(screen.getByRole("radio", { name: "Personal" }));
    expect(screen.queryByRole("button", { name: "Library" })).toBeNull();
    const appId = screen.getByLabelText("App ID");
    await user.clear(appId);
    await user.type(appId, "my-private-scenario");
    expect(appId).toHaveValue("my-private-scenario");
    expect(screen.getByText("Use the app's folder name in your repository.")).toBeInTheDocument();
  });

  const entryFile = (name = "entry.signed.json") => new File(['{"entry":true}'], name, { type: "application/json" });
  const archiveFile = (name = "component.tar.gz") => new File([new Uint8Array([31, 139, 8])], name, { type: "application/gzip" });
  const startupFile = (name = "started.json") => new File([JSON.stringify({ sha256: "e".repeat(64), started: true })], name, { type: "application/json" });
  const desktopCandidate = {
    status: "candidate_validated",
    packageHandle: "",
    outstanding: ["native_startup_proof", "release_signing"],
    artifact: {
      kind: "unsigned-app-package",
      name: "component.tar.gz",
      entryName: "entry.json",
      signed: false,
      startupProof: false,
    },
    guidance: "The desktop candidate was built, but it is not verified and signed yet. Nothing can be installed until the release owner binds a matching signed release and startup proof.",
  };
  const desktopInspection = {
    buildTarget: "desktop",
    platform: "linux",
    os: "linux",
    arch: "amd64",
    requiresStartupProof: true,
  };

  it("accepts all desktop release files at once, never auto-submits, and keeps review separate", async () => {
    let binds = 0;
    const { user, container } = renderAt("/apps/git", {
      gitSourceInspection: desktopInspection,
      gitSourceResult: desktopCandidate,
      gitSourceOnBind: () => { binds += 1; },
    });
    await fillBasics(user);
    await user.click(await screen.findByRole("radio", { name: "Desktop app" }));
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    expect(screen.getByText("If the release owner signed this exact build, add the matching release files and desktop startup proof below.")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Review installation" })).toBeNull();
    expect(screen.queryByRole("heading", { name: "candidate_validated" })).toBeNull();
    expect(screen.getByText("candidate_validated")).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    const batch = screen.getByLabelText("Release files");
    expect(batch).toHaveAttribute("multiple");
    const verify = screen.getByRole("button", { name: "Verify release files" });
    expect(verify).toBeDisabled();
    await user.upload(batch, [entryFile(), archiveFile(), startupFile()]);
    expect(screen.getByText("Release files are ready to verify.")).toBeInTheDocument();
    await waitFor(() => { expect(verify).toBeEnabled(); });
    await expectNoA11yViolations(container);
    expect(binds).toBe(0);
    expect(window.location.search).not.toMatch(/review=/);
    await user.click(verify);
    expect(binds).toBe(1);
    const review = await screen.findByRole("button", { name: "Review installation" });
    await waitFor(() => { expect(review).toBeEnabled(); });
    expect(window.location.search).not.toMatch(/review=/);
    await user.click(review);
    expect(await screen.findByText("Paint Box moves in.")).toBeInTheDocument();
  });

  it("accepts an ordinary package release with two files and no desktop proof field", async () => {
    let binds = 0;
    const { user } = renderAt("/apps/git", {
      gitSourceResult: {
        status: "staged_needs_release_signing",
        packageHandle: "",
        outstanding: ["release_signing"],
        artifact: {
          kind: "unsigned-app-package",
          name: "component.tar.gz",
          entryName: "entry.json",
          signed: false,
          startupProof: false,
        },
        guidance: "The package was built, but it is not signed yet. Nothing can be installed until the release signing owner is available.",
      },
      gitSourceBoundResult: {
        status: "artifact_verified",
        packageHandle: "gitpkg-test",
        outstanding: [],
        artifact: {
          kind: "signed-app-package",
          name: "component.tar.gz",
          entryName: "entry.signed.json",
          signed: true,
          startupProof: false,
        },
      },
      gitSourceOnBind: () => { binds += 1; },
    });
    await fillBasics(user);
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    expect(screen.queryByLabelText("Startup proof")).toBeNull();
    expect(screen.getByText("Choose entry.signed.json and component.tar.gz together from the release files.")).toBeInTheDocument();
    const batch = screen.getByLabelText("Release files");
    await user.upload(batch, [entryFile(), archiveFile(), startupFile()]);
    expect(await screen.findByRole("alert")).toHaveTextContent("These files are not part of this release: started.json.");
    const verify = screen.getByRole("button", { name: "Verify release files" });
    expect(verify).toBeDisabled();
    expect(binds).toBe(0);
    await user.upload(batch, [entryFile(), archiveFile()]);
    await waitFor(() => { expect(verify).toBeEnabled(); });
    await user.click(verify);
    expect(binds).toBe(1);
    expect(await screen.findByRole("heading", { name: "Signed and ready to review" })).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: "Review installation" })).toBeEnabled();
  });

  it("refuses missing, extra and duplicate release files locally before uploading", async () => {
    let binds = 0;
    const { user } = renderAt("/apps/git", {
      gitSourceInspection: desktopInspection,
      gitSourceResult: desktopCandidate,
      gitSourceOnBind: () => { binds += 1; },
    });
    await fillBasics(user);
    await user.click(await screen.findByRole("radio", { name: "Desktop app" }));
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    const batch = screen.getByLabelText("Release files");
    const verify = screen.getByRole("button", { name: "Verify release files" });
    await user.upload(batch, [entryFile(), archiveFile()]);
    expect(await screen.findByRole("alert")).toHaveTextContent("Some release files are missing: started.json.");
    expect(verify).toBeDisabled();
    await user.upload(batch, [entryFile(), archiveFile(), startupFile(), new File(["notes"], "other.json", { type: "application/json" })]);
    expect(await screen.findByRole("alert")).toHaveTextContent("These files are not part of this release: other.json.");
    expect(verify).toBeDisabled();
    await user.upload(batch, [entryFile(), entryFile(), archiveFile(), startupFile()]);
    expect(await screen.findByRole("alert")).toHaveTextContent("The same release file was chosen more than once: entry.signed.json.");
    expect(verify).toBeDisabled();
    expect(binds).toBe(0);
  });

  it("keeps renamed individual files separate from a batch choice and replaces it on selection", async () => {
    let binds = 0;
    const { user } = renderAt("/apps/git", {
      gitSourceInspection: desktopInspection,
      gitSourceResult: desktopCandidate,
      gitSourceOnBind: () => { binds += 1; },
    });
    await fillBasics(user);
    await user.click(await screen.findByRole("radio", { name: "Desktop app" }));
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    const verify = screen.getByRole("button", { name: "Verify release files" });
    const batch = screen.getByLabelText("Release files");
    await user.upload(batch, [entryFile(), archiveFile(), startupFile()]);
    await waitFor(() => { expect(verify).toBeEnabled(); });
    await user.click(screen.getByText("Files have other names?"));
    await user.upload(screen.getByLabelText("Signed entry"), entryFile("renamed-entry.json"));
    expect(await screen.findByRole("alert")).toHaveTextContent("Some release files are missing: component.tar.gz, started.json.");
    expect(verify).toBeDisabled();
    await user.upload(screen.getByLabelText("Component archive"), archiveFile("renamed-archive.tar.gz"));
    await user.upload(screen.getByLabelText("Startup proof"), startupFile("renamed-started.json"));
    await waitFor(() => { expect(verify).toBeEnabled(); });
    expect(screen.getByText("Release files are ready to verify.")).toBeInTheDocument();
    expect(binds).toBe(0);
    await user.click(verify);
    expect(binds).toBe(1);
  });

  it("clears chosen release files and review state for another source", async () => {
    const { user } = renderAt("/apps/git", {
      gitSourceInspection: desktopInspection,
      gitSourceResult: desktopCandidate,
    });
    await fillBasics(user);
    await user.click(await screen.findByRole("radio", { name: "Desktop app" }));
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    await user.upload(screen.getByLabelText("Release files"), [entryFile(), archiveFile(), startupFile()]);
    await waitFor(() => { expect(screen.getByRole("button", { name: "Verify release files" })).toBeEnabled(); });
    await user.click(screen.getByRole("button", { name: "Check another source" }));
    expect(await screen.findByRole("button", { name: "Review source" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Review source" }));
    expect(await screen.findByRole("heading", { name: "Source review" })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Build reviewed source" }));
    expect(await screen.findByRole("heading", { name: "Waiting for signed release files" })).toBeInTheDocument();
    await user.click(screen.getByText("Add signed release files"));
    expect(screen.getByLabelText<HTMLInputElement>("Release files").files?.length ?? 0).toBe(0);
    expect(screen.getByRole("button", { name: "Verify release files" })).toBeDisabled();
    expect(screen.queryByText("Release files are ready to verify.")).toBeNull();
  });

  it("uses fitting segmented build choices and responsive desktop platform choices", async () => {
    const { user } = renderAt("/apps/git");
    await user.click(await screen.findByRole("radio", { name: "Desktop app" }));
    expect(screen.getByRole("radio", { name: "App package" })).not.toBeChecked();
    expect(screen.getByRole("radio", { name: "Desktop app" })).toBeChecked();
    await user.click(screen.getByRole("radio", { name: "Windows" }));
    expect(screen.getByRole("radio", { name: "Windows" })).toBeChecked();
    await user.click(screen.getByRole("radio", { name: "App package" }));
    expect(screen.queryByRole("radio", { name: "Windows" })).toBeNull();
  });
});
