# Campaign journeys

Device Control runs the browser graphs. Workflow Health reads their execution
modes, checks action safety, and requires proven routed isolation for the click
that opens a campaign.

| Check | Owner and fixture |
| --- | --- |
| Populated dashboard and title | `cases/02-web-interface/ui/campaign-dashboard.json` observes a workspace with at least one campaign. |
| Campaign detail | `flows/01-new-user/happy-path.json` requires an isolated campaign named `new-user` with tracked files and one recorded visit. It opens the campaign card and verifies file rows. |
| First visit and coverage | `api/campaign_journey_test.go` creates a disposable project and campaign, syncs files, records a visit, verifies prioritization and coverage, then deletes the campaign. |
| CLI lifecycle | `cli/campaign_journey_test.go` exercises create, list, get, sync, visit, least-visited and delete against a local HTTP fixture. |

The native tests exercise HTTP and CLI operations independently. Their temporary
data expires with the test process and cannot seed a browser run. The detail
check requires a separately provisioned isolated workspace.
