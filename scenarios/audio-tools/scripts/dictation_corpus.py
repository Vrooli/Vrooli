"""Freeze local-only ASR cohorts from pinned, public Audio Tools corpus imports."""
import argparse
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import tempfile
import wave
import xml.etree.ElementTree as ET
import zipfile
from collections import Counter
from pathlib import Path

from dictation_trials import cohort, identifier, save, sha256_file


def verified(data, digest):
    if hashlib.sha256(data).hexdigest() != digest:
        raise ValueError("corpus source digest mismatch")
    return data


def pcm16(blob):
    with wave.open(io.BytesIO(blob)) as audio:
        if audio.getparams()[:3] != (1, 2, 16000):
            raise ValueError("expected 16 kHz mono PCM16")
        frames = audio.readframes(audio.getnframes())
        if not frames or len(frames) != 2 * audio.getnframes():
            raise ValueError("incomplete recording")
        return frames


def add(root, rows, key, speaker, source, condition, pcm, reference, **details):
    key = identifier(key)
    if not source.strip() or not pcm or len(pcm) % 2 or bool(speaker.strip()) != bool(reference.strip()):
        raise ValueError(f"invalid recording or missing speaker/reference for {key}")
    target = root / "audio" / (key + ".wav")
    with target.open("xb") as stream, wave.open(stream, "wb") as audio:
        audio.setparams((1, 2, 16000, 0, "NONE", ""))
        audio.writeframes(pcm)
    rows.append(dict(case_key=key, speaker_id=speaker, source_id=source,
                     condition=condition, no_target=not reference, reference=reference,
                     audio_path=str(target.relative_to(root)), audio_sha256=sha256_file(target), **details))


def freeze(root, rows, sources):
    split = root.name
    attr = root / "ATTRIBUTION.json"
    save(attr, dict(allowed_use=["local_evaluation"], license="CC BY 4.0",
                    license_url="https://creativecommons.org/licenses/by/4.0/",
                    changes="Selection and mono PCM16 WAV packaging at 16 kHz.",
                    owner_reviewed=False, sources=sources))
    path = root / "cases.json"
    save(path, dict(scope="licensed_" + split, split=split, attribution_sha256=sha256_file(attr),
                    cases=sorted(rows, key=lambda r: r["case_key"])))
    return cohort(path, None)


def validation(data, root):
    """Keep all previously examined diagnostic controls on the validation side."""
    (root / "audio").mkdir(parents=True)
    rows = []
    lemon = data / "hey-lemon-streaming-dictation-asr"
    imported = lemon / "audio-tools-import"
    stress = "9c6ee36b38080d75280f5bc4292d0dc453a7080b9c2c69f6b4c85ae4deacde5b"
    meta = json.loads(verified((imported / "audio-tools-stress-import-manifest.json").read_bytes(), stress))
    for row in meta["records"]:
        source = row["source_id"]
        stem = Path(source).stem
        text = (imported / (stem + ".reference.txt")).read_text().strip()
        verified(text.encode(), row["reference_sha256"])
        wav = verified((lemon / "data" / source).read_bytes(), row["source_wav_sha256"])
        pcm = verified(pcm16(wav), row["import_pcm_sha256"])
        add(root, rows, "lemon-" + stem, "hey-lemon-reader-001", source, row["condition"], pcm, text)

    controls = data / "hey-lemon-nonspeech-diagnostic"
    negatives = "11678e69e9cc03287e6c43a5a7b5fc063a7ed008fe19fee3ae7834fcdb276434"
    for row in json.loads(verified((controls / "manifest.json").read_bytes(), negatives))["files"]:
        name = Path(row["source_path"])
        wav = verified((controls / name.name).read_bytes(), row["sha256"])
        add(root, rows, "negative-" + name.stem, "", str(name), "nonspeech", pcm16(wav), "")

    pilot = data / "voice-pilot-en-v1-originals"
    index = "a58847279153fde17abe72707b30daf4db519fccc57e9bd4daec681f10053064"
    for row in json.loads(verified((pilot / "canonical-pcm-index.json").read_bytes(), index))["records"]:
        if row["split"] != "dev":
            continue
        text = (pilot / row["reference_path"]).read_text().strip()
        verified(text.encode(), row["transcript_sha256"])
        pcm = verified((pilot / row["audio_path"]).read_bytes(), row["content_sha256"])
        source = "vctk-" + row["source_id"]
        add(root, rows, source, row["speaker_pseudonym"], source, "accent_" + row["accent_group"], pcm, text)
    return freeze(root, rows, [
        dict(attribution=meta["attribution"], url=meta["source_url"], revision=meta["dataset_revision"],
             speech_manifest_sha256=stress, nonspeech_manifest_sha256=negatives,
             scope=meta["scope"], references="Source-reviewed verbatim decisions."),
        dict(attribution="Yamagishi, Veaux and MacDonald, CSTR VCTK 0.92, University of Edinburgh, 2019.",
             url="https://doi.org/10.7488/ds/2645", revision="voice-pilot-en-v1 dev",
             pcm_manifest_sha256=index, scope="Clean read English. Shared scripts within validation.")])


