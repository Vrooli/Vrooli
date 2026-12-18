#!/usr/bin/env python3
"""Compile an editorial brief into a Prose Studio narration document request."""

import argparse
import json
from pathlib import Path


def sentence(prefix, value):
    value = value.strip()
    if not value:
        raise ValueError(f"Missing {prefix}")
    suffix = "" if value.endswith((".", "?", "!")) else "."
    return f"{prefix} {value}{suffix}"


def compile_request(brief):
    ending = brief["ending"]
    mode = ending["mode"]
    if mode not in {"standalone", "continuation"}:
        raise ValueError("Ending mode must be standalone or continuation")
    payoff = ending["payoff"].strip()
    if not payoff:
        raise ValueError("The opening promise needs a payoff")
    continuation = ending.get("next_question", "").strip()
    if (mode == "continuation") != bool(continuation):
        raise ValueError("Supply a next question only for a continuation")
    action = ending.get("engagement", {})
    kind = action.get("kind", "none")
    prompt = action.get("prompt", "").strip()
    if kind not in {"none", "predict", "comment", "follow"} or (kind != "none") != bool(prompt):
        raise ValueError("Engagement needs a supported kind and matching prompt")
    if kind == "comment" and brief.get("comments_enabled") is not True:
        raise ValueError("Comment prompts require confirmed comment availability")

    outline = []
    for beat in brief["beats"]:
        summary = f"{brief['voice_and_audience']} {beat['story']}"
        if "learning" in beat:
            learning = beat["learning"]
            summary += " " + sentence("Viewer should learn:", learning["claim"])
            summary += " " + sentence("Show this through:", learning["visual_evidence"])
            if learning.get("prediction"):
                summary += " " + sentence("Let the viewer predict before showing the result:", learning["prediction"])
        if "evidence" in beat:
            evidence = beat["evidence"]
            for field, label in (
                ("anchor", "Source anchor for editors (leave unspoken):"),
                ("verified_claim", "State only this source-supported claim:"),
                ("scope", "Keep this distinction explicit:"),
                ("visual_check", "Time the passage against this visible evidence:"),
            ):
                summary += " " + sentence(label, evidence[field])
            summary += " Preserve supplied numerical values and the direction of any implication or bound."
        outline.append(dict(intent=beat["intent"], summary=summary, target_words=beat["target_words"]))
    ending_parts = [sentence("Resolve the opening promise:", payoff)]
    if continuation:
        ending_parts.append(sentence("After that payoff, set up a concrete next experiment:", continuation))
    if prompt:
        ending_parts.append(sentence("Include this engagement prompt naturally:", prompt))
    outline.append(dict(intent="Ending", summary=" ".join([brief["voice_and_audience"], *ending_parts]), target_words=ending["target_words"]))
    targets = [beat["target_words"] for beat in outline]
    if not 2 <= len(outline) <= 8 or any(type(target) is not int or target < 1 for target in targets) or sum(targets) > 900:
        raise ValueError("The narration profile needs 2–8 beats, positive integer targets, and at most 900 words")
    return {"document": {"id": brief["id"], "title": brief["title"],
                         "profile_key": "prose-studio/video-narration-local",
                         "outline": outline}}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("brief", type=Path)
    args = parser.parse_args()
    print(json.dumps(compile_request(json.loads(args.brief.read_text())), indent=2))
