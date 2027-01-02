import array
import json
import subprocess
import sys
import wave
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
TOOL = HERE / "film_assemble.py"
sys.path.insert(0, str(HERE))
import film_assemble as fa
import episode_plan as ep


def run(*args, check=True):
    completed = subprocess.run([sys.executable, str(TOOL), *args], cwd=ROOT, capture_output=True, text=True)
    if check and completed.returncode != 0:
        raise AssertionError(f"command failed: {args}\nstdout: {completed.stdout}\nstderr: {completed.stderr}")
    return completed


def write_tone(path: Path, value: int, frames: int) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    with wave.open(str(path), "wb") as handle:
        handle.setnchannels(1)
        handle.setsampwidth(2)
        handle.setframerate(fa.RATE)
        handle.writeframes(array.array("h", [value] * frames).tobytes())


def test_mix_timeline_places_segments_at_offsets(tmp_path):
    a = tmp_path / "a.wav"
    b = tmp_path / "b.wav"
    write_tone(a, 1000, 1200)   # 0.05s at 24k
    write_tone(b, 2000, 1200)
    buffer = fa.mix_timeline([(a, 0.0), (b, 0.5)], 1.0)
    assert len(buffer) == fa.RATE
    assert buffer[0] == 1000
    assert buffer[int(0.5 * fa.RATE)] == 2000
    assert buffer[fa.RATE - 1] == 0


def test_mix_timeline_sums_overlaps_and_clips(tmp_path):
    a = tmp_path / "a.wav"
    b = tmp_path / "b.wav"
    write_tone(a, 30000, 100)
    write_tone(b, 30000, 100)
    buffer = fa.mix_timeline([(a, 0.0), (b, 0.0)], 0.001)
    assert buffer[0] == 32767  # clipped, not wrapped


def test_write_and_read_roundtrip(tmp_path):
    samples = array.array("h", [5, -5, 12345, -12345])
    out = tmp_path / "x.wav"
    fa.write_wav(out, samples)
    assert fa.read_mono_24k(out).tolist() == samples.tolist()


def test_check_reports_missing_beats():
    plan = ep.compose(channel="pbs-space-time", runtime=600, seed=1)
    empty = {"beats": {}}
    problems = fa.check(plan, empty)
    assert len(problems) == len(plan["sections"])
    full = {"beats": {s["role"]: {"text": "x"} for s in plan["sections"]}}
    assert fa.check(plan, full) == []


def test_scaffold_script_cli_covers_every_beat(tmp_path):
    plan_path = tmp_path / "ep.json"
    plan_path.write_text(json.dumps(ep.compose(kit="math-video", runtime=600, seed=1)))
    script_path = tmp_path / "script.json"
    run("scaffold-script", "--plan", str(plan_path), "--out", str(script_path))
    doc = json.loads(script_path.read_text())
    assert set(doc["beats"].keys()) == {s["role"] for s in json.loads(plan_path.read_text())["sections"]}


def test_check_cli_fails_on_incomplete_script(tmp_path):
    plan_path = tmp_path / "ep.json"
    plan_path.write_text(json.dumps(ep.compose(kit="math-video", runtime=600, seed=1)))
    script_path = tmp_path / "script.json"
    script_path.write_text(json.dumps({"beats": {}}))
    completed = run("check", "--plan", str(plan_path), "--script", str(script_path), check=False)
    assert completed.returncode == 1
    assert "no narration" in completed.stdout


def test_find_audio_tools_resolves_a_path():
    # The local TTS route is configured in this environment.
    assert "audio-tools" in fa.find_audio_tools()


def test_synth_music_bed_is_bounded_and_fades():
    buf = fa.synth_music_bed(6.0)
    assert len(buf) == int(6.0 * fa.RATE)
    assert max(abs(v) for v in buf) > 0          # it actually makes sound
    # the first and last 10 ms are faded toward silence (no click)
    assert abs(buf[0]) < 500 and abs(buf[-1]) < 500


def test_duck_and_mix_attenuates_music_under_the_voice():
    n = fa.RATE  # 1 s
    narration = array.array("h", [0] * n)
    music = array.array("h", [8000] * n)
    # silence: music passes near full gain
    quiet = fa.duck_and_mix(narration, music, music_gain_db=0.0, duck_db=-20.0)
    assert quiet[n // 2] > 4000
    # voice present: bed is ducked well below the unducked level
    loud = array.array("h", [9000] * n)
    ducked = fa.duck_and_mix(loud, music, music_gain_db=0.0, duck_db=-20.0)
    music_part = ducked[n - 1] - loud[n - 1]  # music contribution at the end
    assert music_part < quiet[n // 2] * 0.5


def test_mix_never_clips_beyond_int16():
    n = 200
    narration = array.array("h", [30000] * n)
    music = array.array("h", [30000] * n)
    out = fa.duck_and_mix(narration, music, music_gain_db=0.0, duck_db=0.0)
    assert all(-32768 <= v <= 32767 for v in out)
