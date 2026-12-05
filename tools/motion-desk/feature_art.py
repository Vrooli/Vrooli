"""Original kinetic visual language for a source-linked mathematics film."""

from functools import lru_cache
import math

from PIL import Image, ImageDraw, ImageFont
import numpy as np

from proof_visuals import backdrop
from spatial import orbit
from visuals import eased

PAPER="#f2eee6"
TEAL="#61e8d6"
GOLD="#ffbd76"
HOT="#ff7669"
MUTED="#a0abc3"
PANEL="#223655"


@lru_cache
def face(size, style="regular"):
    return ImageFont.truetype({"regular":"DejaVuSans.ttf","light":"DejaVuSans-ExtraLight.ttf",
                             "serif":"DejaVuSerif.ttf","mono":"DejaVuSansMono.ttf"}[style], size)


def words(draw, spot, value, size, color=PAPER, style="regular", anchor="la"):
    draw.text(spot, value, font=face(size,style), fill=color, anchor=anchor)


def trace(draw, points, color, width=2):
    draw.line(points, fill=color, width=width, joint="curve")


def node(draw, spot, radius, color, border=None):
    x,y=spot
    draw.ellipse((x-radius,y-radius,x+radius,y+radius),fill=color,outline=border,width=2)


def note(draw, scene):
    if scene.get("note"):
        words(draw,(73,638),scene["note"],18,MUTED,"mono")


def critical(image, scene, p, tick):
    if scene.get("suspect"):
        return pole_plane(image, scene, p)
    stage=orbit(image,-1.83+.28*p,distance=8.9,height=3.9-.8*p,aim=(0,0,1.02),focal=1040)
    for x in range(-4,5):
        stage.line([(x,-3,0),(x,3,0)],PANEL)
    for y in range(-3,4):
        stage.line([(-4,y,0),(4,y,0)],PANEL)
    for k in range(8):
        height=.25+.43*k
        stage.line([(-3.4,0,height),(3.4,0,height)],"#33435e")
    stage.line([(0,0,0),(0,0,3.62)],TEAL,4)
    stage.line([(-3.5,0,0),(3.5,0,0)],MUTED,3)
    for index, h in enumerate((1.22,1.77,2.09,2.52,2.72,3.1,3.35)):
        if p > .11+index*.062 or scene.get("already"):
            stage.marker((0,0,h),GOLD,6)
    for x,label in ((-3.4,"0"),(0,"1/2"),(3.4,"1")):
        xy,_=stage.projected([(x,0,-.18)])
        if xy:
            words(stage.draw,xy[0],label,19,TEAL if x==0 else MUTED,"mono","ma")
    words(stage.draw,(74,279),"ζ(s) = 0",67,PAPER,"serif")
    words(stage.draw,(78,380),scene.get("tag","THE NONTRIVIAL ZEROS"),15,MUTED,"mono")


def pole_plane(image, scene, p):
    d=ImageDraw.Draw(image)
    axis=540
    line_x,beta,point=560,708,(840,328)
    trace(d,[(388,axis),(1140,axis)],MUTED)
    trace(d,[(line_x,axis),(line_x,210)],TEAL,3)
    for y in (249,312,376,446):
        trace(d,[(388,y),(1100,y)],PANEL)
        node(d,(line_x,y),5,GOLD)
    words(d,(1140,axis+15),"Re s",20,MUTED,"mono","ra")
    words(d,(388,209),"Im s",20,MUTED,"mono")
    words(d,(line_x,axis+17),"1/2",21,TEAL,"mono","ma")
    words(d,(70,221),"ζ(s) = 0",65,PAPER,"serif")
    if p > .32 or scene.get("remove"):
        d.rectangle((beta,239,1020,axis),outline="#557588",width=2)
        words(d,(beta,axis+17),"β",23,MUTED,"mono","ma")
        words(d,(beta,198),"No auxiliary zeros in the box",20,TEAL)
    node(d,point,9,HOT)
    if scene.get("remove") and p>.65:
        trace(d,[(point[0]-14,point[1]-14),(point[0]+14,point[1]+14)],PAPER,3)
        trace(d,[(point[0]-14,point[1]+14),(point[0]+14,point[1]-14)],PAPER,3)
        words(d,(720,610),"Convergence excludes the uncanceled pole.",25,PAPER)
    elif scene.get("remove"):
        words(d,(70,400),"A nonnegative transform",22,TEAL)
        words(d,(70,436),"cannot diverge to −∞",22,TEAL)
        words(d,(70,472),"at its real boundary.",22,TEAL)
        words(d,(point[0]+23,point[1]-14),"hypothetical",21,HOT,"mono")
    else:
        words(d,(point[0]+23,point[1]-14),"hypothetical",21,HOT,"mono")


