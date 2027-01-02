"""Real camera-sized file I/O and composition, with the neural network isolated."""
import json
from unittest.mock import patch

import pytest
from PIL import Image, ImageChops
from image_tools_sidecar import _common, _diffusers, masked_edit


@pytest.fixture(scope="module")
def camera(tmp_path_factory):
    folder = tmp_path_factory.mktemp("camera")
    image = folder / "source.png"
    mask = folder / "mask.png"
    Image.new("RGB", (8000, 6000), "#553322").save(image)
    selection = Image.new("L", (8000, 6000))
    selection.paste(255, (7410, 5080, 7560, 5220))
    selection.save(mask)
    return image, mask


def paint(**kwargs):
    size = kwargs["images"][0].size
    assert max(size) <= 1024
    return Image.new("RGB", size, "red"), {}


def test_camera_selection_never_changes_an_unselected_pixel(camera, tmp_path):
    image, mask = camera
    dest = tmp_path / "local.png"
    with patch.object(_diffusers, "run_family_images", paint):
        receipt = masked_edit.masked_edit(
            family="flux-2-klein", model_dir="", image_path=image, mask_path=mask,
            out_path=dest, params=_diffusers.Params(prompt="paint red"))
    with Image.open(dest) as result, Image.open(image) as source:
        assert result.size == source.size
        assert ImageChops.difference(result, source).getbbox() == (7410, 5080, 7560, 5220)
        assert receipt["changed_pixels_outside_blend_zone"] == 0


def test_camera_whole_instruction_returns_actual_model_resolution(camera, tmp_path):
    image, _ = camera
    dest = tmp_path / "whole.png"
    with patch.object(_diffusers, "run_family_images", paint):
        _diffusers.run(family="flux-2-klein", model_dir="", image_paths=[image], out_path=dest,
                       params=_diffusers.Params(prompt="paint red"))
    with Image.open(dest) as result:
        receipt = json.loads(result.info["vrooli_diffusers_provenance"])
        assert receipt["source_rasters"][0]["width"] == 8000
        assert result.size == (1024, 768)
        assert receipt["output_size"] == list(result.size)


def test_reject_oversize_before_decode(camera):
    with pytest.raises(ValueError, match="exceeds"):
        _common.load_oriented_image(camera[0], 47_999_999)
