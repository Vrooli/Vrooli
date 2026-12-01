"""Compose a restrained original score against named picture and story cues."""

import math

import numpy as np


def score(count, fps, rate, spans):
    result = np.zeros((count, 2), dtype=np.float32)
    noise = np.random.default_rng(74)
    planets = (55., 65.41, 48.999, 55., 41.20, 55.)
    chapter = -1
    last_source = None
    for span in spans:
        start = round(span["start_frame"] * rate / fps)
        stop = min(count, round(span["end_frame"] * rate / fps))
        t = np.arange(stop-start, dtype=np.float32) / rate
        if not len(t):
            continue
        changed = last_source != span["source_beat"]
        if changed:
            chapter += 1
            last_source = span["source_beat"]
        if span["id"] in {"can-it-collapse", "no-pole"}:
            continue
        pitch = planets[chapter % len(planets)]
        envelope = np.minimum(1, t / 1.1) * np.minimum(1, (t[-1]-t) / 1.2)
        for channel, phase in enumerate((-.28, .28)):
            pad = (0.007*np.sin(math.tau*pitch*t+phase)
                   + 0.005*np.sin(math.tau*pitch*1.5*t+.23*np.sin(2.2*t)+phase)
                   + 0.0025*np.sin(math.tau*pitch*2.0*t))
            result[start:stop, channel] += pad*envelope
        if changed or span["id"] in {"product", "translate", "the-box"}:
            delay = min(len(t)-1, round(rate*.47))
            size = min(len(t)-delay, rate*2)
            u = np.arange(size,dtype=np.float32)/rate
            strike = np.sin(math.tau*pitch*4*u) + .29*np.sin(math.tau*pitch*6.02*u)
            strike *= .016*np.minimum(1,u/.012)*np.exp(-u*2.7)
            if span["id"] in {"locked", "product", "the-box"}:
                strike += .012*noise.normal(0,1,size)*np.exp(-u*62)*(1-np.exp(-u*290))
            result[start+delay:start+delay+size] += strike[:,None]
    return result
