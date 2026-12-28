export interface Candidate {
  id: string;
  version: string;
  source_revision: string;
  digest: string;
  checked_at: string;
  conformant: boolean;
  rehearsed: boolean;
  source_verified?: boolean;
  attested: boolean;
  reported: boolean;
  blocker?: string;
}
export interface Preparation {
  scenario: string;
  version: string;
  profile_version: number;
  eligible: boolean;
  service_client: boolean;
  tool?: string;
  coordinate?: string;
  profile_configured: boolean;
  manager_configured: boolean;
  signing_configured: boolean;
  provenance_configured: boolean;
  scanner_configured: boolean;
  candidate?: Candidate;
  linked: boolean;
  blocker?: string;
}

export type Operation = "compose" | "verify" | "qualify";
export const commit = /^(?:[a-f0-9]{40}|[a-f0-9]{64})$/;
const issues: Record<string, string> = {
  "PLG-DECL-SOURCE":
    "Add a plugin declaration to this app’s .vrooli/service.json. Choose the skills and executable the assistant should receive.",
  "PLG-DECL-STANDALONE":
    "Declare a user installer and runtime binaries in the app’s standalone plugin settings.",
  "PLG-DECL-CLIENT":
    "Build the declared executable. Check that the installer, INSTALL.md and selected skills are present.",
  "PLG-DIST-DRIFT":
    "Update the packaged skill to match the commands this app actually provides.",
  "PLG-DIST-MANIFEST":
    "Check the app’s CLI manifest and the selected skill files before packaging again.",
  "PLG-COMPOSE-SECRET":
    "The packager found a possible credential. Remove it from the source files and build again.",
  "PLG-COMPOSE-STANDALONE":
    "Build the declared files inside the app folder. The package cannot include outside files or symlinks.",
  "PLG-PACKAGE-CHANGED":
    "The saved package is missing or has changed. Make a new package.",
  "PLG-CONF-CLIENT":
    "The installer or bundled files no longer match. Rebuild the client and make a new package.",
  "PLG-REHEARSE-ISOLATE":
    "This package needs a separate installation test. Isolated tests here support Linux MCP clients with Bubblewrap.",
  "PLG-REHEARSE-COMMANDS":
    "The offline install or tool discovery failed. Check the Linux sandbox and installer before retrying.",
  "PLG-REHEARSE-EVIDENCE":
    "The evidence wasn’t confirmed. Check the profile mapping and the plugin service’s evidence permission, then try again.",
  "PLG-ATTEST-SCAN":
    "Check the scanner result and its archive digest. High or critical findings block release.",
  "PLG-ATTEST-PROVENANCE":
    "The signed build record could not confirm this app, commit and archive digest. Check the trusted key and the build pipeline’s signed provenance before trying again.",
  "PLG-ATTEST-TOOLING":
    "Check the managed signature, provenance and software inventory against this archive digest.",
  "PLG-DIST-CONFIG":
    "The release setup changed. Refresh before linking a package.",
};
export function issue(code: string) {
  return (
    issues[code] ??
    (code.startsWith("PLG-CONF-")
      ? "Read the findings in Scenario to Plugin. Fix the package and run the checks again."
      : "Check the package in Scenario to Plugin, then try again.")
  );
}

export const progress: Record<Operation, string> = {
  compose: "Packaging files and checking installation…",
  verify: "Rechecking the archive and installer…",
  qualify: "Verifying the scan and recording evidence…",
};

export function isConfigured(data?: Preparation) {
  return !!(
    data?.coordinate &&
    data.profile_configured &&
    data.manager_configured &&
    data.provenance_configured &&
    data.signing_configured &&
    data.scanner_configured
  );
}
