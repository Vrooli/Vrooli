"""Exercise the served tool contract in disposable homes. Emit JSON on stdout."""
import argparse
from hashlib import sha256
from io import BytesIO
import json
import os
from pathlib import Path
from random import Random
import struct
import subprocess
import sys
import tempfile
from time import monotonic
import uuid
import xml.etree.ElementTree as ET
from zipfile import ZipFile

from PIL import Image, ImageChops, ImageDraw, ImageFont
import requests

ROOT = Path(__file__).resolve().parents[1]
TOOLS = {m["id"]: m for m in json.loads(
    (ROOT / "api/internal/capability/manifests.seed.json").read_text())["manifests"]}
QUAL = "IMAGE_TOOLS_QUALIFICATION_"
RUN = "/vrooli.image_tools.v1.catalog.ToolService/RunTool"
JOBS = "/vrooli.image_tools.v1.jobs.JobsService/"
SUCCESS = "JOB_STATE_SUCCEEDED"
SIZE = (320, 240)
GROUPS = {
    "pixels": [], "reports": [], "motion": [], "observe": [],
    "cutout": ["u2netp"], "isnet": ["isnet-general-use"],
    "read": ["paddleocr"], "depth": ["depth-anything-v2-large"],
    "repair": ["big-lama-1024-export"], "enlarge": ["real-esrgan"],
    "pose": ["dwpose-ll-384"], "segment": ["grounded-sam-2"],
}


def require(condition, message):
    if not condition:
        raise AssertionError(message)


def encode(image):
    data = BytesIO()
    image.save(data, "PNG")
    return data.getvalue()


def fixtures():
    # Flat border for screenshot cleanup, ink and paper for print, a mug
    # with a high-contrast centre mark for repair and cutout checks.
    original = Image.new("RGB", SIZE, "#ffffff")
    pen = ImageDraw.Draw(original)
    pen.rectangle((12, 12, 307, 227), fill="#e3dcaf")
    pen.rectangle((12, 156, 307, 227), fill="#548185")
    pen.ellipse((86, 170, 256, 192), fill="#264153")
    pen.ellipse((180, 71, 248, 142), outline="#a62c45", width=10)
    pen.rounded_rectangle((94, 56, 210, 183), radius=20, fill="#a62c45")
    pen.ellipse((94, 44, 210, 72), fill="#f7e9bf", outline="#a62c45", width=6)
    pen.ellipse((108, 54, 196, 68), fill="#512810")
    pen.ellipse((132, 104, 168, 140), fill="#faf188")
    mask = Image.new("L", SIZE, 0)
    ImageDraw.Draw(mask).ellipse((127, 99, 173, 145), fill=255)
    return original, mask


def grain(original):
    small = original.resize((64, 48))
    random = Random(42)
    for x in range(small.width):
        for y in range(small.height):
            shade = random.randint(-30, 30)
            small.putpixel((x, y), tuple(max(0, min(255, v + shade)) for v in small.getpixel((x, y))))
    return small


def texture(image):
    patch = image.convert("L").crop((5, 5, 16, 28))
    values = list(patch.tobytes())
    avg = sum(values) / len(values)
    return round((sum((v - avg)**2 for v in values)/len(values))**.5, 3)


def call(response):
    if not response.ok:
        raise ValueError(f"HTTP {response.status_code} {response.text[:350]}")
    return response.json()


def watch(client, api, job_id):
    """Decode Connect JSON envelopes, including an explicit end-of-stream."""
    payload = json.dumps({"id": job_id}).encode()
    with client.post(api+JOBS+"WatchJob", headers={
        "Content-Type": "application/connect+json", "Connect-Protocol-Version": "1",
        "Accept-Encoding": "identity",
    }, data=struct.pack(">BI", 0, len(payload))+payload, timeout=45, stream=True) as reply:
        reply.raise_for_status()
        while True:
            header = reply.raw.read(5)
            require(len(header) == 5, "WatchJob closed without a trailer")
            flag, length = struct.unpack(">BI", header)
            require(length < 1 << 20, "oversize watch envelope")
            event = json.loads(reply.raw.read(length))
            if flag == 2:
                require("error" not in event, event)
                return
            require(flag == 0 and event["jobId"] == job_id, event)
            yield event