def signal(image, scene, p, tick):
    draw=ImageDraw.Draw(image)
    for offset in range(-4,5):
        y=402+offset*44
        trace(draw,[(120,y),(1160,y)],PANEL)
    for offset in range(12):
        x=120+offset*94
        trace(draw,[(x,228),(x,578)],PANEL)
    x=np.linspace(0,1,450)
    y=np.cos(7.75*math.pi*x - p*2)*np.exp(1.52*x)
    amplitude=36
    if scene.get("envelope"):
        y=np.cos(7.75*math.pi*x - p*2)*np.exp(-1.45*x)
    trace(draw,[(120+t*1040,402-v*amplitude) for t,v in zip(x,y)],GOLD,4)
    if scene.get("envelope"):
        upper=1.20*np.exp(-1.45*x)
        draw.polygon([(120+t*1040,402-u*amplitude) for t,u in zip(x,upper)]
                     +[(120+t*1040,402-v*amplitude) for t,v in zip(x[::-1],y[::-1])],
                     fill="#174040")
        trace(draw,[(120+t*1040,402-u*amplitude) for t,u in zip(x,upper)],TEAL,3)
        trace(draw,[(120+t*1040,402-v*amplitude) for t,v in zip(x,y)],GOLD,4)
        words(draw,(145,169),"upper envelope − remainder ≥ 0",27,TEAL)
        words(draw,(98,392),"0",18,MUTED,"mono")
        trace(draw,[(120,402),(1160,402)],MUTED,1)
    words(draw,(120,589),"log x",19,TEAL,"mono")
    words(draw,(1160,589),"SINGLE-MODE ILLUSTRATION",17,MUTED,"mono","ra")
    node(draw,(120+1040*p,402-float(y[min(449,round(p*449))])*amplitude),6,PAPER)


def gram(image, scene, p, tick):
    stage=orbit(image,-1.30,distance=8.9,height=5.7,aim=(.55,.40,.20),focal=1000)
    for i in range(-3,5):
        stage.line([(-3,i,0),(4,i,0)],PANEL)
        stage.line([(i,-3,0),(i,4,0)],PANEL)
    theta=((.04 if scene.get("close") else .10)+(.40 if not scene.get("close") else .08)*(1-eased(p)))*math.pi
    o=np.array((-1.5,-1.4,.035))
    a=np.array((3.6,0,0))
    b=np.array((2.7*math.cos(theta),2.7*math.sin(theta),0))
    right=np.array((0,2.7,0))
    stage.line([o,o+a,o+a+right,o+right,o],"#526580",2)
    stage.poly([o,o+a,o+a+b,o+b], "#1e655f", TEAL)
    stage.paint()
    stage.line([o,o+a],TEAL,6)
    stage.line([o,o+b],GOLD,6)
    stage.line([o+b,o+np.array((b[0],0,0))],PAPER,3)
    stage.marker(o+a,TEAL,6)
    stage.marker(o+b,GOLD,6)
    words(stage.draw,(74,239),"area²" if p < .52 else "det G",65,PAPER,"serif")
    words(stage.draw,(78,325),"SQUARED AREA",16,MUTED,"mono")
    words(stage.draw,(76,394),f"{(3.6*2.7*math.sin(theta))**2:05.1f}",52,GOLD,"mono")
    words(stage.draw,(77,476),"Lengths fixed. Angle changes.",21,TEAL)


