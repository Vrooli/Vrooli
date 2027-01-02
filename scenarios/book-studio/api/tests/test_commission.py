import io
import json

import pytest

from book_studio.commission import catalog, compose
from book_studio.quality import QualityLedger, main


def test_brief_joins_styles_route_and_skills(tmp_path):
    ledger = QualityLedger(tmp_path, tmp_path / "store")
    resources = catalog(ledger)
    assert {"cover", "illustration", "interactive"} == {s["role"] for s in resources["styles"]}
    result = compose(ledger, {"brief": "The first shift", "route": "lesson", "type": "exercise-workbook",
                              "cover": "botanical-herbarium-cover", "purpose": "study"})
    assert "book-studio-interactive-design" in result["skills"]
    assert "book-studio-improve" in result["skills"]
    assert "botanical-herbarium-cover@" in result["prompt"]
    assert "Register the brief" not in result["prompt"]
    assert not (tmp_path / "requests").exists()


@pytest.mark.parametrize("patch", [{"research":"unknown"}, {"brief":" "}, {"skills":["unknown"]}, {"purpose":"production?"},
                                    {"illustration":"botanical-herbarium-cover"}, {"route":"typo"}])
def test_bad_selection_is_not_silently_ignored(tmp_path, patch):
    with pytest.raises(ValueError):
        compose(QualityLedger(tmp_path, tmp_path / "store"), {"brief":"Moon", **patch})


def test_repeated_save_restores_same_prompt(tmp_path, monkeypatch, capsys):
    options = ["--quality-dir", str(tmp_path), "--store-dir", str(tmp_path / "store")]
    for _ in range(2):
        monkeypatch.setattr("sys.stdin", io.StringIO('{"brief":"Moon"}'))
        assert main(options + ["commission", "--save"]) == 0
        result = json.loads(capsys.readouterr().out)
    assert main(options + ["requests"]) == 0
    assert json.loads(capsys.readouterr().out)["requests"] == [result]


def test_research_direction_is_in_the_saved_input_and_prompt(tmp_path):
    ledger = QualityLedger(tmp_path, tmp_path / "store")
    first = compose(ledger, {"brief": "Moon"})
    assert first["input"]["research"] == "first"
    assert "Research first." in first["prompt"]
    local = compose(ledger, {"brief": "Moon", "research": "local"})
    assert "local sources only" in local["prompt"]
    assert local["id"] != first["id"]