def pixel_cases():
    # Every compute tool runs. Most take the manifest defaults, with explicit
    # non-identity settings where the defaults would leave the image unchanged.
    overrides = {
        "adjust": dict(brightness=14, contrast=8, gamma=1.1),
        "canvas": dict(width=360, height=270),
        "compress": dict(target_bytes=5500),
        "convert": dict(format="webp", lossless=True),
        "curve": dict(exponent=2),
        "icon_container": dict(sizes=[16, 32, 64]),
        "overlay": dict(text="SWATCH", color="#142735"),
        "print_prep": dict(width_in=2, height_in=1.5, dpi=144),
        "rasterize": dict(width=160, height=120),
        "rotate": dict(angle=20, expand=False),
        "vectorize": dict(keep_colors=[]),
    }
    for op, definition in TOOLS.items():
        if definition["engine"] != "compute" or definition.get("layered") or op == "rasterize":
            continue
        controls = {s["id"]: s["default"] for s in definition["settings"]}
        controls.update(overrides.get(op, {}))
        yield op, controls, {"image": "mug"}, None
    yield "composite", dict(width=320, height=240, plates=[
        dict(name="mug", depth=0, opacity=1, blend="normal")]), {"image":"mug", "plate0":"mug"}, None
    yield "rasterize", overrides["rasterize"], {"image": "vectorize"}, None
    yield "rotate", {"angle": 20, "expand": True}, {"image": "mug"}, None
    yield "rotate", {"angle": 90}, {"image": "mug"}, None


def cases(group):
    if group == "pixels":
        yield from pixel_cases()
    if group == "observe":
        yield "probe", {}, {"image": "mug"}, None
    if group == "reports":
        for op in ("probe", "quality_assessment", "duplicate_detect"):
            yield op, {}, {"image": "mug"}, None
    if group == "motion":
        scene = dict(width=320, height=240, background="#ddeeff", plates=[
            dict(name="mug", depth=0, distance=2, opacity=1, blend="normal")])
        yield "parallax", dict(scene=scene, start_camera={}, end_camera={"x": .02},
                               frames=3, frames_per_second=24), {"images": "mug", "plate0": "mug"}, None
    if group == "read":
        yield "overlay", {"text": "HARBOR"}, {"image": "mug"}, None
        yield "composite", dict(width=320, height=240, background="#000000", plates=[
            dict(name="mug", depth=0, opacity=.5, blend="normal")]), {"image":"mug", "plate0":"mug"}, None
        yield "nsfw_classify", {}, {"image": "mug"}, None
        yield "ocr", {}, {"image": "words"}, None
    if group in ("cutout", "isnet"):
        for model in GROUPS[group]:
            for _ in range(3):
                yield "background_removal", {}, {"image": "mug"}, model
    if group == "depth":
        yield "depth_map", {}, {"image": "mug"}, GROUPS[group][0]
        yield "normal_map", {"strength": 2}, {"image": "depth_map"}, "normals-from-depth"
    if group == "repair":
        for model in ("mask-fill", "big-lama-1024-export"):
            yield "object_removal", {}, {"image": "mug", "mask": "mark"}, model
    if group == "enlarge":
        yield "upscale", {"scale": 2}, {"image": "small"}, "real-esrgan"
        yield "denoise", {}, {"image": "grain"}, "real-esrgan"
    if group == "pose":
        yield "pose_extract", {"prepare":"line_art"}, {"image":"figure"}, "dwpose-ll-384"
    if group == "segment":
        yield "segment", {"segmentation": {"text": "red mug"}}, {"image": "mug"}, "grounded-sam-2"