def development(data, root):
    (root / "audio").mkdir(parents=True)
    rows = []
    base = data / "chime6-dev-efe5ac217c6d"
    manifest = "0a72a0c019455381f9508de21e58a22c8ebd9882093b15f3edc276bf30abfd1f"
    meta = json.loads(verified((base / "source-manifest.json").read_bytes(), manifest))
    index = "6cf0d8ee56034f52794330479dc1e27096bcd1a9171fbbb66fbe602803bd28f9"
    for row in json.loads(verified((base / "diagnostic/rows.json").read_bytes(), index)):
        source = row["source_id"]
        pcm = verified((base / "diagnostic/clips" / (source + ".s16le")).read_bytes(), row["audio_sha256"])
        verified(row["transcript"].encode(), row["transcript_sha256"])
        add(root, rows, "chime6-" + source, row["pseudonym"], source, "farfield_overlap",
            pcm, row["transcript"], recording_id="chime6-" + row["source_session"])
    return freeze(root, rows, [dict(attribution=meta["attribution"], url=meta["source_urls"][0],
        revision=meta["revision"], scope="Previously exposed array crops with overlapping speech. "
        "References name only the annotated target turn.", changes="Existing CHiME-6 diagnostic crops.",
        source_manifest_sha256=manifest, crop_manifest_sha256=index)])


def islands(events):
    """Keep intact single-participant runs bounded by at least 300 ms of silence."""
    run, end = [], 0
    for event in sorted(events):
        if run and event[0] - end >= 4800:
            yield run
            run = []
        run.append(event)
        end = max(end, event[1])
    if run:
        yield run


def meeting_events(archive, meeting, samples):
    for participant in meeting.findall("speaker"):
        speaker = "ami-" + participant.attrib["global_name"]
        path = f'words/{meeting.attrib["observation"]}.{participant.attrib["nxt_agent"]}.words.xml'
        previous, untimed = 0, False
        for word in ET.fromstring(archive.read(path)):
            if word.get("punc") == "true":
                continue
            if not word.get("starttime") or not word.get("endtime"):
                untimed = True
                continue
            start, stop = (round(float(word.attrib[k]) * 16000) for k in ("starttime", "endtime"))
            if untimed:
                yield previous, max(previous, start), speaker, ""
                untimed = False
            previous = stop
            text = (word.text or "").strip() if word.tag == "w" and stop > start else ""
            yield start, stop, speaker, text
        if untimed:
            yield previous, samples, speaker, ""


