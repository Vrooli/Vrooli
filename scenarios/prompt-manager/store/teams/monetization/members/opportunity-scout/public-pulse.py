"""Shortlist public automation migration discussions for the Opportunity Scout."""

import datetime as dt
import json
import sys
import urllib.parse
import urllib.request


FORUM = "https://community.n8n.io"
LOOKBACK_DAYS = 30
MAX_TOPICS = 12
MAX_BYTES = 512 * 1024


def shortlist(today):
    cutoff = today - dt.timedelta(days=LOOKBACK_DAYS)
    query = f"migration after:{cutoff.isoformat()}"
    url = f"{FORUM}/search.json?{urllib.parse.urlencode({'q': query})}"
    with urllib.request.urlopen(url, timeout=12) as response:
        payload = response.read(MAX_BYTES + 1)
    if len(payload) > MAX_BYTES:
        raise ValueError("public forum response exceeded the read limit")
    data = json.loads(payload)
    topics = {}
    for topic in data["topics"]:
        topic_id = int(topic["id"])
        topics.setdefault(topic_id, {"url": f"{FORUM}/t/{topic_id}", "title": topic["title"]})
    return {
        "observed_on": today.isoformat(),
        "query": query,
        "source": url,
        "available_topics": len(topics),
        "leads": list(topics.values())[:MAX_TOPICS],
    }


if __name__ == "__main__":
    try:
        print(json.dumps(shortlist(dt.datetime.now(dt.timezone.utc).date()), indent=2))
    except (OSError, ValueError, KeyError, TypeError) as exc:
        print(f"public forum unavailable: {exc}", file=sys.stderr)
        sys.exit(1)
