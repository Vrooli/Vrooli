#!/usr/bin/env python3
"""Align selected Audio Tools audition lines for a production timeline."""

import argparse
from difflib import SequenceMatcher
import json
import math
from pathlib import Path
import re
from struct import iter_unpack
import subprocess
import tempfile
from urllib.parse import urlsplit
import wave

from episode import file_hash

WHISPER_ENDPOINT = "http://127.0.0.1:8090/asr"
MIN_LINE_RMS_DBFS = -50
CLIPPING_RAIL_RUN = 4


def normalize(word):
    return re.sub(r"[^a-z0-9]", "", word.lower())


def phrases(words):
    current = []
    for word in words:
        if current and len(" ".join(current + [word])) > 26:
            yield current
            current = []
        current.append(word)
        if len(current) >= 5 or word.endswith((".", "?", "!", ";")):
            yield current
            current = []
    if current:
        yield current


SMALL_NUMBERS = ("zero one two three four five six seven eight nine ten eleven twelve "
                 "thirteen fourteen fifteen sixteen seventeen eighteen nineteen").split()
TENS = "zero ten twenty thirty forty fifty sixty seventy eighty ninety".split()


def spoken_number(number):
    if number < 20:
        return SMALL_NUMBERS[number]
    if number < 100:
        tens, ones = divmod(number, 10)
        return TENS[tens] + (" " + spoken_number(ones) if ones else "")
    hundreds, remainder = divmod(number, 100)
    return SMALL_NUMBERS[hundreds] + " hundred" + (" and " + spoken_number(remainder) if remainder else "")


def expand_numerals(heard, script):
    words = " " + " ".join(map(normalize, script)) + " "
    for token in heard:
        literal = normalize(token["word"])
        if re.fullmatch(r"[0-9]{1,3}", literal):
            spoken = spoken_number(int(literal))
            for candidate in (spoken, spoken.replace(" and ", " ")):
                if f" {candidate} " in words:
                    parts = candidate.split()
                    interval = (token["end"] - token["start"]) / len(parts)
                    for index, part in enumerate(parts):
                        yield dict(word=part, start=token["start"] + index * interval,
                                   end=token["start"] + (index + 1) * interval)
                    break
            else:
                yield token
        else:
            yield token


def heard_words(segments):
    """Whisper word tokens joined into spoken words, with their start and end times.

    `text` is the word as written, with its punctuation, for display only.
    """
    heard = []
    for segment in segments:
        for token in segment.get("words", []):
            if not normalize(token["word"]):
                if heard:
                    heard[-1]["text"] += token["word"].strip()
                continue
            if heard and not token["word"][0].isspace():
                heard[-1]["word"] += token["word"]
                heard[-1]["text"] += token["word"]
                heard[-1]["end"] = token["end"]
            else:
                heard.append(dict(token, text=token["word"].strip()))
    return heard


def align(text, segments, duration, caption_phrases=None):
    script = text.split()
    heard = list(expand_numerals(heard_words(segments), script))
    matcher = SequenceMatcher(a=list(map(normalize, script)),
                              b=[normalize(word["word"]) for word in heard],
                              autojunk=False)
    if matcher.ratio() < .85:
        raise ValueError(f"Narration alignment failed ({matcher.ratio():.2f}): {text}")
    anchors = {}
    for block in matcher.get_matching_blocks():
        for offset in range(block.size):
            word = heard[block.b + offset]
            anchors[block.a + offset] = (word["start"], word["end"])

    cues = []
    cursor = 0
    groups = caption_phrases or phrases(script)
    for phrase in groups:
        matches = [anchors[i] for i in range(cursor, cursor + len(phrase)) if i in anchors]
        if not matches:
            raise ValueError(f"No aligned words in {phrase}")
        start = max(cues[-1]["end"] if cues else 0, matches[0][0] - .06)
        finish = min(duration, max(start + .1, matches[-1][1]))
        if not 0 <= start < finish <= duration:
            raise ValueError(f"Caption timing outside the spoken line: {phrase}")
        cues.append(dict(start=start, end=finish, text=" ".join(phrase)))
        cursor += len(phrase)
    for index, cue in enumerate(cues):
        limit = cues[index + 1]["start"] if index + 1 < len(cues) else duration
        cue["end"] = min(limit, cue["end"] + .16)
    return cues


def transcribe(path, whisper, glossary=None):
    field = "audio_file" if urlsplit(whisper).path == "/asr" else "file"
    filename = str(path).replace("\\", "\\\\").replace('"', '\\"')
    command = [
        "curl", "-fsS", "--max-time", "60", "-F", f'{field}=@"{filename}"',
        "-F", "language=en", "-F", "response_format=verbose_json",
        "-F", "split_on_word=true", "-F", "max_len=1",
    ]
    if glossary:
        command.extend(["--form-string", f"prompt={glossary}"])
    response = subprocess.check_output([*command, whisper], timeout=65)
    path.with_suffix(".alignment.json").write_bytes(response)
    return json.loads(response)["segments"]


