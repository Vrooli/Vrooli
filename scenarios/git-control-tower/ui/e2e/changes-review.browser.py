"""Exercise the built workspace entirely offline, including the Stage button."""
import argparse
import mimetypes
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("build", type=Path)
parser.add_argument("artifacts", type=Path)
parser.add_argument("--chromium", default="/usr/bin/google-chrome")
args = parser.parse_args()
build = args.build.resolve(strict=True)
args.artifacts.mkdir(parents=True, exist_ok=True)
target = "packages/desktop/workspace/src/components/notifications/preferences/NotificationDeliveryPreferences.test.tsx"
files = ["README.md", target] + [f"packages/tasks/worker-{i:05d}.ts" for i in range(14_000)]


def review(browser, width, height):
    mobile = width < 600
    context = browser.new_context(viewport=dict(width=width, height=height),
                                  has_touch=mobile, service_workers="block")
    operations = []

    def serve(route):
        url = urlparse(route.request.url)
        if url.netloc != "fixture.test":
            return route.abort()
        if route.request.method == "GET":
            asset = (build / (url.path.lstrip("/") or "index.html")).resolve()
            if asset.is_relative_to(build) and asset.is_file():
                return route.fulfill(path=asset, content_type=mimetypes.guess_type(asset)[0])
            return route.abort()
        rpc = url.path.split("/")[-1]
        if rpc in ("StageFiles", "UnstageFiles"):
            operations.append((rpc, route.request.post_data_json["paths"]))
        staged = [target] if operations and operations[-1][0] == "StageFiles" else []
        response = {
            "ListRepositories": dict(activeId="1", repos=[dict(id="1", name="Example", path="/example")]),
            "GetAuthorityStatus": dict(authenticated=True, canMutate=True),
            "GetRepoStatus": dict(branch="main", repoDir="/example",
                                  files=dict(unstaged=[f for f in files if f not in staged], staged=staged),
                                  summary=dict(unstaged=len(files)-len(staged), staged=len(staged))),
            "GetRepoDiff": dict(path=target, repoDir="/example", hasDiff=True, staged=bool(staged),
                                stats=dict(additions=1, deletions=1), hunks=[dict(
                                    oldStart=42, newStart=42, oldCount=2, newCount=2, header="delivery",
                                    lines=[" const preferences = {", "-  email: true,", "+  email: false,"])]),
            "PrepareMutation": dict(repositoryId="1", operation="repo.stage"),
            "ConfirmMutation": dict(intentId="fixture"),
            "StageFiles": dict(success=True, staged=[target]),
            "UnstageFiles": dict(success=True, unstaged=[target]),
        }.get(rpc, {})
        route.fulfill(json=response)

    context.route("**/*", serve)
    page = context.new_page()
    page.set_default_timeout(10000)
    page.goto("http://fixture.test/")
    region = page.get_by_test_id("changes-scroll-region")
    row = region.locator(f'[data-file-path="{target}"]')
    expect(row).to_be_visible()
    assert 0 < region.locator("[data-file-path]").count() < 60
    assert region.evaluate("el => el.scrollHeight > el.clientHeight && el.scrollWidth <= el.clientWidth")
    page.screenshot(path=args.artifacts / f"changes-{width}.png")
    row.tap() if mobile else row.click()
    expect(page.locator('[data-rcl-diff-row=added]')).to_contain_text("email: false")
    expect(page.locator('[data-rcl-diff-row=removed]')).to_have_attribute("data-old-line", "43")
    header = page.get_by_test_id("file-path-header")
    expect(header).to_contain_text(target.split("/")[-1])
    expect(header.locator("[data-rcl-file-path-inline-label]")).to_have_attribute("title", "/example/" + target)
    stage = page.get_by_test_id("diff-stage-file")
    expect(stage).to_be_in_viewport()
    page.screenshot(path=args.artifacts / f"diff-{width}.png")
    stage.tap() if mobile else stage.click()
    expect(stage).to_have_accessible_name("Unstage")
    expect(stage).to_be_enabled()
    page.screenshot(path=args.artifacts / f"staged-{width}.png")
    stage.tap() if mobile else stage.click()
    expect(stage).to_have_accessible_name("Stage")
    expect(stage).to_be_enabled()
    expect(header).to_contain_text(target.split("/")[-1])
    assert operations == [("StageFiles", [target]), ("UnstageFiles", [target])]
    context.close()
    print(width, "passed", len(files), "files, one staged and unstaged in memory")


with sync_playwright() as playwright:
    chromium = playwright.chromium.launch(executable_path=args.chromium)
    for dimensions in [(1280, 720), (390, 844)]:
        review(chromium, *dimensions)
    chromium.close()
