#!/usr/bin/env python3
"""Synthesize authored phrases as separately timed, local narration takes."""

import argparse
from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import subprocess


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("episode", type=Path)
    parser.add_argument("destination", type=Path)
    arguments = parser.parse_args()
    episode = json.loads(arguments.episode.read_text())
    arguments.destination.mkdir(parents=True, exist_ok=True)
    takes = [(f"{scene['id']}-{index:02}", text)
             for scene in episode["scenes"] for index, text in enumerate(scene["phrases"], 1)]

    def synthesize(take):
        identity, text = take
        wav = arguments.destination / (identity + ".wav")
        command = ["audio-tools", "tts", "synthesize", "--text", text, "--voice", episode["voice"],
                   "--format", "wav", "--out", str(wav), "--json", "--json-metadata-only"]
        result = subprocess.run(command, capture_output=True, text=True, check=True, timeout=90)
        receipt = json.loads(result.stdout)
        if receipt["provider_tier"] != "PROVIDER_TIER_LOCAL":
            raise RuntimeError(f"Expected local synthesis for {identity}")
        (arguments.destination / (identity + ".provider.json")).write_text(
            json.dumps(receipt, indent=2) + "\n")
        print(identity, receipt["voice_used"], flush=True)

    with ThreadPoolExecutor(max_workers=2) as pool:
        list(pool.map(synthesize, takes))


if __name__ == "__main__":
    main()