def measure_line_signal(pcm, width, channels, rate, frames):
    full_scale = 1 << (8 * width - 1)
    if width == 3:
        samples = (int.from_bytes(pcm[i:i + width], "little", signed=True)
                   for i in range(0, len(pcm), width))
    else:
        sample_format = {1: "B", 2: "h", 4: "i"}[width]
        bias = full_scale if width == 1 else 0
        samples = (sample - bias for sample, in iter_unpack("<" + sample_format, pcm))
    window_frames = min(frames, max(1, round(rate * .05)))
    window_samples = window_frames * channels
    power = [0] * channels
    rail_runs = [0] * channels
    previous = [None] * channels
    peak = loudest_power = longest_rail_run = 0
    for index, sample in enumerate(samples):
        channel = index % channels
        peak = max(peak, abs(sample))
        power[channel] += sample * sample
        if sample in (-full_scale, full_scale - 1):
            rail_runs[channel] = rail_runs[channel] + 1 if sample == previous[channel] else 1
            longest_rail_run = max(longest_rail_run, rail_runs[channel])
        else:
            rail_runs[channel] = 0
        previous[channel] = sample
        if (index + 1) % window_samples == 0:
            loudest_power = max(loudest_power, *power)
            power = [0] * channels
    loudest_power = max(loudest_power, *power)
    if peak == 0:
        raise ValueError("silent PCM")
    if longest_rail_run >= CLIPPING_RAIL_RUN:
        raise ValueError(f"clipping at the PCM limit for {longest_rail_run} consecutive frames")
    rms_dbfs = 10 * math.log10(loudest_power / (window_frames * full_scale ** 2))
    if rms_dbfs < MIN_LINE_RMS_DBFS:
        raise ValueError(f"too quiet at {rms_dbfs:.1f} dBFS RMS in the loudest 50 ms")
    return dict(peak_dbfs=round(20 * math.log10(peak / full_scale), 2),
                loudest_50ms_rms_dbfs=round(rms_dbfs, 2),
                longest_rail_run_frames=longest_rail_run)


def extract_line(take_file, segment, path):
    with wave.open(str(take_file), "rb") as master:
        rate = master.getframerate()
        first, last = (round(segment[key] * rate) for key in ("start", "end"))
        if not 0 <= first < last <= master.getnframes():
            raise ValueError(f"Line {segment['line']!r} is outside {take_file.name}")
        master.setpos(first)
        frames = last - first
        width, channels = master.getsampwidth(), master.getnchannels()
        pcm = master.readframes(frames)
        if len(pcm) != frames * width * channels:
            raise ValueError(f"Incomplete PCM for line {segment['line']!r} in {take_file.name}")
        try:
            signal = measure_line_signal(pcm, width, channels, rate, frames)
        except ValueError as exc:
            raise ValueError(f"Line {segment['line']!r} in {take_file.name} has {exc}") from exc
        with wave.open(str(path), "wb") as line:
            line.setparams(master.getparams())
            line.writeframes(pcm)
    return frames / rate, signal


def read_takes(receipts):
    takes = {}
    for take in json.loads(receipts.read_text()):
        name = take["file"]
        if not re.fullmatch(r"[a-z][a-z0-9-]*\.wav", name) or name in takes:
            raise ValueError(f"Invalid or duplicate audition filename {name!r}")
        takes[name] = {item["line"]: item for item in take["segments"]}
        if len(takes[name]) != len(take["segments"]):
            raise ValueError(f"Duplicate audition lines in {name!r}")
    return takes


def select_lines(receipts, take_name, alternates, external_alternates):
    takes = read_takes(receipts)
    if take_name not in takes or not takes[take_name]:
        raise ValueError(f"No spoken lines in take {take_name!r}")
    base = takes[take_name]
    if alternates.keys() & external_alternates.keys():
        raise ValueError("Choose at most one alternate per line")
    unknown = (alternates.keys() | external_alternates.keys()) - base.keys()
    if unknown:
        raise ValueError(f"Unknown alternate line: {sorted(unknown)}")
    external = {}
    for name, line in base.items():
        if name in external_alternates:
            source, selected, source_line = external_alternates[name]
            if source not in external:
                external[source] = (read_takes(source), file_hash(source))
            choices, receipt_hash = external[source]
        else:
            source, selected, source_line = receipts, alternates.get(name, take_name), name
            choices, receipt_hash = takes, None
        candidate = choices.get(selected, {}).get(source_line)
        if candidate is None or candidate["text"] != line["text"]:
            raise ValueError(f"Alternate for {name!r} must have the same approved text")
        yield name, source.parent / selected, candidate, line.get("pause_ms", 0), receipt_hash


