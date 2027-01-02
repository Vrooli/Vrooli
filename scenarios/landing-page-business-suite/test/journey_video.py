"""Optional local recordings shared by LPBS browser fixtures."""

from contextlib import contextmanager
from pathlib import Path
from tempfile import TemporaryDirectory


@contextmanager
def video_options(output, viewport):
    if not output:
        yield {}
        return
    with TemporaryDirectory(prefix="lpbs-checkout-video-") as directory:
        yield {"record_video_dir": directory, "record_video_size": viewport}


def hold(page, output, visible=None, milliseconds=1150):
    if output:
        if visible is not None:
            visible.scroll_into_view_if_needed()
        page.wait_for_timeout(milliseconds)


def save(page, output):
    if output:
        target = Path(output)
        if not target.is_absolute() or target.suffix != ".webm":
            raise ValueError("Expected an absolute .webm recording path")
        target.parent.mkdir(parents=True, exist_ok=True)
        video = page.video
        page.context.close()
        video.save_as(target)