def qualification(ami, root):
    (root / "audio").mkdir(parents=True)
    rows = []
    pin = "b7f1a669660b4cfd643ac05c3f7ef4314026ccc8ecc1856a6961badfd7aee83a"
    meta = json.loads(verified((ami / "review-packets/tranche-manifest.json").read_bytes(), pin))
    raw = (ami / "ami_public_manual_1.6.2.zip").read_bytes()
    with zipfile.ZipFile(io.BytesIO(verified(raw, meta["items"][0]["annotation_archive_sha256"]))) as archive:
        meetings = ET.fromstring(archive.read("corpusResources/meetings.xml"))
        for item in meta["items"]:
            key = item["meeting_id"]
            wav = verified((ami / (key + ".Mix-Headset.wav")).read_bytes(), item["audio_sha256"])
            pcm = pcm16(wav)
            meeting = next(m for m in meetings if m.get("observation") == key)
            for run in islands(meeting_events(archive, meeting, len(pcm)//2)):
                if len(run) < 5 or len({e[2] for e in run}) != 1 or not all(e[3] for e in run):
                    continue
                first, last = run[0][0] - 1600, max(e[1] for e in run) + 1600
                if first < 0 or 2*last > len(pcm) or not 16000 <= last-first <= 25*16000:
                    continue
                source = f"ami-{key}-{first}-{last}"
                add(root, rows, source, run[0][2], source, "meeting_single_speaker",
                    pcm[2*first:2*last], " ".join(e[3] for e in run), recording_id="ami-" + key)
    return freeze(root, rows, [dict(attribution="AMI Meeting Corpus, AMI Consortium, public manual annotations 1.6.2.",
        revision=meta["annotation_revision"], url=meta["official_download_page"], source_manifest_sha256=pin,
        changes="Single-speaker islands of 5+ timed words, 300 ms separation, 100 ms padding, 1–25 s. "
        "Excluded mixed and uncertain islands. Punctuation omitted.",
        scope="Software comparison only. Forced word boundaries lack independent review.",
        recordings=[r["audio_source_url"] for r in meta["items"]])])


def identities(row):
    """Link shared source identities, reference phrases and gain-scaled PCM excerpts."""
    keys = [k + "=" + row[k] for k in ("speaker_id", "source_id", "recording_id", "audio_sha256") if row.get(k)]
    words = re.findall(r"\w+", row["reference"].casefold())
    if words:
        for i in range(max(1, len(words) - 7)):
            phrase = " ".join(words[i:i+8]).encode()
            keys.append("words=" + hashlib.sha256(phrase).hexdigest())
    pcm = pcm16(Path(row["audio_path"]).read_bytes())
    for start in range(0, len(pcm) - 31999, 16000):
        signs = bytes(v >> 7 for v in pcm[start+1:start+32000:250])
        if 16 <= sum(signs) <= 112:
            keys.append("pcm=" + signs.hex())
    return keys


def audit(parts):
    rows = [(name, r) for name, doc in parts.items() for r in doc["cases"]]
    # Use the same connected components as Model Forge, without making a training dataset.
    groups = [identities(r) for _, r in rows]
    cmd = ["go", "run", "./packages/modelvariant/datasetbuild/cmd/overlap-groups"]
    labels = json.loads(subprocess.check_output(cmd, input=json.dumps(groups).encode(),
                        cwd=Path(__file__).resolve().parents[3], env=dict(os.environ, GOPROXY="off")))
    seen = {}
    for (name, _), label in zip(rows, labels, strict=True):
        if seen.setdefault(label, name) != name:
            raise ValueError("speaker, recording, audio or transcript overlap across partitions")
    return dict(components=len(seen), shared_components=0,
                checked=["speaker_id", "recording_id", "source_id", "canonical WAV SHA256",
                         "normalized text up to 8-word shingles", "1 s PCM sign signatures at 0.5 s stride"],
                limits="Metadata identities, no biometric comparison. Approximate checks cannot rule out all transformations.")


def build(data, ami, output, open_digest=None):
    """Publish only verified splits. A future opening must match the prior digest."""
    if output.exists():
        raise FileExistsError(output)
    output.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(dir=output.parent) as tmp:
        stage = Path(tmp) / "corpus"
        stage.mkdir(mode=0o700)
        parts = dict(development=development(data, stage / "development"),
                     validation=validation(data, stage / "validation"),
                     qualification=qualification(ami, stage / "qualification"))
        receipt = audit(parts)
        receipt["partitions"] = {}
        for name, doc in parts.items():
            rows = doc["cases"]
            receipt["partitions"][name] = dict(
                sha256=sha256_file(stage / name / "cases.json"), attribution_sha256=doc["attribution_sha256"],
                cases=len(rows), speakers=len({r["speaker_id"] for r in rows if r["speaker_id"]}),
                conditions=dict(Counter(r["condition"] for r in rows)))
        seal = receipt["partitions"]["qualification"]["sha256"]
        if open_digest is None:
            shutil.rmtree(stage / "qualification/audio")
            (stage / "qualification/cases.json").unlink()
        elif open_digest != seal:
            raise ValueError("qualification commitment mismatch")
        receipt["qualification_opened"] = open_digest is not None
        (stage / "qualification/cases.sha256").write_text(seal + "  cases.json\n")
        save(stage / "partitions.json", receipt)
        stage.rename(output)
    return receipt


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--data", type=Path, required=True, help="Audio Tools public development imports")
    p.add_argument("--ami", type=Path, required=True, help="AMI acquisition with pinned review packets")
    p.add_argument("--out", type=Path, required=True, help="New output directory")
    p.add_argument("--open-qualification", metavar="CASES_SHA256", help="Explicit future evaluation only")
    args = p.parse_args()
    print(json.dumps(build(args.data, args.ami, args.out, args.open_qualification), indent=2))
