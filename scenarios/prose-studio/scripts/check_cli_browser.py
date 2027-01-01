#!/usr/bin/env python3
"""Prove the production CLI and built browser share one disposable desk [REQ:PS-P0-044].

Run with CHROMIUM_BIN if needed and an explicit operator-supplied public
article JSON source (no implicit host path is assumed):

    python3 scripts/check_cli_browser.py /path/to/public-article.json

The script starts the existing TestBrowserDesk fixture with a disposable
database and the built ui/dist, builds the production CLI, edits through the
browser, reads the saved text through the CLI, saves inert CLI feedback without
generation, and restores a snapshot through the CLI before reloading the browser.
It logs commands and response fields only, never manuscript bodies.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import time
import uuid
from urllib.parse import urlparse

import requests
from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[1]


def log(message: str) -> None:
    print(message, flush=True)


def run_cli(binary: Path, home: Path, base: str, args: list[str]) -> object:
    command = [str(binary), "--api-base", base, *args]
    log("CLI: " + " ".join(command))
    # Isolated HOME and no proxy/token variables: loopback local use only.
    env = {
        "PATH": os.environ.get("PATH", "/usr/bin:/bin"),
        "HOME": str(home),
        "TMPDIR": str(home),
        "NO_PROXY": "*",
        "no_proxy": "*",
    }
    result = subprocess.run(command, capture_output=True, text=True, env=env, timeout=30)
    if result.returncode != 0:
        detail = (result.stderr or result.stdout).strip().replace("\n", " ")[:240]
        raise RuntimeError(f"CLI exited {result.returncode} for {args[0]}: {detail}")
    try:
        return json.loads(result.stdout)
    except json.JSONDecodeError as error:
        raise RuntimeError(f"CLI {args[0]} did not return JSON: {error}") from error


def load_article(source: Path) -> dict:
    data = json.loads(source.read_text(encoding="utf-8"))
    pieces = [item for item in data.get("pieces", []) if item.get("title") and item.get("text")]
    if not pieces:
        raise RuntimeError("source JSON has no article pieces with title and text")
    fmt = data.get("format") or "article"
    return {
        "title": data.get("title") or pieces[0]["title"],
        "artwork": data.get("artwork") or fmt,
        "format": fmt,
        "pieces": [
            {
                "title": item["title"],
                "format": item.get("format") or fmt,
                "brief": item.get("brief", ""),
                "text": item["text"],
            }
            for item in pieces
        ],
    }


def expect_json_post(base: str, path: str, body: dict, *, headers: dict | None = None) -> dict:
    response = requests.post(
        base + "/api/v1/studio" + path,
        json=body,
        headers=headers or {},
        timeout=30,
    )
    if response.status_code != 200:
        raise RuntimeError(f"POST {path} returned {response.status_code}")
    return response.json()


def start_fixture(temp: Path):
    dist = ROOT / "ui" / "dist"
    if not (dist / "index.html").is_file():
        raise RuntimeError("build the UI first: ui/dist/index.html is missing")
    (temp / "dist").symlink_to(dist.resolve(strict=True), target_is_directory=True)
    marker = temp / "url"
    fixture_log = temp / "fixture.log"
    handle = fixture_log.open("w", encoding="utf-8")
    process = subprocess.Popen(
        ["go", "test", "-count=1", "-timeout=3m", "-run", "^TestBrowserDesk$", "."],
        cwd=ROOT / "api",
        env={**os.environ, "PROSE_BROWSER_TEST_DIR": str(temp)},
        stdout=handle,
        stderr=subprocess.STDOUT,
    )
    try:
        while not marker.is_file():
            if process.poll() is not None:
                handle.close()
                raise RuntimeError("Browser fixture failed to start: " + fixture_log.read_text(encoding="utf-8")[-1500:])
            time.sleep(0.1)
        return process, marker, handle, marker.read_text(encoding="utf-8")
    except Exception:
        if process.poll() is None:
            process.kill()
        handle.close()
        raise


def stop_fixture(process, marker: Path, handle) -> None:
    marker.unlink(missing_ok=True)
    try:
        code = process.wait(timeout=20)
    except subprocess.TimeoutExpired:
        process.kill()
        process.wait(timeout=10)
        code = process.returncode
    handle.close()
    if code:
        raise RuntimeError(f"Browser fixture failed ({code})")


def check(source: Path) -> None:
    article = load_article(source)
    with tempfile.TemporaryDirectory(prefix="prose-cli-browser-") as folder:
        temp = Path(folder)
        cli_bin = temp / "bin" / "prose-studio"
        cli_bin.parent.mkdir(parents=True)
        log("Build CLI: go build -o <temp>/prose-studio .")
        build = subprocess.run(
            ["go", "build", "-o", str(cli_bin), "."],
            cwd=ROOT / "cli",
            capture_output=True,
            text=True,
        )
        if build.returncode != 0:
            raise RuntimeError("CLI build failed: " + (build.stderr or build.stdout)[-1200:])

        process, marker, handle, base = start_fixture(temp)
        log(f"Fixture: disposable loopback {base}")
        try:
            parsed = urlparse(base)
            if parsed.hostname not in ("127.0.0.1", "localhost"):
                raise RuntimeError("fixture must be a loopback URL")

            project = expect_json_post(base, "/projects", article)
            piece_id = project["pieces"][0]["id"]
            seeded_response = requests.get(base + "/api/v1/studio/pieces/" + piece_id, timeout=30)
            if seeded_response.status_code != 200:
                raise RuntimeError(f"GET seeded piece returned {seeded_response.status_code}")
            piece = seeded_response.json()
            original = piece["text"]
            if original != article["pieces"][0]["text"]:
                raise RuntimeError("seeded piece lost the source article text")
            log(
                f"Seed: projectId={project['id']} pieceId={piece_id} "
                f"pieces={len(project['pieces'])} generation={piece['generation']} "
                f"titleChars={len(article['title'])} textChars={len(original)} textMatch=true"
            )

            snapshot = expect_json_post(
                base,
                f"/pieces/{piece_id}/versions",
                {"label": "Baseline before CLI browser proof"},
                headers={
                    "If-Match": f'"{piece["generation"]}"',
                    "Idempotency-Key": str(uuid.uuid4()),
                },
            )
            baseline_revision = snapshot["headId"]
            baseline_generation = snapshot["generation"]
            if snapshot["text"] != original or baseline_generation != piece["generation"] + 1:
                raise RuntimeError("baseline snapshot did not preserve text and advance generation")
            log(
                f"Snapshot: pieceId={snapshot['id']} revisionId={baseline_revision} "
                f"generation={baseline_generation} textMatch=true"
            )

            home = temp / "cli-home"
            home.mkdir()
            with sync_playwright() as playwright:
                browser = playwright.chromium.launch(executable_path=os.environ.get("CHROMIUM_BIN"))
                context = browser.new_context(locale="en-US", viewport={"width": 1280, "height": 900})
                page = context.new_page()
                page.set_default_timeout(12000)
                observed_urls: list[str] = []
                page_errors: list[str] = []
                page.on("request", lambda request: observed_urls.append(request.url))
                page.on("pageerror", lambda error: page_errors.append(str(error)))

                page.goto(base + "/pieces/" + piece_id + "/write")
                body = page.get_by_role("textbox", name="Manuscript")
                expect(body).to_be_visible()
                expect(body).to_have_value(original)

                edit_marker = "CLI browser proof " + uuid.uuid4().hex
                edited = original + "\n\n" + edit_marker + "."
                working_path = f"/api/v1/studio/pieces/{piece_id}/working"
                with page.expect_response(
                    lambda response: response.request.method == "PUT"
                    and response.url.endswith(working_path)
                    and response.status == 200,
                    timeout=15000,
                ) as pending_save:
                    body.fill(edited)
                saved = pending_save.value.json()
                if saved["id"] != piece_id or saved["text"] != edited:
                    raise RuntimeError("browser save did not return the edited text")
                if saved["generation"] != baseline_generation + 1:
                    raise RuntimeError("browser save did not advance the working generation")
                expect(page.locator("#wc")).to_contain_text("Saved")
                log(
                    f"Browser save: pieceId={saved['id']} generation={saved['generation']} "
                    f"headId={saved['headId']} textChars={len(saved['text'])} textMatch=true"
                )

                opened = run_cli(cli_bin, home, base, ["write", "desk", "open", "--piece", piece_id])
                if (
                    opened["id"] != piece_id
                    or opened["projectId"] != project["id"]
                    or opened["text"] != edited
                    or opened["generation"] != saved["generation"]
                ):
                    raise RuntimeError("CLI open did not read the exact browser saved text")
                log(
                    f"CLI open: id={opened['id']} projectId={opened['projectId']} "
                    f"generation={opened['generation']} headId={opened['headId']} "
                    f"textChars={len(opened['text'])} textMatch=true"
                )

                note = (
                    "Inert integration note: do not generate, call a model, or change the text. "
                    "Keep this feedback saved for the CLI and browser proof."
                )
                passage = edit_marker + "."
                feedback = run_cli(
                    cli_bin,
                    home,
                    base,
                    [
                        "write", "desk", "feedback",
                        "--piece", piece_id,
                        "--generation", str(opened["generation"]),
                        "--message", note,
                        "--passage", passage,
                        "--save-only",
                        "--key", "cli-inert-feedback-" + uuid.uuid4().hex,
                    ],
                )
                if (
                    feedback["pieceId"] != piece_id
                    or feedback["message"] != note
                    or feedback.get("passage") != passage
                    or feedback["status"] != "saved"
                    or feedback.get("runId")
                    or feedback["generation"] != opened["generation"] + 1
                ):
                    raise RuntimeError(
                        "CLI feedback was not saved as an inert no-generation request: "
                        f"pieceMatch={feedback['pieceId'] == piece_id} "
                        f"generation={feedback['generation']} expectedGeneration={opened['generation'] + 1} "
                        f"messageMatch={feedback['message'] == note} "
                        f"passageMatch={feedback.get('passage') == passage} "
                        f"status={feedback['status']} runId={feedback.get('runId')!r}"
                    )
                log(
                    f"CLI feedback: requestId={feedback['id']} pieceId={feedback['pieceId']} "
                    f"generation={feedback['generation']} baseId={feedback['baseId']} "
                    f"status={feedback['status']} runId={feedback.get('runId', '')!r} "
                    "messageMatch=true passageMatch=true"
                )

                listed = run_cli(cli_bin, home, base, ["write", "desk", "requests", "--piece", piece_id])
                matching = [item for item in listed if item["id"] == feedback["id"]]
                if len(matching) != 1 or matching[0]["status"] != "saved" or matching[0].get("runId"):
                    raise RuntimeError("CLI request listing did not show the inert saved feedback")
                log(
                    f"CLI requests: count={len(listed)} requestId={matching[0]['id']} "
                    f"status={matching[0]['status']} hasRun={bool(matching[0].get('runId'))}"
                )

                restored = run_cli(
                    cli_bin,
                    home,
                    base,
                    [
                        "write", "desk", "restore",
                        "--piece", piece_id,
                        "--revision", baseline_revision,
                        "--generation", str(feedback["generation"]),
                        "--key", "cli-restore-" + uuid.uuid4().hex,
                    ],
                )
                if (
                    restored["id"] != piece_id
                    or restored["text"] != original
                    or restored["generation"] != feedback["generation"] + 1
                    or restored["headId"] == baseline_revision
                ):
                    raise RuntimeError("CLI restore did not create a child at the original text")
                log(
                    f"CLI restore: id={restored['id']} generation={restored['generation']} "
                    f"headId={restored['headId']} revisionId={baseline_revision} "
                    f"textChars={len(restored['text'])} textMatch=true"
                )

                after = run_cli(cli_bin, home, base, ["write", "desk", "open", "--piece", piece_id])
                if after["text"] != original or after["generation"] != restored["generation"]:
                    raise RuntimeError("CLI open did not read the restored text")

                page.reload()
                body = page.get_by_role("textbox", name="Manuscript")
                expect(body).to_be_visible()
                expect(body).to_have_value(original)
                if body.input_value() != original:
                    raise RuntimeError("reloaded browser did not show the CLI restored text")
                if page_errors:
                    raise RuntimeError("browser reported page errors: " + "; ".join(page_errors)[:300])
                if context.cookies():
                    raise RuntimeError("browser unexpectedly held cookies")
                if not observed_urls or any(not url.startswith(base + "/") and url != base for url in observed_urls):
                    raise RuntimeError("browser reached outside the disposable loopback fixture")
                log(
                    f"Browser reload: pieceId={piece_id} generation={restored['generation']} "
                    f"textMatch=true editMarkerPresent=false requests={len(observed_urls)} "
                    "loopbackOnly=true cookies=0 pageErrors=0"
                )
                browser.close()
        finally:
            stop_fixture(process, marker, handle)
    log("Production CLI and built browser shared state proof passed [PS-P0-044].")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "source",
        type=Path,
        help="operator-supplied public article JSON with title and text pieces",
    )
    args = parser.parse_args()
    check(args.source)
