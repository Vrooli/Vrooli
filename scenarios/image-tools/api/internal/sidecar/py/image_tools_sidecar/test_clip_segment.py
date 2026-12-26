import numpy as np
from PIL import Image, ImageOps

from . import clip_segment
from .clip_segment import background_plate, foreground_matte


def test_background_fills_canvas_with_center_crop_and_flattens_alpha(tmp_path):
    path = tmp_path / "plate.png"
    plate = Image.new("RGBA", (6, 4), (10, 80, 130, 255))
    plate.paste((250, 20, 30, 255), (0, 0, 1, 4))
    plate.paste((230, 80, 70, 255), (5, 0, 6, 4))
    plate.putpixel((1, 0), (200, 50, 20, 0))
    plate.save(path)
    bg = background_plate(Image, ImageOps, (4, 4), {}, path)
    assert bg.mode == "RGB"
    assert bg.getpixel((0, 0)) == (0, 0, 0)
    assert bg.getpixel((0, 1)) == (10, 80, 130)
    assert bg.getpixel((3, 3)) == (10, 80, 130)


def test_image_background_matte_softens_only_the_confidence_boundary():
    values = np.tile([-0.2, -1.0, 1.0, 0.2, 0.3], (6, 1)).astype(np.float32)
    mask = values > 0
    original = np.asarray(foreground_matte(np, Image, mask, values, feather=False))
    soft = np.asarray(foreground_matte(np, Image, mask, values, feather=True))
    assert original[2].tolist() == [0, 0, 255, 255, 255]
    assert soft[2].tolist() == [0, 64, 191, 255, 255]
    transposed = np.asarray(foreground_matte(np, Image, mask.T, values.T, feather=True))
    assert np.array_equal(transposed, soft.T)



def test_track_applies_display_modes_to_masks_from_the_same_producer(monkeypatch):
    image = Image.new("RGB", (4, 4), "red")
    points = [{"x": 0.25, "y": 0.25}]
    mask = np.zeros((4, 4), dtype=bool)
    mask[:, :2] = True

    def masks(model, device, prompts, frames):
        assert (model, device, prompts) == ("sam2", "cpu", points)
        for frame in frames:
            yield frame, mask, np.where(mask, 1.0, -1.0)

    monkeypatch.setattr(clip_segment, "track_masks", masks)
    options = {"points": points, "mode": "mask"}
    output, = clip_segment.track("sam2", "cpu", options, iter([image]))
    assert output.getpixel((1, 1)) == (255, 255, 255)
    assert output.getpixel((2, 1)) == (0, 0, 0)

    options = {"points": points, "mode": "cutout", "background": "#182840"}
    output, = clip_segment.track("sam2", "cpu", options, iter([image]))
    assert output.getpixel((1, 1)) == (255, 0, 0)
    assert output.getpixel((2, 1)) == (24, 40, 64)
