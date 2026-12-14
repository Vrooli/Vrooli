"""Exercise native Chromium EventSource, React subscription and Connect repair on loopback."""
import argparse
import json
import os
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from time import monotonic
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from tempfile import TemporaryDirectory
from threading import Event, Thread
from urllib.parse import parse_qs, urlsplit

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[2]
BUILD = """
import {archiveReader} from './tests/e2e/archive-reader.mjs';
archiveReader('tests/e2e/stream-fixture.tsx');
import {build} from 'vite';
import {fileViewer} from '@vrooli/file-viewer/vite';
import {browserWarning} from './tests/e2e/archive-drafts.mjs';
import {resolveWorkspaceProtos} from './scripts/proto-resolve.mjs';
const resolve = resolveWorkspaceProtos();
await build({resolve, configFile:false, plugins:[fileViewer()], publicDir:false, logLevel:'error', esbuild:{jsx:'automatic'},
  build:{target:'esnext',outDir:process.argv[1], lib:{entry:'tests/e2e/stream-fixture.tsx',formats:['es'],fileName:()=> 'probe.js'},
    rollupOptions:{onwarn:browserWarning,output:{inlineDynamicImports:true}}}, define:{'process.env.NODE_ENV':'"production"'}});
"""
SESSION = "browser-session"
IMPORTED = "wc-archive-antigravity-8aa51193-cafe4812"


def row(seq):
    return dict(id=f"msg-{seq}", sessionId=SESSION, sequence=seq, kind="message", author="agent", createdAt="2026-12-10T18:00:00Z", role="assistant", text=f"reply-{seq}")


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def reply(self, kind, body):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def send_event(self, kind, data, cursor=None):
        prefix = f"id:{cursor}\n" if cursor else ""
        self.wfile.write(f"{prefix}event:{kind}\ndata:{json.dumps(data)}\n\n".encode())
        self.wfile.flush()

    def message(self, seq):
        self.send_event("conversation_event", dict(id=70+seq, session_id=SESSION,
                        kind="conversation_event", sequence=seq, payload=row(seq)), 70+seq)

    def do_GET(self):
        url = urlsplit(self.path)
        if url.path == "/":
            return self.reply("text/html", b'<!doctype html><meta name="viewport" content="width=device-width, initial-scale=1"><link rel="stylesheet" href="/probe.css"><body style="margin:0"><div id="root"></div><script type=module src="/probe.js"></script>')
        if url.path == "/api/v1/auth/subscription/access-token":
            return self.reply("application/json", b'{"access_token":"local-fixture","expires_at":"2099-01-01T00:00:00Z"}')
        if url.path == "/probe.css":
            return self.reply("text/css", self.server.css)
        if url.path == "/probe.js":
            return self.reply("text/javascript", self.server.bundle)
        if not url.path.endswith("/events/stream"):
            return self.send_error(404)
        query = parse_qs(url.query)
        self.server.connections.append(query)
        first = len(self.server.connections) == 1
        if self.server.stall and len(self.server.connections) == 2:
            # Accept the request but never return headers. Verify that Chromium
            # releases this socket before the tab closes, even on a retry.
            self.server.waiting.set()
            self.connection.settimeout(15)
            try:
                if self.connection.recv(1):
                    return
            except ConnectionResetError:
                pass
            self.server.released.set()
            return
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        self.send_event("heartbeat", {})
        if first:
            self.message(1)
            # Keep TCP open but send no more bytes. The browser sees no error.
        else:
            # The retained ring lost message 2. Recover it through Connect while
            # replay and a subsequent live message continue on the same stream.
            self.send_event("conversation_out_of_sync", dict(id=0, kind="conversation_out_of_sync",
                                                              session_id=SESSION, payload={}))
            self.message(3)
            if self.server.continue_live.wait(15):
                self.message(4)
        self.server.stop_streams.wait()

    def do_POST(self):
        if self.path.endswith(("SnippetsService/ListSnippets", "HandoffRulesService/ListRules")):
            return self.reply("application/json", b"{}")
        if self.path.endswith("SessionsService/ListArchived"):
            session = dict(id="archived-1", paneName="Saved work", agentType="codex", restoreState=2,
                           archivedAt="2026-12-11T00:00:00Z", messageCount=2)
            terminal = dict(id="shell", paneName="Build shell", agentType="none", restoreState=3,
                            archivedAt="2026-12-10T00:00:00Z", cwd="/workspace/project")
            return self.reply("application/json", json.dumps(dict(sessions=[session, terminal], total=2)).encode())
        if self.path.endswith("ContinuityService/Health"):
            return self.reply("application/json", b"{}")
        if self.path.endswith("ContinuityService/Search"):
            request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
            matches = []
            if (request.get("agentType") == "antigravity" and request.get("query") == "reply"
                    and request.get("role") == "user" and request.get("lifecycleState") == "any"):
                matches = [dict(eventId="import-2", sessionId=IMPORTED, sequence=2, role="user",
                                createdAt="2026-12-11T18:00:00Z", occurredAt="2026-12-10T18:00:00Z",
                                excerpt="reply-2", lifecycleState="archived")]
            return self.reply("application/json", json.dumps(dict(matches=matches, totalMatches=len(matches),
                              distinctSessions=len(matches))).encode())
        if not self.path.endswith("ConversationService/Get"):
            return self.send_error(404)
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        self.server.reads.append(request)
        if request.get("sessionId") in ("archived-1", IMPORTED):
            session = request["sessionId"]
            prefix = "import" if session == IMPORTED else "msg"
            events = [dict(row(i), sessionId=session, id=f"{prefix}-{i}") for i in (1, 2)]
            if session == IMPORTED:
                events[1].update(role="user", author="user")
                # Search selects a historical reply. A normal tail read
                # would also include the later message.
                events.append(dict(row(3), sessionId=session, id="import-3"))
                since = int(request.get("sinceSequence", 0))
                before = int(request.get("beforeSequence", 0))
                if since:
                    events = [event for event in events if event["sequence"] > since][:int(request["limit"])]
                elif before:
                    events = [event for event in events if event["sequence"] < before]
                return self.reply("application/json", json.dumps(dict(sessionId=session, events=events,
                                  totalCount=3, hasMore=bool(since), oldestSequence=events[0]["sequence"],
                                  newestSequence=events[-1]["sequence"])).encode())
            return self.reply("application/json", json.dumps(dict(sessionId=session, events=events,
                              totalCount=2, oldestSequence=1, newestSequence=2)).encode())
        since = int(request.get("sinceSequence", 0))
        # Snapshot predates replay. Only the stream can supply replies 3 and 4.
        latest = 2 if len(self.server.connections) >= 2 else 0
        events = [row(seq) for seq in range(1, latest + 1) if seq > since]
        self.reply("application/json", json.dumps(dict(sessionId=SESSION, events=events,
                   totalCount=latest, oldestSequence=min(latest, 1), newestSequence=latest)).encode())