def check_result(op, settings, data, original, mask):
    if op in ("probe", "quality_assessment", "duplicate_detect", "nsfw_classify", "ocr"):
        report = json.loads(data)
        if op == "probe":
            facts = report["probe"]
            require((facts["width"], facts["height"]) == SIZE and facts["format"] == "png", facts)
        if op == "quality_assessment":
            facts = report["quality"]
            require(0 < facts["overallScore"] <= 1 and facts["sharpness"] > 0, facts)
        if op == "duplicate_detect":
            require(len(report["duplicate"]["phashHex"]) == 16, report)
        if op == "nsfw_classify":
            require(report["nsfw"]["reasonCode"] == "clean", report)
        if op == "ocr":
            require("HARBOR" in report["ocr"]["fullText"].upper(), report)
        return {"report": op}
    if op == "pose_extract":
        pose = json.loads(data)
        require(pose["schema"] == "pose-v1" and pose["image"] == {"width":320,"height":240}, pose)
        body = pose["people"][0]["body"]
        require(len(body) == 18 and all(len(p) == 3 for p in body), body)
        confident = sum(p[2] >= .3 for p in body)
        require(confident >= 6, body)
        return {"format":"pose-v1","confident_points":confident}
    if op == "metadata":
        report = json.loads(data)
        require(report["format"] == "png" and report["width"] == SIZE[0], report)
        return {"report": op}
    if op == "vectorize":
        root = ET.fromstring(data)
        require(root.tag.endswith("svg") and len(root) > 0, "empty SVG")
        return {"format": "svg", "elements": len(root)}
    if op == "parallax":
        with ZipFile(BytesIO(data)) as z:
            frames = json.loads(z.read("manifest.json"))["frames"]
            require(len(frames) == 3, frames)
            require(len({f["sha256"] for f in frames}) == 3, "identical views")
            for frame in frames:
                pixels = z.read(frame["name"])
                require(sha256(pixels).hexdigest() == frame["sha256"], frame)
                with Image.open(BytesIO(pixels)) as decoded:
                    decoded.load()
                    require(decoded.size == SIZE, decoded.size)
        return {"frames": len(frames)}
    with Image.open(BytesIO(data)) as decoded:
        decoded.load()
        info = {"format": decoded.format, "size": decoded.size}
        if op == "icon_container":
            require(decoded.ico.sizes() == {(16, 16), (32, 32), (64, 64)}, info)
            return info
        expected = {
            "crop": (100, 100), "resize": (256, 192), "canvas": (360, 270),
            "thumbnail": (128, 128), "print_prep": (288, 216), "rasterize": (160, 120),
            "rotate": (240, 320) if settings.get("angle") == 90 else SIZE,
            "upscale": (128, 96), "denoise": (64, 48),
        }.get(op, SIZE)
        if op == "rotate" and settings.get("expand"):
            require(decoded.width > SIZE[0] and decoded.height > SIZE[1], info)
        elif op == "screenshot_cleanup":
            require(decoded.width < SIZE[0] and decoded.height < SIZE[1], info)
        elif op != "deskew":
            require(decoded.size == expected, f"expected {expected}, got {info}")
        result = decoded.convert("RGBA")
        if op == "background_removal":
            alpha = result.getchannel("A")
            require(alpha.getpixel((0, 0)) < 40 and alpha.getpixel((150, 120)) > 180,
                    "cutout did not separate the mug from the corner")
        elif op == "denoise":
            info["noise_before"] = texture(grain(original))
            info["noise_after"] = texture(result)
            require(info["noise_after"] < info["noise_before"], info)
            require(result.getpixel((30, 20))[0] > 120, "lost the red mug")
        elif op == "segment":
            selection = decoded.convert("L")
            require(selection.getpixel((0, 0)) < 40 and selection.getpixel((150, 120)) > 180,
                    "did not select the mug")
        elif op == "depth_map":
            channel = result.getchannel("R")
            require(abs(channel.getpixel((150, 120)) - channel.getpixel((60, 40))) > 20,
                    "no depth separation")
        elif op == "normal_map":
            require(result.getchannel("B").getextrema()[1] > 235 and
                    result.getchannel("R").getextrema()[0] < 120, "flat normals")
        elif op == "print_prep":
            require(abs(decoded.info["dpi"][0]-144) < .1, decoded.info)
            require(result.getchannel("A").getextrema() == (0, 255), "blank or solid print")
        elif op == "convert":
            require(decoded.format == "WEBP" and decoded.convert("RGB").tobytes() == original.tobytes(), info)
        elif op == "compress":
            require(decoded.format == "JPEG" and len(data) <= settings["target_bytes"], info)
        elif op == "filter":
            require(result.getchannel("R").tobytes() == result.getchannel("G").tobytes(), "not greyscale")
        elif op == "flip":
            require(decoded.convert("RGB").tobytes() == original.transpose(Image.Transpose.FLIP_LEFT_RIGHT).tobytes(), info)
        elif decoded.size == SIZE and op != "deskew":
            delta = ImageChops.difference(original, decoded.convert("RGB"))
            require(delta.getbbox(), f"{op} left the input untouched")
            if op == "object_removal":
                delta.paste((0, 0, 0), mask=mask)
                require(not delta.getbbox(), "repair changed pixels outside the selected area")
        return info


