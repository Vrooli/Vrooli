"""Continuous visual explanations for number-theory scenes."""

from functools import lru_cache
import math

import numpy as np
from PIL import Image, ImageDraw

from visuals import eased, font


W, H = 1280, 720
PAPER = "#f5efdc"
MUTED = "#9baec3"
GOLD = "#ffd17d"
MINT = "#86ead0"
INK = "#080f20"
GRID = "#21334e"
RED = "#ff8e91"


@lru_cache
def backdrop():
    y, x = np.ogrid[:H, :W]
    glow = np.exp(-((x / W - .63) ** 2 * 3 + (y / H - .22) ** 2 * 5))
    return Image.fromarray(np.stack(
        [8 + glow * 8, 15 + glow * 13, 31 + glow * 22], axis=-1).astype(np.uint8))


def text(draw, xy, value, size, color=PAPER, family="sans", anchor="la"):
    draw.text(xy, value, fill=color, font=font(size, family), anchor=anchor)


def dot(draw, x, y, radius, color, width=0):
    points = (x-radius, y-radius, x+radius, y+radius)
    if width:
        draw.ellipse(points, outline=color, width=width)
    else:
        draw.ellipse(points, fill=color)


def line(draw, points, color=GRID, width=2):
    draw.line(points, fill=color, width=width, joint="curve")


def arrow(draw, start, end, color=MINT, width=4):
    line(draw, (start, end), color, width)
    a = math.atan2(end[1]-start[1], end[0]-start[0])
    draw.polygon([end, *[(end[0]-13*math.cos(a + turn), end[1]-13*math.sin(a + turn))
                          for turn in (-.48, .48)]], fill=color)


def curve(draw, points, fraction, color, width=4):
    stop = max(2, round(len(points)*fraction))
    line(draw, points[:stop], color, width)


def heading(draw, chapter, title, note):
    text(draw, (73, 43), chapter.upper(), 17, MINT, "mono")
    text(draw, (73, 81), title, 48, PAPER, "serif")
    text(draw, (74, 157), note, 24, MUTED)


def zeta(draw, step, p, scene):
    x0, x1, top, base = 460, 1040, 225, 570
    mid = (x0+x1)//2
    for x in range(x0, x1+1, 58):
        line(draw, [(x, top), (x, base)])
    for ordinate in (0, 10, 20, 30, 40):
        y = base - ordinate * 7.7
        line(draw, [(x0-45, y), (x1+45, y)])
        if ordinate:
            text(draw, (x0-53, y), str(ordinate), 17, MUTED, "mono", "rm")
    line(draw, [(mid, top-17), (mid, base)], MINT, 3)
    text(draw, (mid, 586), "½", 30, MINT, anchor="ma")
    text(draw, (x0, 583), "0", 24, MUTED, anchor="ma")
    text(draw, (x1, 583), "1", 24, MUTED, anchor="ma")
    text(draw, (x1+55, base-4), "Re(s)", 21, MUTED)
    text(draw, (x0-55, top+1), "Im(s)", 21, MUTED, anchor="ra")
    text(draw, (80, 320), "ζ(s) = 0", 62, PAPER, "serif")
    text(draw, (80, 420), "Nontrivial zeros", 26, MUTED)
    zeros = (14.134725, 21.022040, 25.010858, 30.424876, 32.935062, 37.586178, 40.918719)
    for i, value in enumerate(zeros):
        y = base-value*7.7
        pop = eased(p*2.4-i*.14) if step == 0 else 1
        if pop:
            dot(draw, mid, y, 5+2*pop, GOLD)
    if scene.get("hypothetical") and step:
        y = base-19*7.7
        x = mid+128
        if scene.get("zero_box"):
            edge = mid + 65
            draw.rectangle((edge, base-250, mid+272, base), outline=MINT, width=2)
            text(draw, (edge, base+38), "Twists: zero-free box", 18, MINT)
        dot(draw, x, y, 9+2.5*math.sin(p*math.tau), RED, 3)
        text(draw, (x+22, y-8), "hypothetical zero", 22, RED)
        arrow(draw, (x-10, y), (mid+7, y), MINT, 2)


