"""Motion-compensated blending of the changes made by a clip face swap."""

from dataclasses import dataclass

import numpy as np
from PIL import Image
from scipy.ndimage import map_coordinates
from skimage.registration import optical_flow_ilk
from skimage.transform import resize

_FLOW_MAX_EDGE = 320
_CURRENT_WEIGHT = 0.65
_NEIGHBOR_WEIGHT = 0.175


@dataclass
class _Frame:
    original: np.ndarray
    edited: np.ndarray
    gray: np.ndarray
    difference: np.ndarray


def _prepare(source, candidate):
    original, edited = np.asarray(source), np.asarray(candidate)
    if original.shape != edited.shape or original.ndim != 3 or original.shape[2] != 3:
        raise ValueError("motion compensation requires aligned RGB frames")
    height, width = original.shape[:2]
    scale = min(1, _FLOW_MAX_EDGE / max(width, height))
    shape = (max(2, round(height * scale)), max(2, round(width * scale)))
    gray = np.asarray(source.convert("L"), dtype=np.float32) / 255
    if shape != (height, width):
        gray = resize(gray, shape, order=1, anti_aliasing=True).astype(np.float32, copy=False)
    return _Frame(original, edited, gray, edited.astype(np.int16) - original)


def _motion(current, upcoming):
    settings = {"radius": 7, "num_warp": 3, "gaussian": True, "prefilter": True}
    return (
        optical_flow_ilk(current.gray, upcoming.gray, **settings),
        optical_flow_ilk(upcoming.gray, current.gray, **settings),
    )


def _sample(image, coordinates):
    return map_coordinates(image, coordinates, order=1, mode="nearest", prefilter=False).astype(np.float32, copy=False)


def _align(current, neighbor, fields, coordinates):
    forward, reverse = fields
    scale = np.array(current.gray.shape, dtype=np.float32) / np.array(current.original.shape[:2], dtype=np.float32)
    scaled_coordinates = (coordinates + 0.5) * scale[:, None] - 0.5
    displacement = np.stack([_sample(axis, scaled_coordinates) for axis in forward])
    destination = scaled_coordinates + displacement
    reverse_displacement = np.stack([_sample(axis, destination) for axis in reverse])
    shifted = (destination + 0.5) / scale[:, None] - 0.5
    round_trip = (displacement + reverse_displacement) / scale[:, None]
    round_trip_error = np.hypot(round_trip[0], round_trip[1])
    brightness_error = (_sample(neighbor.gray, destination) - _sample(current.gray, scaled_coordinates)) * 255
    confidence = np.exp(-0.5 * (round_trip_error / 1.8)**2 - 0.5 * (brightness_error / 15)**2)
    channels = np.moveaxis(neighbor.difference, -1, 0)
    color = np.stack([_sample(channel.astype(np.float32), shifted) for channel in channels], axis=1)
    return color, confidence


def _blend(frame, neighbors):
    # Restrict the correction to pixels changed by the current verified swap.
    location = np.nonzero(np.any(np.abs(frame.difference) > 1, axis=2))
    if not location[0].size or not neighbors:
        return Image.fromarray(frame.edited)
    coordinates = np.asarray(location, dtype=np.float32)
    weights = np.full(location[0].size, _CURRENT_WEIGHT, dtype=np.float32)
    difference = frame.difference[location].astype(np.float32) * _CURRENT_WEIGHT
    for neighbor, fields in neighbors:
        aligned, confidence = _align(frame, neighbor, fields, coordinates)
        weight = _NEIGHBOR_WEIGHT * confidence
        weights += weight
        difference += aligned * weight[:, None]
    result = frame.edited.copy()
    adjusted = frame.original[location] + difference / weights[:, None]
    result[location] = np.clip(np.rint(adjusted), 0, 255).astype(np.uint8)
    return Image.fromarray(result)


def stabilize(pairs):
    """Use one frame of lookahead and retain at most three frame pairs."""
    stream = iter(pairs)
    pair = next(stream, None)
    if pair is None:
        return
    previous, incoming = None, None
    current = _prepare(*pair)
    for pair in stream:
        upcoming = _prepare(*pair)
        forward, backward = _motion(current, upcoming)
        neighbors = [(upcoming, (forward, backward))]
        if previous is not None and incoming is not None:
            neighbors.insert(0, (previous, incoming))
        yield _blend(current, neighbors)
        previous, current = current, upcoming
        incoming = (backward, forward)
    yield _blend(current, [(previous, incoming)] if previous is not None else [])
