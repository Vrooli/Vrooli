"""Serialize normalized mono model output once, independent of capture gain."""
import io
import wave

import numpy as np


def model_wav(samples):
    """16 kHz WAV using the separator's symmetric signed PCM16 scale."""
    x = np.asarray(samples)
    if x.ndim != 1 or not x.size or x.dtype.kind != 'f' or not np.isfinite(x).all():
        raise ValueError("expected finite, nonempty mono float audio")
    pcm = np.rint(np.clip(x.astype(np.float64), -1, 1) * 32767).astype('<i2')
    buf = io.BytesIO()
    with wave.open(buf, 'wb') as stream:
        stream.setparams((1, 2, 16000, 0, 'NONE', ''))
        stream.writeframes(pcm.tobytes())
    return buf.getvalue()
