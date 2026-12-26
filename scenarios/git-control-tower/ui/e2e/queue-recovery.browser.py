import argparse
import json
import mimetypes
from pathlib import Path
from urllib.parse import urlparse
from playwright.sync_api import sync_playwright, expect

parser = argparse.ArgumentParser(description="Replay Rigel’s queue recovery against a built fixture.")
parser.add_argument("build", type=Path, help="Vite build output containing experience-fixtures/commit.html")
parser.add_argument("artifacts", type=Path, help="Directory for screenshots and unedited browser recordings")
parser.add_argument("--chromium", help="Optional Chromium executable for the local host")
args = parser.parse_args()
build = args.build.resolve(strict=True)
args.artifacts.mkdir(parents=True, exist_ok=True)

def serve(route):
    uri = urlparse(route.request.url)
    path = (build / uri.path.lstrip('/')).resolve()
    if uri.netloc == 'fixture.test' and path.is_relative_to(build) and path.is_file():
        return route.fulfill(path=path, content_type=mimetypes.guess_type(path)[0] or 'application/octet-stream')
    route.abort()

checks = []
with sync_playwright() as pw:
    browser = pw.chromium.launch(executable_path=args.chromium)
    for width, height in [(390, 486), (1200, 800)]:
        context = browser.new_context(
            viewport={"width": width, "height": height},
            has_touch=width < 500,
            reduced_motion="reduce",
            record_video_dir=args.artifacts,
            record_video_size={"width": width, "height": height},
        )
        context.route('**/*', serve)
        page = context.new_page()
        url = 'http://fixture.test/experience-fixtures/commit.html?state=queue-recovery'
        page.goto(url)
        page.get_by_role('button', name='Review commit outcome').wait_for()
        page.reload()
        action = page.get_by_role('button', name='Review commit outcome')
        expect(action).to_be_visible()
        # Hold each verified state briefly so a reviewer can read the recording.
        page.wait_for_timeout(1500)
        action.tap() if width < 500 else action.click()
        row = page.get_by_test_id('queued-group-row').filter(has=page.get_by_role('button', name='The commit did not happen'))
        expect(row).to_be_visible()
        expect(row.locator('[data-queue-group-trigger]')).to_be_focused()
        expect(page.get_by_test_id('fixture-queue-resolution')).to_have_text('')
        page.screenshot(path=args.artifacts / f'queue-recovery-{width}x{height}.png')
        page.wait_for_timeout(2500)
        row.get_by_role('button', name='The commit did not happen').click()
        expect(page.get_by_test_id('fixture-queue-resolution')).to_have_text('fixture-unresolved')
        expect(page.get_by_test_id('fixture-commit-submission')).to_have_text('')
        page.wait_for_timeout(1500)
        video = page.video
        context.close()
        recording = args.artifacts / f"queue-recovery-{width}x{height}.webm"
        Path(video.path()).replace(recording)
        checks.append({
            "viewport": [width, height],
            "resolution": "fixture-unresolved",
            "focus": "unresolved group",
            "newCommit": False,
            "recording": str(recording),
        })
    browser.close()
print(json.dumps(checks, indent=2))
