"""Adaptive speech extraction/enhancement worker (route local-adaptive-extract-v3).

Runs as a one-shot process with one JSON request path argument. The classical
signal-processing core needs only numpy + scipy, so extraction keeps working
when the optional neural speech-enhancement model is unavailable.

Pipeline:

1. High-pass at 60 Hz to remove rumble and DC.
2. Estimate a bias-corrected noise PSD from the 10th percentile of STFT power
   per frequency bin and derive the global SNR plus the low-band (<800 Hz)
   energy fraction.
3. Regime selection:
   - SNR below 6 dB and low-band fraction below 8%: whispered/breathy speech.
     Preserve phase and consonant timing with a 7 kHz fourth-order low-pass
     and a smooth -3 dB high shelf above 4 kHz.
   - SNR below 6 dB with voiced low-band energy: wideband noise. Use the
     optional local DPDFNet8 neural speech-enhancer at a 12 dB attenuation
     limit (voice-preserving; validated on held-out noisy clips), resample back
     to the input rate, and trim residual high-band hiss with a -1 dB shelf
     above 4 kHz. If the neural runtime is absent, fall back to the
     decision-directed Wiener gain (over-subtraction 1.0, alpha 0.97, gain
     floor 0.12, gain smoothing).
   - SNR at or above 6 dB: if the 2.5-4 kHz band is flat speech-free noise
     (spectral flatness >= 0.40), treat the clip as band-limited mumbling and
     recover 100-2200 Hz with a zero-phase band-pass; otherwise pass the
     high-passed speech through unchanged (clean and far-field).
4. Loudness handling: only raise clips quieter than -30 dBFS to -20 dBFS and
   peak-limit above 0.98 so audible clips keep their level.

No noisy speech is synthesized or cloned; statistics are returned as JSON.
"""

import json
import math
import os
import sys
import time
import wave

import numpy as np
from scipy import signal as sps


def read_wav(path):
    with wave.open(path, "rb") as w:
        sr = w.getframerate()
        ch = w.getnchannels()
        n = w.getnframes()
        raw = w.readframes(n)
    x = np.frombuffer(raw, dtype="<i2").astype(np.float64) / 32768.0
    if ch > 1:
        x = x.reshape(-1, ch).mean(axis=1)
    return x, sr


