import json
import subprocess
import sys
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
sys.path.insert(0, str(HERE))
import video_library as vl


def test_classify_users_and_lanes():
    assert vl.classify("A Chicken Built a Road", "/x/chicken.mp4")[0] == "demo"
    assert vl.classify("A Chicken Built a Road", "/x/chicken.mp4")[1] == "game-stories"
    assert vl.classify("The Rule That Looks Random", "/x/rule30.mp4") == ("demo", "explainers")
    assert vl.classify("One Fix", "/portfolio/marketing/one-fix/one-fix.mp4") == ("marketing", "ads")
    assert vl.classify("Aquila launch film · Three current cuts", "/launch-video/runs/r07/exports/a.mp4") == ("product", "launch-films")
    assert vl.classify("Vrooli storefront buyer walkthrough", "/x/storefront-v2-walkthrough.mp4") == ("product", "demos")


def test_fmt_duration():
    assert vl.fmt_duration(0) == "—"
    assert vl.fmt_duration(59.4) == "0:59"
    assert vl.fmt_duration(127.2) == "2:07"
    assert vl.fmt_duration(3661) == "1:01:01"


def test_seed_catalog_is_archived_in_video_studio():
    catalog_path = ROOT / "scenarios" / "video-studio" / "seeds" / "video-library-catalog.json"
    assert catalog_path.is_file()
    catalog = json.loads(catalog_path.read_text())
    assert catalog["schema"] == "vrooli.video.catalog/v1"
    assert len(catalog["videos"]) > 0
    assert len(catalog["partial_material"]) > 0
    for entry in catalog["videos"]:
        assert entry.get("sha256")
        assert entry.get("width") and entry.get("height")
        assert entry.get("project_path")


def test_repo_no_longer_holds_video_binaries_under_docs_videos():
    videos_dir = ROOT / "docs" / "videos"
    media = [
        p for p in videos_dir.rglob("*")
        if p.is_file() and p.suffix.lower() in {".mp4", ".webm", ".mov", ".mkv", ".m4v", ".jpg", ".jpeg", ".png"}
    ]
    assert media == [], f"video binaries must live in Video Studio storage, not docs/videos: {media[:5]}"
    assert not (videos_dir / "index.html").exists()


def test_legacy_build_is_disabled():
    result = subprocess.run(
        [sys.executable, str(HERE / "video_library.py"), "build"],
        capture_output=True, text=True,
    )
    assert result.returncode != 0
    assert "disabled" in (result.stderr + result.stdout).lower()