def check_execution(op, model, execution):
    require(execution.get("execution_tier") == "local-cpu" and
            execution.get("execution_device") == "cpu" and execution.get("backend"), execution)
    require(execution.get("route_local_model") == model, execution)
    require(execution.get("capacity_release") == "released", execution)
    # Pose coordinates aren't a picture. Every other model case returns
    # pixels and must have an affirmative review in its own receipt.
    if op != "pose_extract":
        require(execution.get("safety_review") == "passed", execution)


def execute(client, api, row, refs, original, mask):
    op, model, settings = row["operation"], row["model"], row["settings"]
    body = dict(operation=op, operationId=str(uuid.uuid4()), settings=settings,
                inputs={k: refs[v] for k, v in row["inputs"].items()})
    if model:
        body["ai"] = dict(autoAcquire=False, allowByok=False, allowReclaim=False,
                          forceCpu=True, fallbackPolicy="local_only", modelOverride=model)
    start = monotonic()
    analysis = TOOLS[op]["engine"] == "analysis"
    reply = client.post(api+RUN, json=body, headers={"Prefer": "respond-async"}, timeout=60)
    row["submitted_ms"] = round((monotonic()-start)*1000, 2)
    group = os.environ[QUAL+"GROUP"]
    if group == "pixels" and op in ("overlay", "composite"):
        error = reply.json()
        require(error.get("code") == "unavailable" and "reviewer_unavailable" in error["message"], error)
        row["expected_refusal"] = error
        return
    response = call(reply)
    if analysis:
        require(reply.headers.get("Preference-Applied") == "respond-async", "synchronous report")
    output, = response.values()
    job_id = row["job_id"] = output["jobId"]
    if group == "observe":
        retry = call(client.post(api+RUN, json=body, headers={"Prefer": "respond-async"}, timeout=10))
        require(retry["analysis"]["jobId"] == job_id, retry)
        changed = dict(body, inputs={"image": refs["small"]})
        conflict = client.post(api+RUN, json=changed, headers={"Prefer": "respond-async"}, timeout=10)
        require(conflict.json().get("code") == "failed_precondition", conflict.text)
        row["deduplicated"] = True
    if model or op == "parallax" or analysis:
        events = row["events"] = []
        if group == "observe":
            stream = watch(client, api, job_id)
            initial = next(stream)
            stream.close()
            row["before_disconnect"] = initial
            resumed = call(client.post(api+JOBS+"GetJob", json={"id": job_id}, timeout=5))["job"]
            require(resumed["id"] == job_id, resumed)
            row["resumed_state"] = resumed["state"]
            if resumed["state"] in ("JOB_STATE_QUEUED", "JOB_STATE_ADMITTING", "JOB_STATE_RUNNING"):
                cancel = client.post(api+JOBS+"CancelJob", json={"id": job_id}, timeout=5)
                require(cancel.ok or cancel.status_code == 400, cancel.text)
        for event in watch(client, api, job_id):
            events.append({k: event[k] for k in ("state", "message", "progress", "at") if k in event})
            if monotonic()-start > 40 and event["state"] in ("JOB_STATE_QUEUED", "JOB_STATE_ADMITTING"):
                call(client.post(api+JOBS+"CancelJob", json={"id": job_id}, timeout=5))
        require(events, "missing job events")
    terminal = call(client.post(api+JOBS+"WaitJob", json={"id": job_id}, timeout=45))["job"]
    row["completed_ms"] = round((monotonic()-start)*1000, 2)
    row["state"] = terminal["state"]
    require(terminal["id"] == job_id, terminal)
    if group == "observe" and terminal["state"] == "JOB_STATE_CANCELED":
        require(events[-1]["state"] == terminal["state"] and not terminal.get("resultRef"), terminal)
        row["cancelled"] = True
        return
    require(terminal["state"] == SUCCESS, terminal.get("error", terminal))
    if "events" in row:
        require(events[-1]["state"] == terminal["state"], events)
    meta = terminal.get("resultMeta", {})
    if model:
        row["execution"] = {k: meta[k] for k in (
            "backend", "execution_device", "execution_tier", "route_local_model", "runner",
            "warm_reused", "worker_residency_peak_rss_bytes", "capacity_release",
            "safety_review", "safety_reason", "process_peak_rss_bytes") if k in meta}
        require(terminal["request"]["modelId"] == model, terminal["request"])
        check_execution(op, model, row["execution"])
    ref = terminal["resultRef"]
    require(output.get("result", {}).get("ref", ref) == ref, "mismatched result identity")
    blob = client.get(api+"/api/v1/blobs/"+ref, timeout=5)
    blob.raise_for_status()
    data = blob.content
    row.update(sha256=sha256(data).hexdigest(), bytes=len(data))
    if analysis:
        require(json.loads(data)["jobId"] == job_id, "report belongs to another job")
        require(meta.get("decision_id"), "report has no release receipt")
        if op in ("ocr", "nsfw_classify"):
            ids = set(meta.get("analysis_models", "").split(","))
            expected = {"paddleocr"} if op == "ocr" else {"falconsai-nsfw", "adamcodd-vit-nsfw"}
            row["execution"] = {k: meta[k] for k in (
                "analysis_models", "backend", "execution_device", "execution_tier",
                "cpu_capacity_milli", "ram_capacity_claim_bytes", "capacity_release") if k in meta}
            require(ids == expected and meta.get("execution_tier") == "local-cpu" and
                    meta.get("execution_device") == "cpu" and int(meta.get("cpu_capacity_milli", 0)) > 0
                    and int(meta.get("ram_capacity_claim_bytes", 0)) > 0, row["execution"])
    row.update(check_result(op, settings, data, original, mask))
    refs[op] = ref