def cancellation(image, scene, p, tick):
    stage=orbit(image,-1.48+.20*p,distance=11.3,height=5.5,aim=(.2,0,.35),focal=970)
    erased=min(8,max(0,(p-.22)*18))
    for row,y,n in ((0,-1.25,8),(1,1.04,10)):
        for i in range(n):
            if i+1 <= erased:
                continue
            progress=max(0,min(1,erased-i))
            color=(112,220,209) if i<8 else (255,174,100)
            stage.cube((-4+i*.84,y,progress*2),(.62,.85,.42),color)
    stage.paint()
    words(stage.draw,(76,239),"n copies",27,TEAL)
    words(stage.draw,(76,427),"D copies",27,TEAL)
    if p>.58:
        words(stage.draw,(740,541),"(n − D)h ≤ 0",54,GOLD,"serif")
    if p>.77:
        words(stage.draw,(72,602),"n · m · rem ≤ (n − D)h + (3D + n)E + 2δ",29,PAPER,"serif")
        words(stage.draw,(75,648),"RUBINSTEIN (9.15)  •  n ≤ D  AND  h ≥ 0",16,MUTED,"mono")


def scaling(image, scene, p, tick):
    d=ImageDraw.Draw(image)
    x0,y0=157,575
    trace(d,[(x0,231),(x0,y0),(1098,y0)],MUTED)
    xs=np.linspace(0,1,250)
    for k in range(4):
        trace(d,[(x0,285+k*66),(1096,285+k*66)],PANEL)
    n=max(2,round((.25+.75*p)*len(xs)))
    trace(d,[(x0+882*t,y0-182*t) for t in xs[:n]],TEAL,5)
    trace(d,[(x0+882*t,y0-301*t*t) for t in xs[:n]],GOLD,5)
    t=xs[n-1]
    node(d,(x0+882*t,y0-301*t*t),7,PAPER)
    words(d,(1047,271),"cost ∝ m²",26,GOLD)
    words(d,(1047,395),"gain ∝ m",26,TEAL)
    words(d,(159,602),"LIFTS →",17,MUTED,"mono")


def relation(image, scene, p, tick):
    d=ImageDraw.Draw(image)
    nodes=scene.get("nodes",["A","B","C"])
    for i,label in enumerate(nodes):
        x=230+i*400
        q=eased(p*2.5-i*.44)
        if q<=0:
            continue
        node(d,(x,350),max(5,q*58),"#163747",TEAL if i<2 else GOLD)
        words(d,(x,350),str(i+1),28,TEAL,"mono","mm")
        words(d,(x,454),label,34,PAPER,"serif","ma")
        if i < len(nodes)-1:
            trace(d,[(x+76,350),(x+77+248*q,350)],"#4b9d9e",3)


def title(image, scene, p, tick):
    stage=orbit(image,-1.4+.75*p,distance=10,height=4.5)
    for k in range(18):
        ang=k*math.tau/18
        r=1.7+.7*math.sin(ang*3+p)
        stage.cube((r*math.cos(ang)+1.6,r*math.sin(ang),-.4),(.12,.12,.8+.7*math.cos(ang+p)),
                   (81,178,187) if k%3 else (255,174,100))
    stage.paint()
    words(stage.draw,(72,238),scene.get("big","THE HALF LINE"),58,PAPER,"serif")
    words(stage.draw,(77,343),scene.get("small","A proof about primes that measures volume"),27,TEAL)


@lru_cache(maxsize=8)
def plate(path):
    with Image.open(path) as art:
        return art.convert("RGB")


def sealed(image, scene, p, tick):
    if scene.get("plate"):
        source = plate(scene["plate"])
        reduction = .036*eased(p)
        x,y = source.width*reduction/2,source.height*reduction/2
        image.paste(source.resize(image.size, Image.Resampling.BILINEAR,
                                  box=(x,y,source.width-x,source.height-y)))
        draw = ImageDraw.Draw(image)
    else:
        s=orbit(image,-1.2+.5*p,distance=7,height=3.38,aim=(0,0,.55),focal=900)
        for i in range(-4,5):
            s.line([(-4,i,0),(4,i,0)],PANEL)
            s.line([(i,-4,0),(i,4,0)],PANEL)
        s.cube((-.95,-.8,0),(2.25,1.58,1.05),(67,123,140))
        s.cube((-1.03,-.88,1.05),(2.41,1.74,.14),(112,192,191))
        s.cube((-.03,-.92,.76),(.37,.12,.28),(248,177,101))
        s.paint()
        draw = s.draw
    if scene.get("closing"):
        words(draw,(82,110),"Leave the box shut.",51,PAPER,"serif")
        return
    words(draw,(70,125),"A positive whole number",41,PAPER,"serif")
    words(draw,(75,202),"LESS THAN 20,000",20,TEAL,"mono")
    for i, factor in enumerate(("32","27","25")):
        if p>.18+i*.15 or scene.get("reveal"):
            words(draw,(86+i*92,530),factor,37,GOLD,"mono")
    if scene.get("reveal") and p>.41:
        words(draw,(69,605),"32 × 27 × 25  =  21,600",38,GOLD,"serif")
        words(draw,(75,255),"n < 20,000   and   n ≥ 21,600",33,PAPER)
    elif p>.55:
        words(draw,(69,605),"What must divide it?",32,PAPER,"serif")


