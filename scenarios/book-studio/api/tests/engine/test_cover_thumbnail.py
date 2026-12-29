from PIL import Image

from book_studio.engine.checks import cover


def test_thumbnail_check_sizes_and_blur_variants(tmp_path, monkeypatch):
    image = tmp_path / "cover.png"
    Image.new("RGB", (600, 900), "white").save(image)
    seen = []

    def ocr(path):
        seen.append(Image.open(path).size)
        return {"blocks": [{"text": "A Season We Can Hold", "confidence": 0.99,
                            "box": {"height": 16}}]}

    monkeypatch.setattr(cover, "read_lettering", ocr)
    report = cover.inspect_cover_thumbnail(image, "A Season We Can Hold")
    assert report["passed"] is True
    assert len(report["checks"]) == 6
    assert set(seen) == {(67, 100), (107, 160)}


def test_low_confidence_and_small_x_height_fail_closed(tmp_path, monkeypatch):
    image = tmp_path / "cover.png"
    Image.new("RGB", (600, 900), "white").save(image)
    monkeypatch.setattr(cover, "read_lettering", lambda _path: {
        "blocks": [{"text": "A Season We Can Hold", "confidence": 0.6,
                    "box": {"height": 8}}]})
    report = cover.inspect_cover_thumbnail(image, "A Season We Can Hold")
    assert report["passed"] is False
    assert {failure for check in report["checks"] for failure in check["failures"]} == {
        "low_ocr_confidence", "x_height_below_minimum"}
