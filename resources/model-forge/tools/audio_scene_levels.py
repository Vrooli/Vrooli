"""Design paired experiments on the reference receiver's quantized stems."""
import math

import audio_scene as scene


def active_snr(pcm, speaker):
    """Measure speech against the noise stem over this speaker's own activity."""
    if speaker not in ("target", "interferer"):
        raise ValueError("expected a speech stem")
    speech = pcm[speaker].astype(float)
    return scene.ratio(speech, pcm["noise"].astype(float), scene.active(speech))


def match_active_snr(spec, root, speaker, requested_db):
    """Return a v1 scene spec, holding relative speech levels and noise seed fixed.

    snr_db in v1 is relative to target activity. A delayed second speaker
    can encounter different noise energy, especially for recorded backgrounds.
    Measure the rendered stems rather than assuming a stationary noise floor.
    """
    if type(requested_db) not in (int, float) or not -40 <= requested_db <= 60:
        raise ValueError("expected a finite SNR within the scene calibration range")
    if "speaker_level_db" not in spec or "interferer" not in spec:
        raise ValueError("expected two speakers with independently measured levels")
    if spec.keys() & {"wind", "impact"}:
        raise ValueError("additional noise stems are not included in this SNR")
    candidate = dict(spec, snr_db=requested_db)
    for _ in range(4):
        pcm, _ = scene.render(candidate, root)
        error = requested_db - active_snr(pcm, speaker)
        if math.isfinite(error) and abs(error) <= .05:
            return candidate
        candidate["snr_db"] += error
    raise ValueError("unable to match active speech SNR after quantization")
