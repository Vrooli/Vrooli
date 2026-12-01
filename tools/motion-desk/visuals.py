"""Reusable 2D scene primitives and responsive camera compositions."""

from dataclasses import dataclass
from functools import lru_cache
import math

from PIL import Image, ImageDraw, ImageFont

INK = "#101d2a"
PANEL = "#172a37"
LINE = "#33505c"
PAPER = "#f8f1df"
MUTED = "#adc1c2"
GOLD = "#fac664"
TEAL = "#75e0c8"
TAU = math.tau


def clamp(value):
    return max(0, min(1, value))


def eased(value):
    value = clamp(value)
    return value * value * (3 - 2 * value)


def sample(keys, time):
    for (left, start), (right, stop) in zip(keys, keys[1:]):
        if time <= right:
            return start + (stop - start) * eased((time - left) / (right - left))
    return keys[-1][1]


def rolling_pose(lap, radius_ratio=1):
    """Clockwise screen coordinates. A mark starts upright at zero."""
    orbit = math.pi + TAU * lap
    spin = TAU * lap * (1 + radius_ratio)
    return orbit, spin


@lru_cache
def font(size, family="sans"):
    names = {"sans": "DejaVuSans.ttf", "bold": "DejaVuSans-Bold.ttf",
             "mono": "DejaVuSansMono.ttf", "serif": "DejaVuSerif-Bold.ttf"}
    return ImageFont.truetype(names[family], size)


@dataclass(frozen=True)
class Layout:
    width: int
    height: int

    @property
    def portrait(self):
        return self.height > self.width

    @property
    def panel(self):
        return (54, 301, 666, 981) if self.portrait else (514, 117, 1223, 620)

    @property
    def caption_center(self):
        return self.width // 2, 1088 if self.portrait else 657

    @property
    def coin_radius(self):
        return 83 if self.portrait else 70


def lerp_point(center, angle, radius):
    return center[0] + math.cos(angle) * radius, center[1] + math.sin(angle) * radius


def bbox(center, radius):
    x, y = center
    return x-radius, y-radius, x+radius, y+radius


def disk(draw, center, radius, rotating=None):
    if rotating is None:
        edge, fill, inset, detail = "#459b91", "#29575b", "#386d6c", "#4e8c86"
    else:
        edge, fill, inset, detail = "#ffe1a2", "#b57936", "#eab366", "#92562e"
    draw.ellipse(bbox((center[0]+2, center[1]+5), radius), fill="#0c1824")
    draw.ellipse(bbox(center, radius), fill=fill, outline=edge, width=2)
    draw.ellipse(bbox(center, radius*.87), fill=inset, outline=edge, width=2)
    for index in range(32):
        angle = TAU * index / 32 + (rotating or 0)
        draw.line((lerp_point(center, angle, radius*.91),
                   lerp_point(center, angle, radius*.97)), fill=edge, width=2)
    draw.ellipse(bbox(center, radius*.51), outline=detail, width=2)
    draw.ellipse(bbox(center, 4), fill=INK if rotating is not None else TEAL)
    if rotating is not None:
        angle = rotating - math.pi / 2
        tip = lerp_point(center, angle, radius*.73)
        draw.line((center, tip), fill=INK, width=5)
        draw.ellipse(bbox(tip, 10), fill=PAPER, outline=INK, width=3)


def panel_center(layout):
    x0, y0, x1, y1 = layout.panel
    return (x0+x1)/2, (y0+y1)/2 + (-26 if layout.portrait else -10)