def validate(api):
    group = os.environ[QUAL+"GROUP"]
    report = Path(os.environ[QUAL+"REPORT"])
    original, mask = fixtures()
    data = {"mug": original, "mark": mask, "small": original.resize((64, 48))}
    if group == "enlarge":
        data["grain"] = grain(original)
    if group == "pose":
        data["figure"] = figure = Image.new("RGB", SIZE, "white")
        pen = ImageDraw.Draw(figure)
        pen.ellipse((142,12,178,48), outline="black", width=4)
        pen.polygon([(126,58), (193,58), (179,132), (139,132)], outline="black", width=5)
        pen.line([(136,60), (100,89), (64,49)], fill="black", width=12)
        pen.line([(184,60), (215,92), (251,103)], fill="black", width=12)
        pen.line([(146,132), (132,176), (124,222)], fill="black", width=16)
        pen.line([(172,132), (193,176), (201,222)], fill="black", width=16)
    if group == "read":
        words = Image.new("RGB", (72, 19), "white")
        ImageDraw.Draw(words).text((9, 4), "HARBOR 42", fill="black", font=ImageFont.load_default())
        data["words"] = words.resize((720, 190), Image.Resampling.LANCZOS)
    with requests.Session() as client:
        client.trust_env = False
        refs = {k: call(client.post(api+"/api/v1/steps/assets",
                files={"file": ("swatch.png", encode(img), "image/png")}, timeout=5))["ref"]
                for k, img in data.items()}
        blocked = False
        for op, settings, inputs, model in cases(group):
            row = dict(operation=op, inputs=inputs, settings=settings, model=model)
            try:
                require(not blocked, "not run because the previous job exhausted its admission budget")
                execute(client, api, row, refs, original, mask)
                row["passed"] = True
            except Exception as error:
                row.update(passed=False, error=f"{type(error).__name__}: {error}")
                blocked = blocked or row.get("state") == "JOB_STATE_CANCELED"
                print(op, row["error"], file=sys.stderr)
            with report.open("a") as output:
                print(json.dumps(row), file=output)
        if any(not json.loads(line)["passed"] for line in report.read_text().splitlines()):
            sys.exit(1)