@lru_cache
def prime_plot():
    limit = 260
    assignments = [True]*(limit+1)
    assignments[:2] = [False, False]
    for i in range(2, math.isqrt(limit)+1):
        if assignments[i]:
            assignments[i*i::i] = [False] * (1+(limit-i*i)//i)
    psi = [0.]*(limit+1)
    for p in range(2, limit+1):
        if assignments[p]:
            power = p
            while power <= limit:
                psi[power] = math.log(p)
                power *= p
    return np.cumsum(psi)


def primes(draw, step, p, _):
    left, right, top, bottom = 113, 1190, 234, 581
    limit = 260
    count = prime_plot()
    if step < 2:
        scale = (bottom-top)/limit
        baseline = [(left + (right-left)*x/limit, bottom-x*scale) for x in range(limit+1)]
        points = [(left, bottom)]
        for i, (x, _) in enumerate(baseline[1:], 1):
            points.extend(((x, bottom-count[i-1]*scale), (x, bottom-count[i]*scale)))
        text(draw, (160, 237), "ψ(x)", 33, MINT)
        text(draw, (241, 238), "weighted count of prime powers", 22, MUTED)
    else:
        center = (top+bottom)//2
        baseline = [(left + (right-left)*x/limit, center) for x in range(limit+1)]
        scale = 8
        points = [(left, center)]
        for i, (x, _) in enumerate(baseline[1:], 1):
            points.extend(((x, center-(count[i-1]-i)*scale), (x, center-(count[i]-i)*scale)))
        text(draw, (160, 235), "ψ(x) − x", 34, GOLD)
        text(draw, (324, 237), "the error after subtracting the main trend", 22, MUTED)
    for i in range(5):
        y = top+(bottom-top)*i/4
        line(draw, [(left, y), (right, y)], GRID)
    line(draw, [(left, top), (left, bottom)], MUTED)
    line(draw, baseline, MUTED, 2)
    curve(draw, points, .10+.90*eased(p*1.7), MINT if step < 2 else GOLD)
    for val in (0, 50, 100, 150, 200, 250):
        x = left + (right-left)*val/limit
        text(draw, (x, 596), str(val), 20, MUTED, "mono", "ma")


def oscillation(draw, step, p, _):
    left, right, mid = 115, 1190, 433
    line(draw, [(left, mid), (right, mid)], MUTED, 2)
    theta = np.linspace(0, math.tau*3.25, 300)
    x = np.linspace(left, right, len(theta))
    envelopes = 35*np.exp(np.linspace(0, 1.4 if step else .7, len(theta)))
    values = envelopes*np.cos(theta)
    curve(draw, list(zip(x, mid-values)), max(.10, eased(p*1.5)), GOLD)
    if step:
        for sign in (-1, 1):
            line(draw, list(zip(x, mid+sign*envelopes)), GRID, 2)
        text(draw, (1167, 258), "growing amplitude", 24, MINT, anchor="ra")
    text(draw, (left, 607), "log x →", 21, MUTED, "mono")
    text(draw, (right, 607), "single-mode illustration", 19, MUTED, "mono", "ra")


def sieve(draw, step, p, _):
    primes = (2, 3, 5, 7, 11, 13, 17, 19, 23, 29, 31, 37)
    inert = (3, 7, 11, 19, 23, 31)
    text(draw, (80, 250), "Illustration over ℚ(i)", 30, PAPER)
    text(draw, (80, 307), "p ≡ 1 (mod 4)", 27, MUTED)
    text(draw, (80, 365), "p ≡ 3 (mod 4)", 27, MINT)
    text(draw, (80, 460), "The proof uses a different quadratic field", 22, MUTED)
    for i, prime in enumerate(primes):
        x = 445 + (i % 6) * 124
        y = 276 + (i // 6) * 128
        color = GOLD if prime in inert else MUTED
        if step and prime not in inert:
            color = "#44546a"
        phase = eased(p*3-i*.08)
        if phase:
            dot(draw, x, y, 28*phase, color, 2)
            if phase > .45:
                text(draw, (x, y), str(prime), 26, color, "mono", "mm")
    if step:
        text(draw, (446, 540), "An auxiliary field creates a prime filter.", 25, MINT)


def divisibility(draw, step, p, scene):
    values = scene.get("factors", ["2³", "3²", "5", "7"])
    if "expression" in scene:
        text(draw, (640, 247), scene["expression"], 33, PAPER, "serif", "ma")
    for i, label in enumerate(values):
        x = 230 + i*(820/max(1, len(values)-1))
        y = 374
        phase = eased(p*2-i*.19)
        if phase:
            dot(draw, x, y, 47*phase, MINT, 2)
            text(draw, (x, y), label, 37, PAPER, "mono", "mm")
            if step:
                arrow(draw, (x, y+62), (640+(x-640)*.19, 504), GOLD, 3)
    if step:
        text(draw, (640, 545), scene.get("result", "2,520 divides N"), 52, GOLD, "serif", "mm")
    else:
        text(draw, (640, 551), "Several small conditions can force a large number.",
             25, MUTED, anchor="mm")


def lattice(draw, step, p, _):
    cx, cy = 446, 410
    for i in range(-4, 5):
        for j in range(-3, 4):
            x, y = cx + 55*i + 17*j, cy - 48*j
            dot(draw, x, y, 3.5, MINT if (i+j)%3 == 0 else GRID)
    theta = p*math.tau/3
    dot(draw, cx, cy, 8, GOLD)
    arrow(draw, (cx, cy), (cx+121*math.cos(theta), cy-121*math.sin(theta)), GOLD)
    if step:
        draw.polygon([(cx, cy), (cx+110, cy), (cx+144, cy-96), (cx+34, cy-96)],
                     outline=MINT, width=3)
    text(draw, (775, 300), "Symmetry", 39, PAPER, "serif")
    text(draw, (775, 373), "Theta derivatives", 30, MINT)
    text(draw, (775, 430), "Arithmetic constraints", 26, MUTED)
    text(draw, (160, 601), "A schematic lattice; the analytic estimates are part of the proof.", 22, MUTED)


def volume(draw, step, p, _):
    o = (212, 558)
    u = (516, 542)
    v = (340+eased(p)*85 if step else 340, 285+eased(p)*131 if step else 285)
    w = (u[0]+v[0]-o[0], u[1]+v[1]-o[1])
    draw.polygon((o, u, w, v), fill="#1d475c", outline=MINT, width=3)
    arrow(draw, o, u, MINT)
    arrow(draw, o, v, GOLD)
    dx, dy = u[0]-o[0], u[1]-o[1]
    projection = ((v[0]-o[0])*dx + (v[1]-o[1])*dy) / (dx*dx + dy*dy)
    foot = o[0]+projection*dx, o[1]+projection*dy
    for dash in range(0, 10, 2):
        line(draw, [tuple(a+(b-a)*t/10 for a, b in zip(v, foot))
                    for t in (dash, dash+1)], PAPER, 2)
    text(draw, (u[0]+15, u[1]), "u", 37, MINT)
    text(draw, (v[0]+12, v[1]-42), "v", 37, GOLD)
    text(draw, (1006, 350), "det G  =  area²", 43, PAPER, "serif", "ma")
    text(draw, (1006, 425), "G records inner products", 25, MUTED, anchor="ma")
    text(draw, (1006, 491), "area = base × height", 25, MINT, anchor="ma")


def bridge(draw, step, p, scene):
    nodes = scene.get("nodes", ["Off-line zero", "Prime-sum\nobstruction", "Required upper\nbound"])
    width = 330
    for i, node in enumerate(nodes):
        x = 81 + width*i
        y = 360
        active = i <= step or p > (i+1)*.25
        color = (MINT if i == len(nodes)-1 else GOLD) if active else MUTED
        dot(draw, x+44, y+10, 12, color, 2)
        text(draw, (x, y+62), node, 33, color, "serif")
        if i < len(nodes)-1:
            arrow(draw, (x+70, y+10), (x+width+18, y+10), color, 3)
    text(draw, (82, 592), scene.get("footer", "Each arrow has a distinct argument behind it."),
         24, MUTED)


def slate(draw, step, p, scene):
    text(draw, (76, 258), scene.get("main", "The half line"), 91, PAPER, "serif")
    text(draw, (79, 404), scene.get("sub", "Inside the compact Riemann hypothesis proof"),
         30, MINT)
    span = eased(p)*665
    line(draw, [(79, 488), (79+span, 488)], GOLD, 3)


def equations(draw, step, p, scene):
    for index, row in enumerate(scene["rows"]):
        y = 279 + index * 106
        amount = eased(p * 3.4 - index * .75)
        if not amount:
            continue
        text(draw, (86, y), row[0], 33, (GOLD, MINT, PAPER)[index % 3], "serif")
        if amount > .35:
            text(draw, (87, y + 45), row[1], 22, MUTED)
        line(draw, [(87, y + 77), (87 + 1100 * amount, y + 77)], GRID)


def squeeze(draw, step, p, scene):
    """Show why subtracting the heights leaves a nonpositive term."""
    if step >= 2:
        equations(draw, step, 1, scene)
        return
    left, width = 120, 1038
    show = max(.05, eased(p * 2.8))
    for y, label, units in ((300, "Upper side: n copies of h", 8),
                            (454, "Lower side: D copies of h", 10)):
        text(draw, (left, y - 51), label, 27, PAPER)
        for i in range(units):
            x = left + i*104
            color = GOLD if i >= 8 else MINT
            reveal = eased(show * 1.6 - i * .08)
            if reveal > .03:
                # Keep the shape's corners valid even during a narrow reveal.
                span = max(3, round(88*reveal))
                draw.rounded_rectangle((x, y, x + span, y+49), radius=min(5, (span-2)//2),
                                       outline=color, width=2, fill="#153747" if i < 8 else "#422c2c")
                if reveal > .82:
                    text(draw, (x+44, y+24), "h", 22, color, "serif", "mm")
        if step:
            # Mark only matching copies. The surplus belongs to the lower side.
            line(draw, [(left, y+25), (left+815*min(1, p*1.4), y+25)], PAPER, 2)
    if step:
        x = left + width - 10
        text(draw, (x, 575), "(n − D)h  ≤  0", 42, GOLD, "serif", "ra")
        text(draw, (left, 604), "Only unmatched lower-side height survives.", 23, MUTED)
    else:
        text(draw, (left, 604), "Illustrative dimensions", 23, MUTED)


def growth(draw, step, p, scene):
    origin = 207, 561
    line(draw, [origin, (1100, 561)], MUTED)
    line(draw, [origin, (207, 245)], MUTED)
    samples = np.linspace(0, 1, 180)
    x = origin[0] + samples * 780
    if scene.get("one_sided"):
        upper = 130 / np.sqrt(1 + samples * 9)
        error = 67 * np.sin(samples * 33) * np.exp(-2.6 * samples) - 13
        curve(draw, list(zip(x, 401-upper)), eased(p*1.8), MINT)
        curve(draw, list(zip(x, 401-error)), eased(p*1.8), GOLD)
        line(draw, [(207, 401), (1100, 401)], GRID)
        text(draw, (1012, 344), "upper envelope", 21, MINT)
        text(draw, (1012, 416), "signed error", 21, GOLD)
        text(draw, (207, 604), "Illustration over increasing cutoff y", 22, MUTED)
    else:
        curve(draw, list(zip(x, origin[1] - samples*180)), eased(p*1.8), MINT)
        curve(draw, list(zip(x, origin[1] - samples**2*288)), eased(p*1.8), GOLD)
        text(draw, (1010, 270), "cost ∝ m²", 25, GOLD)
        text(draw, (1010, 375), "gain ∝ m", 25, MINT)
        text(draw, (207, 604), "Schematic • number of lifts m →", 22, MUTED)


SCENES = dict(zeta=zeta, primes=primes, oscillation=oscillation, sieve=sieve,
              divisibility=divisibility, lattice=lattice, volume=volume,
              bridge=bridge, slate=slate, equations=equations, growth=growth, squeeze=squeeze)


def frame(scene, step, progress, overall):
    picture = backdrop().copy()
    draw = ImageDraw.Draw(picture)
    heading(draw, scene["chapter"], scene.get("title", ""), scene.get("note", ""))
    SCENES[scene["kind"]](draw, scene.get("visual_step", step), progress, scene)
    line(draw, [(73, 671), (1207, 671)], GRID)
    line(draw, [(73, 671), (73+1134*overall, 671)], MINT, 2)
    return picture