def orbit_scene(draw, layout, scene, time):
    lap = sample(scene["motion"], time)
    angle, spin = rolling_pose(lap)
    center = panel_center(layout)
    radius = layout.coin_radius
    moving = lerp_point(center, angle, radius*2)
    for i in range(96):
        deg = i*360/96 + 180
        draw.arc(bbox(center, radius*2), deg, deg+1.65, fill=LINE, width=3)
    if lap:
        draw.arc(bbox(center, 2*radius), 180, 180+360*lap, fill=TEAL, width=3)
    draw.line((center, moving), fill=LINE, width=2)
    disk(draw, center, radius)
    disk(draw, moving, radius, spin)
    contact = lerp_point(center, angle, radius)
    draw.ellipse(bbox(contact, 4), fill=PAPER)
    if scene.get("counter"):
        turns = lap * 2
        x, y = center[0], layout.panel[3]-(43 if layout.portrait else 27)
        draw.rounded_rectangle((x-159,y-20,x+159,y+20), radius=20, fill=INK, outline=LINE)
        draw.text((x, y), f"{turns:0.2f}  TURNS   /   {lap:0.2f}  LAPS",
                  fill=GOLD, font=font(17, "mono"), anchor="mm")


def radius_scene(draw, layout, scene, time):
    lap = sample(scene["motion"], time)
    center = panel_center(layout)
    radius = layout.coin_radius
    angle, spin = rolling_pose(lap)
    contact = lerp_point(center, angle, radius)
    moving = lerp_point(center, angle, 2*radius)
    draw.ellipse(bbox(center, 2*radius), outline=TEAL, width=3)
    disk(draw, center, radius)
    disk(draw, moving, radius, spin)
    reveal = eased((time-.46)*4)
    if reveal:
        end = lerp_point(center, angle, radius*2*reveal)
        draw.line((center, end), fill=PAPER, width=4)
        for index, point in enumerate((center, contact, moving)):
            if reveal*2 >= index:
                draw.ellipse(bbox(point, 7), fill=TEAL if index < 2 else GOLD, outline=INK, width=2)
        for index, color in enumerate((TEAL, GOLD)):
            if reveal*2 >= index+1:
                point = lerp_point(center, angle, radius*(index+.5))
                point = lerp_point(point, angle+math.pi/2, 27)
                draw.text(point, "r", font=font(24, "serif"), fill=color, anchor="mm")
    x, y = center[0], layout.panel[3]-47
    draw.text((x,y), "r  +  r  =  2r", font=font(28, "mono"), fill=PAPER, anchor="mm")