def run(bundle, css, width, *, stall=False):
    with ThreadingHTTPServer(("127.0.0.1", 0), Handler) as server, sync_playwright() as playwright:
        server.bundle, server.css = bundle, css
        server.connections, server.reads = [], []
        server.stall, server.waiting, server.released = stall, Event(), Event()
        server.stop_streams, server.continue_live = Event(), Event()
        Thread(target=server.serve_forever, daemon=True).start()
        try:
            browser = playwright.chromium.launch(executable_path=os.getenv("CHROME_BIN"))
            page = browser.new_page(is_mobile=width < 896, viewport={"width": width, "height": 844})
            page.set_default_timeout(8000)
            errors = []
            page.on("pageerror", lambda error: errors.append(str(error)))
            page.on("response", lambda res: errors.append((res.status, res.url)) if res.status >= 400 else None)
            page.clock.install()
            page.goto(f"http://127.0.0.1:{server.server_port}/")

            pane = page.locator("main[data-generation]")

            def expect_reader_space(drawer):
                available = drawer.evaluate("el => el.clientHeight")
                used = pane.evaluate("el => el.clientHeight")
                print(f"Reader {width}px uses {used}/{available}px ({used/available:.1%})")
                header = drawer.locator("header").evaluate("el => el.offsetHeight")
                assert used + header == available, (used, header, available)
                assert used >= .90 * available, (available, used)

            def expect_messages(count):
                for seq in range(1, count + 1):
                    text = pane.get_by_test_id(f"msg-card-msg-{seq}").get_by_text(f"reply-{seq}", exact=True)
                    expect(text).to_be_in_viewport()
                ids = pane.locator("[data-event-id]").evaluate_all("nodes => nodes.map(n => n.dataset.eventId)")
                assert ids == [f"msg-{seq}" for seq in range(1, count + 1)], ids

            expect_messages(1)
            page.clock.fast_forward(46000)
            if stall:
                assert server.waiting.wait(5), "retry did not reach the server"
                page.clock.fast_forward(60000)
                assert not server.released.is_set(), "native retry cut short"
                page.clock.fast_forward(31000)
                assert server.released.wait(5), "stalled handshake leaked its socket"
            expect_messages(3)
            server.continue_live.set()
            expect_messages(4)
            assert pane.get_attribute("data-generation") == "2"
            assert pane.get_attribute("data-gap") == "false"
            assert server.connections == [{"heartbeat": ["event"]},
                *([{"heartbeat": ["event"], "last_event_id": ["71"]}] * (2 if stall else 1))], server.connections
            assert any(req.get("sessionId") == SESSION for req in server.reads), server.reads
            assert not errors, errors
            print(f"PASS {width}px: {len(server.connections)} requests, cursor 71, repaired reply 2, replayed reply 3, live reply 4")
            page.goto(f"http://127.0.0.1:{server.server_port}/?archive")
            item = page.get_by_test_id("archive-session-archived-1")
            item.click()
            pane = page.get_by_test_id("archive-drawer").locator('[data-read-only="true"]')
            expect_messages(2)
            expect(page.locator("[data-rcl-collection-reader]")).to_have_count(1)
            # Desktop drawers can have phone-sized readers. Check the physical
            # rail center for every marker size without changing React state.
            pane.get_by_test_id("messages-scroll").evaluate("""scroll => {
              const row = scroll.querySelector('[data-timeline-kind]').cloneNode(false)
              scroll.append(row)
              try {
                const gutter = scroll.clientWidth >= 768 ? 28 : 22
                for (const kind of ['assistant', 'user', 'work', 'notice', 'echo']) {
                  row.dataset.timelineKind = kind
                  const center = pseudo => {
                    const style = getComputedStyle(row, pseudo)
                    return parseFloat(style.insetInlineStart) + parseFloat(style.width) / 2
                  }
                  if (parseFloat(getComputedStyle(row).paddingInlineStart) !== gutter ||
                      center('::before') !== center('::after')) {
                    throw Error(kind + ' timeline misaligned at ' + scroll.clientWidth)
                  }
                }
              } finally { row.remove() }
            }""")
            drawer = page.get_by_test_id("archive-drawer")
            expect(drawer.locator("header")).to_contain_text("Read-only")
            expect(drawer.get_by_test_id("archive-reopen")).to_have_count(0)
            drawer.evaluate("el => Promise.all(el.getAnimations().map(a => a.finished))")
            expect_reader_space(drawer)
            if width == 1200:
                # A window resize must preserve the virtualizer and reading position.
                scroll = pane.get_by_test_id("messages-scroll").element_handle()
                for resized in (895, 390, 896, width):
                    page.set_viewport_size({"width": resized, "height": 844})
                    back = drawer.get_by_test_id("archive-back")
                    if resized < 896:
                        expect(back).to_be_visible()
                    else:
                        expect(item).to_be_in_viewport()
                        expect(back).to_be_hidden()
                    expect_messages(2)
                    assert scroll.evaluate("el => el.isConnected"), resized
                    assert pane.evaluate("el => el.scrollWidth <= el.clientWidth"), resized
            if width < 896:
                available = drawer.evaluate("el => el.clientHeight")
                # Tablet drawers retain the same inset on all four edges.
                bounds = drawer.bounding_box()
                assert bounds["y"] == (0 if width < 768 else bounds["x"]), bounds
                assert available + 2 * bounds["y"] == page.viewport_size["height"], available
                page.get_by_test_id("archive-back").click()
                expect(item).to_be_in_viewport()
                expect(page.locator("[data-rcl-collection-key]").filter(has=item)).to_be_focused()
            page.get_by_test_id("archive-session-shell").click()
            expect(page.get_by_role("heading", name="Terminal session", exact=True)).to_be_in_viewport()
            expect(page.get_by_test_id("messages-scroll")).to_have_count(0)
            context = page.locator("[data-rcl-collection-reader] [role=region]").first
            assert context.evaluate("el => getComputedStyle(el).maxBlockSize") == "100%"
            expect(page.get_by_test_id("archive-reopen")).to_have_count(0)
            assert not any(req.get("sessionId") == "shell" for req in server.reads)
            assert not errors, errors
            print(f"PASS {width}px archive reader and terminal summary")
            page.goto(f"http://127.0.0.1:{server.server_port}/?archive")
            page.get_by_test_id("archive-search-mode").select_option("text")
            page.get_by_test_id("archive-filters").click()
            provider = page.get_by_test_id("archive-agent-filter")
            provider.select_option("antigravity")
            page.get_by_text("My messages", exact=True).click()
            page.get_by_text("All lifecycle states", exact=True).click()
            page.get_by_test_id("archive-search-input").fill("reply")
            hit = page.get_by_test_id("archive-hit-import-2")
            expect(hit).to_contain_text("cafe4812 · Antigravity")
            expect(hit).to_be_in_viewport()
            hit.click()
            expect(pane.get_by_test_id("msg-card-import-2")).to_be_in_viewport()
            reads = [req for req in server.reads if req.get("sessionId") == IMPORTED]
            assert [(int(r.get("sinceSequence", 0)), int(r.get("beforeSequence", 0))) for r in reads] == [(1, 0), (0, 3)], reads
            expect(pane.get_by_test_id("msg-card-import-3")).to_have_count(0)
            drawer = page.get_by_test_id("archive-drawer")
            title = "Antigravity" if width < 896 else "Antigravity · Native archive"
            expect(drawer.locator("header").get_by_test_id("native-archive-heading")).to_have_text(title)
            expect(drawer.get_by_text("Antigravity · Native archive", exact=True)).to_have_count(int(width >= 896))
            expect(drawer.locator("header")).to_contain_text("Read-only")
            expect(drawer.locator("header").get_by_text("none", exact=True)).to_have_count(0)
            if width < 896:
                expect(drawer.locator("header")).to_contain_text("cafe4812")
            expect_reader_space(drawer)
            expect(page.get_by_test_id("archive-reopen")).to_have_count(0)
            if width < 896:
                page.get_by_test_id("archive-back").click()
                expect(hit).to_be_in_viewport()
                expect(provider).to_have_value("antigravity")
            assert not errors, errors
            print(f"PASS {width}px imported message search and read-only transcript")
            if width == 390:
                page.goto(f"http://127.0.0.1:{server.server_port}/?locale")
                field = page.get_by_role("searchbox")
                field.evaluate("el => el.style.cssText = 'flex:none;width:100px;inline-size:100px'")
                for code, label in [("en", "Search"), ("ja", "検索"), ("ar", "بحث"), ("en", "Search")]:
                    page.get_by_role("button", name=code, exact=True).evaluate("el => el.click()")
                    expect(page.locator("html")).to_have_attribute("lang", code)
                    expect(field).to_have_accessible_name(label)
                    expect(field).to_have_attribute("placeholder", label)
                    expect(page.locator("output")).to_have_text(code)
                field.fill("saved query")
                page.get_by_role("button", name="ar", exact=True).evaluate("el => el.click()")
                expect(field).to_have_accessible_name("بحث")
                expect(field).to_be_focused()
                expect(field).to_have_value("saved query")
                assert not errors, errors
                print("PASS mounted RCL locale switch, compact hint, focus and query")
            browser.close()
        finally:
            server.stop_streams.set()
            server.shutdown()


