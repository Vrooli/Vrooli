"""Render timed, picture-anchored vector cues through libass."""

from math import atan2, cos, hypot, isfinite, sin
import re


def arrow_points(points, width):
    normals = []
    for first, last in zip(points, points[1:]):
        dx, dy = last[0] - first[0], last[1] - first[1]
        length = hypot(dx, dy)
        if not length:
            raise ValueError("Arrow has a zero-length segment")
        normals.append((-dy / length, dx / length))
    tip = points[-1]
    direction = atan2(tip[1] - points[-2][1], tip[0] - points[-2][0])
    head = min(width * 2.7, hypot(tip[0] - points[-2][0], tip[1] - points[-2][1]) * .85)
    base = (tip[0] - cos(direction) * head, tip[1] - sin(direction) * head)
    spine = [*points[:-1], base]
    edge = []
    for i, (x, y) in enumerate(spine):
        left, right = normals[max(0, i - 1)], normals[min(i, len(normals) - 1)]
        nx, ny = (left[0] + right[0]) / 2, (left[1] + right[1]) / 2
        edge.append(((x + nx * width / 2, y + ny * width / 2),
                     (x - nx * width / 2, y - ny * width / 2)))
    nx, ny = normals[-1]
    return ([pair[0] for pair in edge] + [(base[0] + nx * width * 1.3, base[1] + ny * width * 1.3), tip,
            (base[0] - nx * width * 1.3, base[1] - ny * width * 1.3)] +
            [pair[1] for pair in reversed(edge)])


def polygon(points):
    return "m " + " l ".join(f"{x:.0f} {y:.0f}" for x, y in points)


def compile_graphics(cues, length, stamp, width=1080, height=1920):
    for cue in cues:
        start, end = cue["start"], cue["end"]
        if not 0 <= start < end <= length:
            raise ValueError(f"Graphic lies outside cut: {cue}")
        points = cue["points"]
        kind = cue["kind"]
        required = 2 if kind == "arrow" else 3
        if kind not in {"arrow", "tile"} or len(points) < required or any(
                len(point) != 2 or not all(isfinite(v) for v in point)
                or not (0 <= point[0] <= width and 0 <= point[1] <= height) for point in points):
            raise ValueError(f"Invalid vector geometry: {cue}")
        width = cue.get("width", 20)
        color = cue.get("color", "FFD865")
        fill = cue.get("fill", color)
        opacity = cue.get("opacity", .14 if kind == "tile" else 1)
        if not 2 <= width <= 48 or not 0 <= opacity <= 1 or not all(
                re.fullmatch("[0-9A-Fa-f]{6}", value) for value in (color, fill)):
            raise ValueError(f"Invalid vector style: {cue}")
        bgr = color[4:6] + color[2:4] + color[0:2]
        if kind == "arrow":
            points = arrow_points(points, width)
        # A transparent fill with an opaque outline leaves the square readable.
        alpha = f"{round(255 * (1 - opacity)):02X}"
        fill_bgr = fill[4:6] + fill[2:4] + fill[0:2]
        border = bgr if kind == "tile" else "242019"
        outline = width / 3 if kind == "tile" else 5
        tags = (rf"{{\an7\pos(0,0)\p1\bord{outline:.1f}\shad0"
                rf"\1c&H{fill_bgr}&\3c&H{border}&\1a&H{alpha}&\fad(90,120)}}")
        yield f"Dialogue: 0,{stamp(start)},{stamp(end)},dialogue,,0,0,0,,{tags}{polygon(points)}"