def write_wav(path, x, sr):
    # Invert read_wav exactly. Positive full scale must saturate before casting.
    pcm = np.rint(x * 32768.0)
    np.clip(pcm, -32768, 32767, out=pcm)
    data = pcm.astype("<i2").tobytes()
    with wave.open(path, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(sr)
        w.writeframes(data)


def hp(x, sr, fc=60.0):
    sos = sps.butter(2, fc / (sr / 2.0), btype="highpass", output="sos")
    return sps.sosfiltfilt(sos, x)


def stft(x, n_fft=512, hop=128):
    win = sps.get_window("hann", n_fft, fftbins=True)
    pad = n_fft
    xp = np.pad(x, (pad, pad))
    n_frames = 1 + (len(xp) - n_fft) // hop
    frames = np.lib.stride_tricks.sliding_window_view(xp, n_fft)[::hop][:n_frames]
    return np.fft.rfft(frames * win, axis=1), win, pad


def istft(Z, win, hop, length, pad):
    n_fft = len(win)
    frames = np.fft.irfft(Z, n=n_fft, axis=1) * win
    out = np.zeros((len(frames) - 1) * hop + n_fft)
    norm = np.zeros_like(out)
    for i, fr in enumerate(frames):
        s = i * hop
        out[s:s + n_fft] += fr
        norm[s:s + n_fft] += win * win
    out = out / np.maximum(norm, 1e-8)
    return out[pad:pad + length]


def estimate_noise(P):
    """Bias-corrected 10th-percentile noise PSD per bin, smoothed in frequency."""
    pct = 10.0
    noise = np.percentile(P, pct, axis=0)
    noise = noise / (-math.log(1.0 - pct / 100.0))
    noise = np.convolve(noise, [0.25, 0.5, 0.25], mode="same") + 1e-12
    return noise


def wiener_gain(P, noise, floor=0.12, alpha=0.97):
    """Decision-directed Wiener amplitude gain with time/frequency smoothing."""
    gain = np.ones_like(P)
    prev_post = np.zeros(P.shape[1])
    prev_gain = np.ones(P.shape[1])
    for t in range(P.shape[0]):
        gamma = P[t] / noise
        xi = alpha * (prev_gain ** 2) * prev_post + (1.0 - alpha) * np.maximum(gamma - 1.0, 0.0)
        g = xi / np.maximum(1.0 + xi, 1e-12)
        g = np.maximum(g, floor)
        g = np.convolve(g, [0.25, 0.5, 0.25], mode="same")
        gain[t] = g
        prev_post = gamma
        prev_gain = g
    if P.shape[0] > 2:
        gain[1:-1] = 0.25 * gain[:-2] + 0.5 * gain[1:-1] + 0.25 * gain[2:]
    return gain


def high_shelf(x, sr, g_db, fc=4000.0, width_oct=0.5):
    """Smooth zero-phase spectral shelf applied with STFT gain."""
    if abs(g_db) < 1e-6:
        return x
    Z, win, pad = stft(x, 512, 128)
    freqs = np.arange(Z.shape[1]) * sr / 512.0
    g = 10.0 ** (
        g_db * 0.5
        * (1.0 + np.tanh((np.log2(np.maximum(freqs, 1.0)) - math.log2(fc)) / width_oct))
        / 20.0
    )
    Z *= g[None, :]
    return istft(Z, win, 128, len(x), pad)


def load_neural(model_path, site_dir, atten_db):
    """Load the optional local DPDFNet8 ONNX denoiser. Fail closed to classical."""
    if not model_path or not os.path.isfile(model_path):
        return None, "neural model file absent"
    if site_dir and os.path.isdir(site_dir) and site_dir not in sys.path:
        sys.path.append(site_dir)
    try:
        import sherpa_onnx
        cfg = sherpa_onnx.OfflineSpeechDenoiserConfig(
            model=sherpa_onnx.OfflineSpeechDenoiserModelConfig(
                dpdfnet=sherpa_onnx.OfflineSpeechDenoiserDpdfNetModelConfig(
                    model=model_path, attenuation_limit_db=float(atten_db)
                ),
                debug=False,
                num_threads=2,
                provider="cpu",
            )
        )
        if not cfg.validate():
            return None, "invalid neural config"
        return sherpa_onnx.OfflineSpeechDenoiser(cfg), None
    except Exception as exc:  # noqa: BLE001 -- fall back to classical route
        return None, f"neural unavailable: {type(exc).__name__}"


def neural_denoise(x, sr, denoiser):
    """Run DPDFNet8 and return audio resampled back to the input rate/length."""
    out = denoiser(x.astype(np.float32), int(sr))
    y = np.asarray(out.samples, dtype=np.float64)
    out_sr = int(out.sample_rate)
    if out_sr != sr and len(y) > 0:
        y = sps.resample_poly(y, sr, out_sr)
    if len(y) > len(x):
        y = y[:len(x)]
    elif len(y) < len(x):
        y = np.pad(y, (0, len(x) - len(y)))
    return y


def enhance(x, sr, neural_model=None, neural_site=None, atten_db=12.0):
    y = hp(x.astype(np.float64).copy(), sr, 60.0)
    n_fft = 512
    hop = 128
    Z, win, pad = stft(y, n_fft, hop)
    P = np.abs(Z) ** 2
    noise = estimate_noise(P)
    speech = np.maximum(P - noise[None, :], 0.0)
    snr_db = 10.0 * math.log10(
        (float(speech.sum()) + 1e-12) / (float(noise.sum()) * P.shape[0] + 1e-12)
    )
    del speech
    freqs = np.arange(P.shape[1]) * sr / float(n_fft)
    lo_band = (freqs >= 60.0) & (freqs < 800.0)
    hi_band = (freqs >= 4000.0) & (freqs < 8000.0)
    cnt_band = (freqs >= 60.0) & (freqs < 8000.0)
    total = float(P[:, cnt_band].sum()) + 1e-12
    low_ratio = float(P[:, lo_band].sum()) / total
    hf_ratio = float(P[:, hi_band].sum()) / total
    flat_band = (freqs >= 2500.0) & (freqs < 4000.0)
    if np.any(flat_band):
        flat_power = P[:, flat_band]
        hf_flatness = float(
            np.exp(np.mean(np.log(flat_power + 1e-12)))
            / (np.mean(flat_power) + 1e-12)
        )
        del flat_power
    else:
        hf_flatness = 0.0

    method = "passthrough"
    backend = "classical"
    denoise_applied = False
    max_eq_db = 0.0
    neural_note = None
    if snr_db < 6.0:
        if low_ratio < 0.08:
            # Whispered/breathy speech: keep phase, limit bandwidth and shave
            # high-frequency noise with a smooth shelf.
            del Z, P
            # At or below 14 kHz the input is already limited to 7 kHz.
            if sr > 14000:
                sos = sps.butter(4, 7000.0, fs=sr, btype="lowpass", output="sos")
                y = sps.sosfiltfilt(sos, y)
            out = high_shelf(y, sr, -3.0, 4000.0, width_oct=0.25)
            method = "bandwidth-limited"
            denoise_applied = True
            max_eq_db = -3.0
        else:
            denoiser, neural_note = load_neural(neural_model, neural_site, atten_db)
            if denoiser is not None:
                del Z, P
                out = neural_denoise(y, sr, denoiser)
                out = high_shelf(out, sr, -1.0, 4000.0)
                method = "neural-dpdfnet8-denoise"
                backend = "neural"
                denoise_applied = True
                max_eq_db = -1.0
            else:
                gain = wiener_gain(P, noise)
                Z *= gain
                del gain, P
                out = istft(Z, win, hop, len(y), pad)
                method = "spectral-denoise"
                denoise_applied = True
    elif hf_flatness >= 0.40:
        # Mumbled speech here is band-limited (<2.2 kHz) with a flat white-noise
        # tail above the speech band. Recovering the speech band removes that
        # out-of-band noise and rumble without changing the voice.
        sos = sps.butter(
            4,
            [100.0 / (sr / 2.0), 2200.0 / (sr / 2.0)],
            btype="bandpass",
            output="sos",
        )
        out = sps.sosfiltfilt(sos, x.astype(np.float64))
        method = "mumble-band-recovery"
        denoise_applied = True
    else:
        out = y

    rms = float(np.sqrt(np.mean(out ** 2)))
    rms_db = 20.0 * math.log10(max(rms, 1e-9))
    if rms > 1e-6 and rms_db < -30.0:
        out = out * (10.0 ** (-20.0 / 20.0) / rms)
    peak = float(np.max(np.abs(out))) if len(out) else 0.0
    if peak > 0.98:
        out = out * (0.98 / peak)

    stats = {
        "snr_est_db": round(float(snr_db), 2),
        "hf_ratio": round(float(hf_ratio), 4),
        "low_ratio": round(float(low_ratio), 4),
        "hf_flatness": round(float(hf_flatness), 4),
        "denoise_applied": denoise_applied,
        "max_eq_db": round(float(max_eq_db), 2),
        "method": method,
        "backend": backend,
        "neural_available": backend == "neural",
        "neural_note": neural_note,
        "attenuation_limit_db": round(float(atten_db), 2) if backend == "neural" else 0.0,
    }
    return out, stats


def main():
    req_path = sys.argv[1]
    with open(req_path, "r", encoding="utf-8") as f:
        req = json.load(f)
    t0 = time.perf_counter()
    x, sr = read_wav(req["input_path"])
    stats = {"input_duration_ms": round(len(x) / float(sr) * 1000.0, 1)}
    if req.get("bypass"):
        y = x
        stats.update({
            "snr_est_db": 0.0, "hf_ratio": 0.0, "low_ratio": 0.0, "hf_flatness": 0.0,
            "denoise_applied": False, "max_eq_db": 0.0, "method": "bypass",
            "backend": "bypass", "neural_available": False, "neural_note": None,
            "attenuation_limit_db": 0.0,
        })
    else:
        y, info = enhance(
            x, sr,
            neural_model=req.get("neural_model"),
            neural_site=req.get("neural_site"),
            atten_db=float(req.get("attenuation_limit_db", 12.0)),
        )
        stats.update(info)
    write_wav(req["output_path"], y, sr)
    stats.update({
        "ok": True,
        "sample_rate": int(sr),
        "output_duration_ms": round(len(y) / float(sr) * 1000.0, 1),
        "latency_ms": round((time.perf_counter() - t0) * 1000.0, 1),
    })
    sys.stdout.write(json.dumps(stats, separators=(",", ":")) + "\n")
    sys.stdout.flush()


if __name__ == "__main__":
    main()
