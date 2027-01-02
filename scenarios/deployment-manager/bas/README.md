# Nashira browser checks

Phone and wide observers navigate to the Street and then directly to `/?page=add`. They never click, submit, select an app or alter a profile. Each route must render useful controls or show the workspace access screen.

- With a verified workspace session and Deployment Manager read access, inspect the Street heading, app tray and attention area, then the searchable catalog. An empty portfolio is valid.
- Without access, inspect the access heading, explanation and recovery button. Keep the browser signed out. A pass here proves only that the access boundary rendered. Label this evidence **access screen**.
- To claim authenticated evidence, confirm the recording shows the app tray, attention area and search field. Retain the route, viewport and identity class with the recording. An observer pass alone cannot establish that the picker button works or that a user can create an app.

Run `pnpm selector:manifest` in `ui` after changing selectors. Run `test-genie registry build` from the scenario directory after changing cases. Use `workflow-health validate scenario deployment-manager` for static checks. The scenario suite exercises the registered journeys.