def playwright_chromium_path():
    with sync_playwright() as pw:
        return pw.chromium.executable_path


def run_go_browser(out, archive=False):
    # The Go tests swap HOME to isolate the native agents. Keep Playwright
    # discoverable without pointing the agents at the operator's profile.
    env = dict(os.environ, WC_TEST_MESSAGES_BUNDLE=out, WC_TEST_PYTHON=sys.executable,
               WC_TEST_PYTHONPATH=os.pathsep.join(p for p in sys.path if os.path.isabs(p)))
    tests = ["TestNative" + name + "RecoveryRoundTrip" for name in ("Claude", "Codex", "Grok", "OpenCode")]
    tests.append("TestNativeOpenCodeInteractiveRecovery")
    if archive:
        tests = ["TestArchiveBrowserPerformance"]
    result = subprocess.run(["go", "test", ".", "-run", "^(" + "|".join(tests) + ")$",
                             "-v", "-count=1", "-timeout=5m"], cwd=ROOT.parent / "api",
                            env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    print(result.stdout)
    result.check_returncode()
    if archive:
        if "PASS: TestArchiveBrowserPerformance" not in result.stdout or "archive timings" not in result.stdout:
            raise RuntimeError("Missing archive timing evidence")
        return
    if result.stdout.count("Native recovery replay verified from reopened SQLite receipt") != 6:
        raise RuntimeError("Expected six durable retries across Claude, Grok and both OpenCode modes")
    if result.stdout.count("Native owner loss visible with transcript intact") != 1:
        raise RuntimeError("Missing live Codex disconnect verification")
    if result.stdout.count("Messages pane verified before follow-up, live and after reload") != 8:
        raise RuntimeError("Expected eight resumed turns in Chromium across the native suite")
    for test in tests:
        if f"--- PASS: {test} " not in result.stdout:
            raise RuntimeError(f"{test} did not pass. Check the WC_TEST provider paths.")


def run_experience(journey, screenshots, variants):
    fixtures = ROOT / "tests/e2e/experience"
    started = monotonic()
    with TemporaryDirectory(prefix="wc-review-") as tmp, ThreadPoolExecutor(max_workers=2) as workers:
        build = Path(tmp).resolve()
        output = screenshots.resolve() if screenshots else build / "screenshots"
        output.mkdir(parents=True, exist_ok=True)

        def compile_target(target, variant="installed"):
            hub = target == "hub"
            check = "archive" if target == "archive" else "packet"
            cwd = ROOT.parents[1] / "notification-hub/ui" if hub else ROOT
            destination = build / variant / target
            start = monotonic()
            subprocess.run(["node", fixtures / f"build-{check}.mjs", destination, target],
                           cwd=cwd, env=dict(os.environ, WC_DRAWER_DRAFT="1" if variant == "button-draft" else "0"), check=True)
            print(f"Built {destination.relative_to(build)} in {monotonic()-start:.1f}s", flush=True)

        for check in ("archive", "packet"):
            if journey != "all" and journey != check:
                continue
            # Only Notification Hub has a draft override. The host must be
            # byte-identical on both sides of that comparison.
            host = workers.submit(compile_target, "archive" if check == "archive" else "console")
            builds = {name: workers.submit(compile_target, "hub", name) for name in variants} if check == "packet" else {"installed": None}
            host.result()
            for name, task in builds.items():
                if task:
                    task.result()
                env = dict(os.environ, WC_REVIEW_BUILD=str(build / "installed"),
                           WC_REVIEW_HUB=str(build / name / "hub"), WC_REVIEW_OUTPUT=str(output),
                           WC_REVIEW_SOURCE=name)
                print(f"Checking synthetic {check} with {name} imports", flush=True)
                subprocess.run([sys.executable, "-u", fixtures / f"check-{check}.py"],
                               cwd=ROOT, env=env, check=True)
                print(f"PASS synthetic {name} {check} experience", flush=True)
        print(f"Experience fixtures and checks took {monotonic()-started:.1f}s", flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--archive-performance", action="store_true", help="measure Archive with a temporary SQLite database")
    mode.add_argument("--check-native", action="store_true", help="list selected native executables without launching them")
    mode.add_argument("--native", action="store_true", help="exercise installed agents with loopback models")
    mode.add_argument("--experience", nargs="?", choices=["all", "archive", "packet"], const="all",
                      help="run offline archive and Attention checks, plus stream recovery with all")
    parser.add_argument("--paired", action="store_true", help="compare installed and draft Hub Button in the packet journey")
    parser.add_argument("--screenshots", type=Path, help="retain synthetic experience screenshots here")
    args = parser.parse_args()
    if not __debug__:
        parser.error("Run without Python optimization so browser assertions are enabled")
    if args.screenshots and not args.experience:
        parser.error("--screenshots requires --experience")
    if args.paired and (args.native or args.check_native or args.archive_performance):
        parser.error("--paired supports stream recovery and experience checks only")
    from native_tools import native_tools
    try:
        tools = native_tools(os.environ, playwright_chromium_path(), agents=args.native or args.check_native)
    except ValueError as error:
        parser.error(str(error))
    for name, path in tools.items():
        print(name, path, flush=True)
    if args.check_native:
        sys.exit(0)
    os.environ.update(tools)
    variants = ("installed", "button-draft") if args.paired else ("button-draft" if os.getenv("WC_DRAWER_DRAFT") == "1" else "installed",)
    if args.experience:
        run_experience(args.experience, args.screenshots, variants)
        if args.experience != "all":
            sys.exit(0)
    print("Building synthetic Messages fixture with installed imports", flush=True)
    with TemporaryDirectory() as out:
        subprocess.run(["node", "--input-type=module", "-e", BUILD, out], cwd=ROOT, check=True)
        css = b"\n".join(f.read_bytes() for f in Path(out).glob("*.css"))
        assert css, "Messages pane styles missing from browser build"
        if args.native or args.archive_performance:
            run_go_browser(out, args.archive_performance)
        else:
            bundle = (Path(out) / "probe.js").read_bytes()
            for width in (320, 390, 820, 895, 896, 1200):
                run(bundle, css, width, stall=width in (390, 1200))