def run_group(group, weights, python):
    with tempfile.TemporaryDirectory(prefix="image-qualification-") as temp:
        report = Path(temp) / "results.jsonl"
        env = dict(os.environ, GOTMPDIR=temp, TMPDIR=temp, UV_OFFLINE="1", PYTHONDONTWRITEBYTECODE="1", GOPROXY="off",
                   HF_HUB_OFFLINE="1", OMP_NUM_THREADS="2", OPENBLAS_NUM_THREADS="2")
        env.update({QUAL+"REPORT": str(report), QUAL+"GROUP": group,
                    QUAL+"WEIGHTS": str(weights), QUAL+"PYTHON": str(python),
                    QUAL+"MODELS": ",".join(GROUPS[group])})
        started = monotonic()
        command = ["go", "test", "-count=1", "-tags", "image_tools_browser",
                   "-run", "^TestCapabilityQualification$", "-v", "."]
        print(f"[{group}] Starting the disposable API", file=sys.stderr)
        diagnostic = "No check ran. See API build log."
        with subprocess.Popen(command, cwd=ROOT / "api", env=env, text=True,
                              stderr=subprocess.STDOUT, stdout=subprocess.PIPE) as process:
            for line in process.stdout:
                print(line, end="", file=sys.stderr)
                if "waiting for model smoke capacity:" in line or "qualification_test.go:" in line:
                    diagnostic = line.strip()[:350]
        results = [json.loads(row) for row in report.read_text().splitlines()] if report.exists() else []
        expected = len(list(cases(group)))
        passed = process.returncode == 0 and len(results) == expected > 0 and all(row["passed"] for row in results)
        run = dict(group=group, passed=passed, exit_code=process.returncode, checks=results,
                   elapsed_ms=round((monotonic()-started)*1000,2), expected=expected)
        if not results:
            run["startup_error"] = diagnostic
        return run


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("groups", choices=GROUPS, nargs="+")
    parser.add_argument("--weights", type=Path, help="Absolute source of pinned, previously installed CPU weights")
    parser.add_argument("--python", type=Path, help="Image Tools locked Python interpreter")
    args = parser.parse_args()
    if any(GROUPS[g] for g in args.groups):
        if not args.weights or not args.python or not args.weights.is_absolute() or not args.python.is_absolute():
            parser.error("CPU model checks require absolute --weights and --python")
        stamp = args.python.parent.parent/".vrooli-pyenv-lock-hash"
        if not args.weights.is_dir() or not args.python.is_file() or not stamp.is_file():
            parser.error("Provide an installed model directory and a locked Image Tools interpreter")
        lock = sha256((ROOT/"api/internal/pydeps/requirements.lock").read_bytes()).hexdigest()
        if stamp.read_text().strip() != lock:
            parser.error("Image Tools Python lock is out of date")
    groups = [run_group(g, args.weights, args.python) for g in args.groups]
    passed = all(g["passed"] for g in groups)
    print(json.dumps(dict(passed=passed, groups=groups), indent=2))
    sys.exit(0 if passed else 1)