def timeline_windows(timeline, selections):
    if not isinstance(timeline, dict) or timeline.keys() != {name for name, *_ in selections}:
        raise ValueError("Picture timeline must name each approved line exactly once")
    previous_end = 0
    for name, *_ in selections:
        window = timeline[name]
        start, end = (window.get("at"), window.get("until")) if isinstance(window, dict) else (None, None)
        if (type(start) not in (int, float) or type(end) not in (int, float)
                or not math.isfinite(start) or not math.isfinite(end)
                or not previous_end <= start < end):
            raise ValueError(f"Invalid or overlapping picture window at {name!r}")
        previous_end = end
    return timeline


def align_take(receipts, take_name, whisper=WHISPER_ENDPOINT, glossary=None, *,
               output=None, alternates=None, external_alternates=None, timeline=None):
    """Publish a complete edit, keeping the base take's post-line pauses."""
    legacy = output is None
    output = receipts.parent if legacy else output
    if not legacy and output.exists():
        raise FileExistsError(f"Alignment output already exists: {output}")
    selections = list(select_lines(receipts, take_name, alternates or {}, external_alternates or {}))
    windows = timeline_windows(timeline, selections) if timeline is not None else {}
    output.parent.mkdir(parents=True, exist_ok=True)
    beats = []
    cursor = 0
    with tempfile.TemporaryDirectory(prefix=".alignment-", dir=output.parent) as scratch:
        staged = Path(scratch) / "lines"
        staged.mkdir()
        for name, take, line, pause_ms, receipt_hash in selections:
            path = staged / f"line-{len(beats) + 1:02d}.wav"
            duration, signal = extract_line(take, line, path)
            window = windows.get(name)
            if window and duration > window["until"] - window["at"] + 1e-9:
                raise ValueError(f"Selected take exceeds the picture window at {name!r}")
            text = line["text"]
            beat = dict(id=name, audio=path.name, sha256=file_hash(path), take=take.name,
                        text=text, at=window["at"] if window else cursor, duration=duration,
                        provider=line["provider"], signal=signal)
            if window:
                beat["until"] = window["until"]
            else:
                beat["pause_ms"] = pause_ms
                cursor += duration + pause_ms / 1000
            for control in ("speed", "direction", "seed", "spoken_text", "pronunciations"):
                if control in line:
                    beat[control] = line[control]
            if receipt_hash:
                beat["alternate_source"] = dict(line=line["line"], receipt_sha256=receipt_hash,
                                                take_sha256=file_hash(take))
            beats.append(beat)
        for beat in beats:
            path = staged / beat["audio"]
            beat["cues"] = align(beat["text"], transcribe(path, whisper, glossary), beat["duration"])
        manifest = staged / "beats.json"
        manifest.write_text(json.dumps(beats, indent=2) + "\n")
        if legacy:
            for path in staged.iterdir():
                if path != manifest:
                    path.replace(output / path.name)
            manifest.replace(output / manifest.name)
        else:
            staged.rename(output)
    return beats


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("receipts", type=Path)
    parser.add_argument("take")
    parser.add_argument("--output", type=Path, required=True)
    parser.add_argument("--whisper", default=WHISPER_ENDPOINT)
    parser.add_argument("--glossary", help="Proper nouns or technical vocabulary for Whisper")
    parser.add_argument("--line-take", action="append", default=[], metavar="LINE=TAKE.WAV")
    parser.add_argument("--external-line", nargs=4, action="append", default=[],
                        metavar=("LINE", "RECEIPT", "TAKE.WAV", "SOURCE-LINE"),
                        help="Select a matching approved line from another audition")
    parser.add_argument("--timeline", type=Path, help="JSON object of approved line IDs with at/until times")
    args = parser.parse_args()
    alternates = {}
    for item in args.line_take:
        line, separator, take = item.partition("=")
        if not separator or not line or not take or line in alternates:
            parser.error("Each --line-take must name a different line as LINE=TAKE.WAV")
        alternates[line] = take
    external_alternates = {}
    for line, receipt, take, source_line in args.external_line:
        if line in external_alternates:
            parser.error("Each --external-line must name a different line")
        external_alternates[line] = (Path(receipt), take, source_line)
    align_take(args.receipts, args.take, args.whisper, args.glossary,
               output=args.output, alternates=alternates, external_alternates=external_alternates,
               timeline=json.loads(args.timeline.read_text()) if args.timeline else None)


if __name__ == "__main__":
    main()


