"""Optional video captures for the loopback checkout browser journeys."""

from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory


@contextmanager
def video_options(output, viewport):
    if not output:
        yield {}
        return
    with TemporaryDirectory(prefix="lpbs-checkout-video-") as temporary:
        yield {"record_video_dir": temporary, "record_video_size": viewport}


def hold(page, output, visible=None, milliseconds=1150):
    if output:
        if visible is not None:
            visible.scroll_into_view_if_needed()
        page.wait_for_timeout(milliseconds)


def save(page, output):
    if output:
        target = Path(output)
        assert target.is_absolute() and target.suffix == ".webm"
        target.parent.mkdir(parents=True, exist_ok=True)
        video = page.video
        page.context.close()
        video.save_as(target)
