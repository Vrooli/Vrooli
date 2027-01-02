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


def spring_progress(value):
    """A damped, zero-velocity spring that settles near 1 with a small overshoot."""
    value = clamp(value)
    if value == 0 or value == 1:
        return value
    return 1 - math.exp(-5 * value) * (math.cos(6 * value) + (5 / 6) * math.sin(6 * value))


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
    panel_override: tuple | None = None

    @property
    def portrait(self):
        return self.height > self.width

    @property
    def panel(self):
        if self.panel_override is not None:
            return self.panel_override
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


def rule_board_scene(draw, layout, scene, time):
    """Editable two-rule board graphic for short explanatory beats."""
    progress = sample(scene["motion"], time)
    x0, y0, x1, y1 = layout.panel
    center_x = (x0 + x1) / 2
    gap = 28 if layout.portrait else 38
    tile = min((x1 - x0 - 3 * gap) / 2, (y1 - y0) * .34)
    top = y0 + (y1 - y0) * .22
    centers = [(center_x - tile/2 - gap/2, top + tile/2),
               (center_x + tile/2 + gap/2, top + tile/2)]
    labels = (scene.get("white_label", "WHITE"), scene.get("black_label", "BLACK"))
    directions = (scene.get("white_rule", "TURN RIGHT"), scene.get("black_rule", "TURN LEFT"))
    fills = ("#f8f1df", "#111923")
    ink = ("#101d2a", "#f8f1df")
    for index, ((cx, cy), label, direction) in enumerate(zip(centers, labels, directions)):
        half = tile/2
        draw.rounded_rectangle((cx-half, cy-half, cx+half, cy+half),
                               radius=max(8, int(tile*.045)), fill=fills[index], outline=GOLD if index == 0 else TEAL, width=4)
        draw.text((cx, cy-tile*.15), label, fill=ink[index], font=font(max(15,int(tile*.12)), "mono"), anchor="mm")
        draw.text((cx, cy+tile*.37), direction, fill=GOLD if index == 0 else TEAL,
                  font=font(max(13,int(tile*.075)), "bold"), anchor="mm")
        shaft_y = cy + tile*.09
        arrow_color = GOLD if index == 0 else TEAL
        advance = progress if index == 0 else (progress - .45) / .55
        amount = (spring_progress(advance) if scene.get("motion_curve") == "spring"
                  else clamp(advance))
        if amount > .015:
            reach = tile * .32 * amount
            head = tile * .10 * amount
            thick = max(5, int(tile*.035))
            direction_sign = 1 if index == 0 else -1
            tip = cx + direction_sign * reach
            base = tip - direction_sign * head
            draw.line((cx, shaft_y, tip, shaft_y), fill=arrow_color, width=thick)
            draw.line((base, shaft_y-tile*.12*amount, tip, shaft_y, base, shaft_y+tile*.12*amount),
                      fill=arrow_color, width=thick, joint="curve")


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


SCENES = {"orbit": orbit_scene, "radius": radius_scene, "rule-board": rule_board_scene, "lengths": lengths_scene,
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


def frame(project, layout, scene, time, total_progress, caption="", target_profile=None):
    profile_active = target_profile is not None
    chrome = (target_profile or {}).get("chrome", {})
    scene_layout = layout
    safe = (target_profile or {}).get("safe_rect")
    if safe:
        if isinstance(safe, dict):
            safe = [safe["left"], safe["top"], safe["right"], safe["bottom"]]
        scene_layout = Layout(layout.width, layout.height,
                              tuple(round(v * span) for v, span in zip(safe, (layout.width, layout.height,
                                                                            layout.width, layout.height))))
    image = backdrop(scene_layout).copy()
    draw = ImageDraw.Draw(image)
    left = 54
    top = 60 if layout.portrait else 54
    if not profile_active or chrome.get("metadata", True):
        draw.rectangle((left,top,left+25,top+5), fill=TEAL)
        draw.text((left+39,top+2), project["series"], font=font(19,"mono"), fill=TEAL, anchor="lm")
        draw.text((layout.width-55,top+2),project["id"],font=font(18,"mono"),fill=MUTED,anchor="rm")
    # Target profiles only tune the editable heading overlay.  Normalized
    # coordinates make the same recipe portable between the existing preview
    # sizes; profile validation and collision reporting live in text_profiles.
    text_config = (target_profile or {}).get("text", {}).get("heading", {})
    default_box = [.075, .084 if layout.portrait else .25,
                   .915 if layout.portrait else .42, .24 if layout.portrait else .40]
    box = text_config.get("box", default_box)
    heading_size = max(12, round(text_config.get(
        "size", .080 if layout.portrait else .074) * min(layout.width, layout.height)))
    heading_width = max(40, round((box[2] - box[0]) * layout.width))
    heading_x = round(box[0] * layout.width)
    heading_y = round(box[1] * layout.height)
    heading_face = text_config.get("font", "serif")
    heading = font(heading_size, heading_face)
    lines = wrap(scene["heading"], heading, heading_width)
    entrance = text_config.get("entrance", {})
    motion_curve = text_config.get("motion", entrance.get("curve", "none"))
    if motion_curve == "spring":
        duration = max(.05, float(entrance.get("duration", .24)))
        amount = spring_progress(clamp(time / duration))
        heading_y += round((1 - amount) * float(entrance.get("offset_px", 18)))
    heading_color = text_config.get("color", PAPER)
    for index, line in enumerate(lines):
        draw.text((heading_x, heading_y + index*(heading_size+4)), line,
                  font=heading, fill=heading_color, anchor="lt")
    SCENES[scene["kind"]](draw, scene_layout, scene, time)
    if caption:
        face, lines = caption_lines(caption, layout)
        center = (target_profile or {}).get("caption_center")
        x,y = (tuple(round(v*span) for v,span in zip(center,(layout.width,layout.height)))
               if center else layout.caption_center)
        line_height = 41 if layout.portrait else 35
        extent = max(face.getlength(line) for line in lines)/2 + 23
        height = (line_height*len(lines))/2+8
        draw.rounded_rectangle((x-extent,y-height,x+extent,y+height),
                               radius=14,fill="#0a1420",outline=LINE,width=1)
        for index,line in enumerate(lines):
            draw.text((x,y + (index-(len(lines)-1)/2)*line_height), line,
                      font=face,fill=PAPER,anchor="mm")
    if not profile_active or chrome.get("progress", True):
        y = layout.height - (91 if layout.portrait else 20)
        draw.line((left,y,layout.width-left,y),fill=LINE,width=2)
        draw.line((left,y,left+(layout.width-2*left)*total_progress,y),fill=TEAL,width=2)
    return image
