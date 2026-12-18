import pytest

from .clip_segment import TrackedColor

np = pytest.importorskip("numpy")
Image = pytest.importorskip("PIL.Image")
pytest.importorskip("scipy")


@pytest.mark.parametrize("tone", ["match_midtone", "preserve_shadows"])
def test_recolor_preserves_outside_pixels_and_internal_shading(tone):
    pixels = np.full((24, 24, 3), (37, 58, 63), dtype=np.uint8)
    mask = np.zeros((24, 24), dtype=bool)
    mask[4:20, 4:20] = True
    pixels[12:20, 4:20] = (58, 81, 86)
    result = np.asarray(TrackedColor(np, "#dfcfb0", tone).apply(Image.fromarray(pixels), mask))
    np.testing.assert_array_equal(result[~mask], pixels[~mask])
    assert np.linalg.norm(result[8, 8].astype(np.float32) - pixels[8, 8]) > 25
    assert result[16, 8].mean() > result[8, 8].mean()