def ruler(image, scene, p, tick):
    d=ImageDraw.Draw(image)
    phase=scene["stage"]
    start, end, y=145,1158,371
    shift=170*eased((p-.18)*2.6) if phase=="translate" else 0
    origin=720-shift
    trace(d,[(start,y),(end,y)],"#67819c",3)
    for k in range(-5,6):
        x=origin+k*82
        trace(d,[(x,y-14 if k else y-24),(x,y+16)],MUTED if k else PAPER,2)
    baseline="0" if phase=="translate" and p>.55 else "shared baseline"
    words(d,(origin,y+56),baseline,24,PAPER,"mono","ma")
    excess=eased((p-.62)*2.7) if phase=="translate" else eased(p)
    ceiling=max(origin-118,origin+125-264*excess)
    floor=origin-118
    if phase in ("floor","translate","limit"):
        trace(d,[(floor,y-18),(floor,y+89)],TEAL,5)
        words(d,(floor,y+111),"floor",25,TEAL,"mono","ma")
    if phase in ("ceiling","translate","limit"):
        trace(d,[(ceiling,y-106),(ceiling,y+18)],GOLD,5)
        words(d,(ceiling,y-138),"ceiling",25,GOLD,"mono","ma")
    labels={"ceiling":"A bigger excess lowers the ceiling.",
            "floor":"Arithmetic provides a floor.",
            "translate":"Translation changes both readings by the same amount.",
            "limit":"A one-sided bound on the smoothed prime remainder."}
    words(d,(78,107),labels[phase],39,PAPER,"serif")
    if phase=="translate":
        words(d,(80,574),"IDEALIZED EQUAL-DIMENSION COMPARISON",17,MUTED,"mono")
        if ceiling == floor:
            words(d,(80,610),"Maximum allowed excess",25,GOLD)
    if phase=="limit":
        words(d,(80,546),"R_d(y) ≤ y^(−1/2 + ε)",38,GOLD,"serif")
        words(d,(82,606),"For large y, at fixed admissible d and ε > 0.",22,MUTED)


def relay(image, scene, p, tick):
    s=orbit(image,-1.33+.35*p,distance=10,height=5,aim=(0,0,.5))
    for x in range(-5,6):
        s.line([(x,-2,0),(x,2,0)],PANEL)
    s.line([(-5,0,0),(5,0,0)],TEAL,3)
    for i in range(7):
        x=-4+i*1.3
        active=eased(p*2-i*.16)
        for j in (-1,1):
            s.cube((x,j*.95,0),(.10,.15,.24+active*1.7),(84,223,210))
        if active:
            s.cube((x-.04,-.95,1.82*active),( .17,2.05,.18),(249,184,104))
    s.paint()
    words(s.draw,(78,112),"One more lift. One more copy of the gain.",42,PAPER,"serif")


ART=dict(critical=critical,signal=signal,gram=gram,cancellation=cancellation,
         scaling=scaling,relation=relation,title=title,sealed=sealed,ruler=ruler,relay=relay)


def frame(scene, step, progress, overall):
    picture=backdrop().copy()
    ART[scene["kind"]](picture,scene,progress,overall)
    d=ImageDraw.Draw(picture)
    if scene.get("title"):
        words(d,(74,64),scene["title"],44,PAPER,"serif")
    if scene["kind"] not in ("signal","scaling","cancellation"):
        note(d,scene)
    return picture