def lengths_scene(draw, layout, scene, time):
    reveal = sample(scene["motion"], time)
    x0,y0,x1,y1 = layout.panel
    left = x0 + (70 if layout.portrait else 86)
    length = (x1-left-72)/2
    for row, (title, units, color) in enumerate((("ONE COIN RIM",1,TEAL),("CENTER'S FULL LAP",2,GOLD))):
        y = y0 + (200 if layout.portrait else 136) + row*(167 if layout.portrait else 137)
        draw.text((left,y-45), title, font=font(19,"mono"), fill=PAPER)
        draw.rounded_rectangle((left,y,left+length*units,y+23),radius=11,fill=INK,outline=LINE)
        progress = clamp(reveal*2-row*.52)
        filled = round(length*units*progress)
        if filled:
            draw.rounded_rectangle((left,y,left+filled,y+23),
                                   radius=min(11, max(0, (filled-2)//2)), fill=color)
        for i in range(units+1):
            x = left+i*length
            draw.line((x,y+27,x,y+36),fill=LINE,width=2)
        draw.text((left,y+55), f"{units} × 2πr", font=font(24,"mono"), fill=color)
    if reveal > .76:
        draw.text(((x0+x1)/2,y1-53), "TWICE THE DISTANCE",
                  font=font(24,"bold"), fill=PAPER, anchor="mm")


def queue_scene(draw, layout, scene, time):
    """A distinct data-story scene for a fixed service rate."""
    x0,y0,x1,y1 = layout.panel
    left, right = x0+63, x1-65
    y = (y0+y1)//2
    arrive = sample(scene["motion"], time)
    draw.line((left, y, right, y), fill=LINE, width=4)
    draw.rounded_rectangle((right-70,y-39,right+37,y+39), radius=12, outline=TEAL, width=3)
    draw.text((right-16, y), "GATE", fill=TEAL, font=font(16,"mono"), anchor="mm")
    for index in range(6):
        position = clamp(arrive*2-index*.16)
        x = left + (right-left-94-index*54) * position
        if position > 0:
            draw.ellipse(bbox((x,y),18), fill=GOLD, outline=PAPER, width=2)
    draw.text(((left+right)/2, y+91), "ARRIVALS OUTPACE SERVICE",
              font=font(20,"mono"), fill=PAPER, anchor="mm")


SCENES = {"orbit": orbit_scene, "radius": radius_scene, "lengths": lengths_scene,
          "queue": queue_scene}


def wrap(text, face, max_width):
    lines = []
    for paragraph in text.splitlines():
        line = ""
        for word in paragraph.split():
            candidate = f"{line} {word}".strip()
            if line and face.getlength(candidate) > max_width:
                lines.append(line)
                line = word
            else:
                line = candidate
        if line:
            lines.append(line)
    return lines


def caption_lines(text, layout):
    maximum = layout.width - 150
    default = 34 if layout.portrait else 31
    for size in range(default, 25, -1):
        face = font(size, "bold")
        lines = wrap(text, face, maximum)
        if len(lines) <= 2 and all(face.getlength(line) <= maximum for line in lines):
            return face, lines
    raise ValueError(f"Caption exceeds the safe area: {text}")


@lru_cache
def backdrop(layout):
    image = Image.new("RGB", (layout.width,layout.height), INK)
    draw = ImageDraw.Draw(image)
    for y in range(layout.height):
        t = y/layout.height
        draw.line((0,y,layout.width,y), fill=(int(13+8*t),int(24+14*t),int(35+15*t)))
    for y in range(113,layout.height,36):
        for x in range(31,layout.width,36):
            draw.point((x,y), fill=LINE)
    x0,y0,x1,y1 = layout.panel
    draw.rounded_rectangle(layout.panel, radius=19, fill=PANEL, outline=LINE, width=2)
    for y in range(y0+24,y1-18,26):
        for x in range(x0+23,x1-18,26):
            draw.point((x,y), fill=LINE)
    return image


def frame(project, layout, scene, time, total_progress, caption=""):
    image = backdrop(layout).copy()
    draw = ImageDraw.Draw(image)
    left = 54
    top = 60 if layout.portrait else 54
    draw.rectangle((left,top,left+25,top+5), fill=TEAL)
    draw.text((left+39,top+2), project["series"], font=font(19,"mono"), fill=TEAL, anchor="lm")
    draw.text((layout.width-55,top+2),project["id"],font=font(18,"mono"),fill=MUTED,anchor="rm")
    heading_size = 58 if layout.portrait else 53
    heading_width = layout.width-108 if layout.portrait else 440
    heading = font(heading_size, "serif")
    lines = wrap(scene["heading"], heading, heading_width)
    for index, line in enumerate(lines):
        y = (108 if layout.portrait else 185) + index*(heading_size+4)
        draw.text((left,y),line,font=heading,fill=PAPER,anchor="lt")
    SCENES[scene["kind"]](draw, layout, scene, time)
    if caption:
        face, lines = caption_lines(caption, layout)
        x,y = layout.caption_center
        line_height = 41 if layout.portrait else 35
        extent = max(face.getlength(line) for line in lines)/2 + 23
        height = (line_height*len(lines))/2+8
        draw.rounded_rectangle((x-extent,y-height,x+extent,y+height),
                               radius=14,fill="#0a1420",outline=LINE,width=1)
        for index,line in enumerate(lines):
            draw.text((x,y + (index-(len(lines)-1)/2)*line_height), line,
                      font=face,fill=PAPER,anchor="mm")
    y = layout.height - (91 if layout.portrait else 20)
    draw.line((left,y,layout.width-left,y),fill=LINE,width=2)
    draw.line((left,y,left+(layout.width-2*left)*total_progress,y),fill=TEAL,width=2)
    return image
