# Refine a logo idea

Open a brand, select **Logo**, then **Ideas**. Select a picture to see how it was made. **From this** opens its parent. **Change 1**, **Change 2** and later entries open related results. A new result leaves the current draft and approved version intact.

## Make a change

Choose **Refine** and use one operation.

- **Make a new idea** sends your instructions and the source image to the local Image Tools editor.
- **Remove painted area** removes a detail. Adjust the brush width and paint over the original. Clear resets the selection. The brush uploads a black and white PNG where white marks the area to remove.
- **Remove background** requests a transparent cutout.
- **Vectorize** traces a raster into an SVG. Existing vector ideas already have this format.

The first change to a file brought directly to the bench imports the original into the candidate service. Each edit creates a related candidate. Brush and background edits rasterize a vector source at 1024 pixels. The original SVG stays intact.

Use **Compare** to select two to four ideas. **Use this one** starts a draft on the bench. **Set aside** hides an idea. Show the set-aside ideas and use **Bring back** to restore one. **Target sizes** on the bench previews light and dark placements, the maskable Android safe circle and the social card.

## Local rendering

Local idea rounds use the balanced Image Tools selection policy. This takes installed models and their recent results into account. An explicit quality request can acquire a higher-ranked model. An instruction edit needs a model that supports editing, even if a text-to-image model is already installed. The first request can spend time acquiring weights. Use `image-tools jobs list` to identify the request and `image-tools jobs wait <id>` for its terminal result.

## Rehearse the workflow

Use a built UI, Python Playwright and a running Image Tools instance. From the Brand Manager API directory, these tests use a temporary copy of the legacy database and assets. Set the assets path to the archive associated with that database. Set `CHROMIUM_PATH` if the default Playwright browser is unavailable.

```sh
export BRAND_MANAGER_REHEARSAL_ROOT="$(git rev-parse --show-toplevel)"
export BRAND_MANAGER_REHEARSAL_ASSETS="$HOME/.vrooli/data/vrooli/brand-manager/assets"
go test -tags e2e . -run '^TestMigratedRefinement$' -count=1 -timeout 10m
BRAND_MANAGER_TEST_GENERATION=1 go test -tags e2e . -run '^TestMigratedRefinement$' -count=1 -timeout 10m
BRAND_MANAGER_TEST_EDITS=1 go test -tags e2e . -run '^TestMigratedRefinement$' -count=1 -timeout 18m
```

The first test checks tracing, brush removal, lineage, compare, target previews, phone layout and draft selection. The second requests a single local-only drawing, reloads the saved brand, then decodes and samples the returned image. The third removes a background and requests an instruction edit, then checks that both results link to the same original. These tests create jobs on Image Tools and leave the operator's Brand Manager library untouched.
