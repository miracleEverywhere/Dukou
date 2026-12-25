"""Draw the sunset-dock application icon (1024 x 1024, RGBA).

The picture is assembled entirely from vector-like shapes and gradients with
Pillow, so there are no external assets to keep in sync:

* a warm coral-to-apricot sunset sky with two soft, cream-coloured clouds;
* a pale-gold sun behind a blue -> violet -> rose mountain range;
* bright water with a warm afterglow and a scalloped, ribbon-like reflection;
* a wooden dock in shadow, with two rounded mooring posts, a thick deck and
  two front legs whose soft reflections fade into the blue water.

The artwork is drawn at twice its final resolution and reduced with Lanczos.
Only the rounded square is opaque; everything outside it is transparent, as
in the original brand icon, so it sits cleanly on light and dark taskbars.

Run from the project root:
    python scripts/make_icon.py

The generated icon replaces ``resources/icon.png``.  An optional output path
can be passed to ``main`` for previewing without touching the resource.
"""
from __future__ import annotations

from pathlib import Path
from typing import Callable, Iterable, Sequence

from PIL import Image, ImageChops, ImageDraw

SIZE = 1024
SS = 2  # supersampling factor
W = SIZE * SS

RGB = tuple[int, int, int]
Point = tuple[float, float]
Stop = tuple[float, RGB]


# --------------------------------------------------------------------------
# Small drawing helpers
# --------------------------------------------------------------------------
def _mix(a: RGB, b: RGB, t: float) -> RGB:
    return tuple(round(a[i] + (b[i] - a[i]) * t) for i in range(3))  # type: ignore[return-value]


def _ramp(stops: Sequence[Stop], pos: float) -> RGB:
    """Piecewise-linear colour ramp; positions are in logical pixels."""
    if pos <= stops[0][0]:
        return stops[0][1]
    if pos >= stops[-1][0]:
        return stops[-1][1]
    for (p0, c0), (p1, c1) in zip(stops, stops[1:]):
        if p0 <= pos <= p1:
            return _mix(c0, c1, (pos - p0) / (p1 - p0))
    raise ValueError(f"no colour stop for {pos}")


def vgrad(stops: Sequence[Stop]) -> Image.Image:
    """Full-canvas vertical RGB gradient."""
    strip = Image.new("RGB", (1, W))
    strip.putdata([_ramp(stops, y / SS) for y in range(W)])
    return strip.resize((W, W), Image.Resampling.NEAREST)


def hgrad(stops: Sequence[Stop]) -> Image.Image:
    """Full-canvas horizontal RGB gradient."""
    strip = Image.new("RGB", (W, 1))
    strip.putdata([_ramp(stops, x / SS) for x in range(W)])
    return strip.resize((W, W), Image.Resampling.NEAREST)


def _scaled(points: Iterable[Point]) -> list[tuple[int, int]]:
    return [(round(x * SS), round(y * SS)) for x, y in points]


def poly_mask(points: Iterable[Point]) -> Image.Image:
    mask = Image.new("L", (W, W), 0)
    ImageDraw.Draw(mask).polygon(_scaled(points), fill=255)
    return mask


def rounded_mask(
    box: tuple[float, float, float, float], radius: float
) -> Image.Image:
    """Rounded rectangle mask; box is (left, top, right, bottom) inclusive."""
    mask = Image.new("L", (W, W), 0)
    x0, y0, x1, y1 = (round(v * SS) for v in box)
    ImageDraw.Draw(mask).rounded_rectangle(
        (x0, y0, x1, y1), radius=round(radius * SS), fill=255
    )
    return mask


def catmull_rom(points: Sequence[Point], steps: int = 8) -> list[Point]:
    """Smooth an open polyline with a uniform Catmull-Rom spline."""
    out: list[Point] = []
    n = len(points)
    for i in range(n - 1):
        p0 = points[max(i - 1, 0)]
        p1 = points[i]
        p2 = points[i + 1]
        p3 = points[min(i + 2, n - 1)]
        for j in range(steps):
            t = j / steps
            t2 = t * t
            t3 = t2 * t
            x = 0.5 * (
                2 * p1[0]
                + (-p0[0] + p2[0]) * t
                + (2 * p0[0] - 5 * p1[0] + 4 * p2[0] - p3[0]) * t2
                + (-p0[0] + 3 * p1[0] - 3 * p2[0] + p3[0]) * t3
            )
            y = 0.5 * (
                2 * p1[1]
                + (-p0[1] + p2[1]) * t
                + (2 * p0[1] - 5 * p1[1] + 4 * p2[1] - p3[1]) * t2
                + (-p0[1] + 3 * p1[1] - 3 * p2[1] + p3[1]) * t3
            )
            out.append((x, y))
    out.append(points[-1])
    return out


def tint_mask(canvas: Image.Image, mask: Image.Image, colour: RGB, opacity: float) -> None:
    """Paste a flat colour through a mask at the requested opacity."""
    if opacity < 1.0:
        mask = mask.point([round(v * opacity) for v in range(256)])
    canvas.paste(Image.new("RGB", (W, W), colour), (0, 0), mask)


# --------------------------------------------------------------------------
# Palette / gradients
# --------------------------------------------------------------------------
SKY: list[Stop] = [
    (100, (254, 151, 118)),
    (125, (254, 153, 119)),
    (160, (254, 159, 122)),
    (200, (253, 164, 124)),
    (240, (253, 168, 126)),
    (280, (253, 174, 127)),
    (320, (254, 179, 129)),
    (360, (254, 182, 130)),
    (400, (253, 186, 132)),
    (440, (253, 190, 134)),
    (480, (254, 193, 135)),
    (560, (254, 194, 136)),
    (600, (254, 195, 136)),
]

SUN: list[Stop] = [
    (425, (254, 233, 192)),
    (440, (254, 232, 190)),
    (470, (254, 231, 187)),
    (500, (254, 229, 182)),
    (530, (254, 227, 177)),
    (570, (254, 227, 175)),
    (600, (254, 226, 173)),
]

# A cool, periwinkle-blue lake that becomes a deeper blue at the bottom.
WATER: list[Stop] = [
    (596, (154, 165, 210)),
    (620, (148, 162, 209)),
    (650, (142, 162, 210)),
    (680, (140, 161, 211)),
    (700, (139, 160, 211)),
    (740, (136, 160, 212)),
    (760, (132, 158, 213)),
    (780, (125, 156, 214)),
    (800, (118, 152, 212)),
    (820, (110, 148, 211)),
    (840, (102, 143, 209)),
    (860, (95, 138, 207)),
    (880, (89, 134, 205)),
    (900, (84, 131, 203)),
    (922, (78, 127, 202)),
]

# Warm afterglow lying on the surface of the lake.
AFTERGLOW: list[Stop] = [
    (595, (254, 206, 172)),
    (605, (254, 205, 171)),
    (615, (254, 200, 169)),
    (625, (254, 197, 168)),
    (640, (254, 194, 171)),
    (660, (254, 191, 171)),
    (680, (254, 191, 172)),
    (700, (255, 191, 173)),
    (720, (255, 189, 175)),
    (740, (254, 188, 174)),
    (760, (253, 186, 170)),
    (780, (253, 182, 168)),
    (800, (253, 181, 168)),
    (820, (252, 182, 178)),
    (840, (250, 185, 187)),
    (860, (249, 187, 191)),
    (880, (248, 186, 193)),
    (922, (247, 190, 198)),
]

# The afterglow is wider than a plain radial gradient: near the horizon it
# washes almost the entire lake in warm colour, and around y=700 it forms a
# soft shoulder to the left of the golden ribbon.  This is a small, hand-tuned
# opacity map (rows = logical y, columns = logical x) painted over WATER with
# AFTERGLOW's colour.  Cells that lie beneath the opaque ribbon or dock are
# filled smoothly to keep the interpolated field continuous.
AFTERGLOW_X = [
    100, 140, 180, 220, 260, 300, 340, 380, 420, 460, 500, 540,
    580, 620, 660, 700, 740, 780, 820, 860, 900, 929,
]
AFTERGLOW_ALPHA: list[tuple[int, list[float]]] = [
    (598, [.005,.035,.07,.14,.22,.31,.40,.50,.61,.71,.90,.96,.98,.995,1,1,1,1,.99,.97,.90,.80]),
    (604, [.005,.035,.07,.14,.23,.29,.39,.48,.58,.71,.83,.94,.99,1,1,1,1,1,.99,.96,.84,.77]),
    (610, [.005,.035,.07,.14,.23,.32,.40,.49,.59,.71,.84,.90,.94,.97,1,1,1,.99,.94,.87,.824,.75]),
    (616, [.005,.035,.07,.15,.23,.32,.38,.50,.57,.70,.85,.90,.93,.95,.985,1,.99,.97,.92,.87,.82,.74]),
    (620, [.005,.035,.07,.14,.23,.31,.40,.49,.58,.72,.84,.89,.925,.96,.985,1,.99,.95,.92,.86,.81,.70]),
    (630, [.005,.035,.07,.15,.22,.31,.39,.46,.53,.58,.67,.70,.77,.91,1,1,1,1,.90,.76,.66,.56]),
    (640, [.005,.035,.07,.14,.23,.30,.36,.44,.50,.56,.65,.69,.77,.85,.94,.995,.97,.88,.82,.70,.64,.55]),
    (650, [.005,.035,.07,.14,.22,.31,.38,.44,.49,.55,.62,.69,.773,.88,.95,1,.97,.87,.79,.69,.575,.52]),
    (660, [.005,.035,.07,.14,.23,.29,.36,.42,.48,.55,.60,.665,.74,.78,.85,.96,.95,.835,.755,.64,.55,.49]),
    (670, [.005,.035,.07,.14,.21,.28,.35,.40,.46,.53,.58,.635,.70,.77,.90,.96,.88,.80,.705,.61,.525,.48]),
    (680, [.005,.035,.07,.14,.23,.27,.33,.39,.45,.49,.57,.62,.675,.75,.82,.94,.82,.77,.67,.56,.48,.44]),
    (690, [.005,.035,.07,.14,.23,.26,.32,.36,.43,.49,.55,.62,.87,.98,1,.95,.80,.75,.63,.51,.44,.41]),
    (700, [.005,.035,.07,.14,.21,.25,.30,.37,.61,.69,.75,.805,.885,.96,1,.94,.77,.65,.56,.48,.43,.37]),
    (710, [.005,.035,.07,.13,.19,.24,.30,.34,.40,.47,.56,.68,.85,.96,1,.82,.71,.615,.518,.45,.385,.325]),
    (720, [.005,.035,.07,.12,.18,.23,.28,.33,.38,.44,.50,.56,.60,.64,.67,.67,.64,.56,.47,.40,.34,.29]),
    (730, [.005,.03,.065,.11,.16,.21,.25,.29,.34,.39,.44,.48,.50,.50,.50,.49,.48,.47,.425,.36,.30,.27]),
    (740, [.005,.03,.06,.10,.15,.19,.23,.27,.31,.35,.39,.42,.44,.45,.46,.46,.45,.43,.39,.32,.26,.235]),
    (750, [.005,.03,.06,.10,.14,.18,.22,.25,.29,.32,.36,.39,.41,.42,.42,.42,.41,.39,.355,.29,.25,.22]),
    (760, [.005,.03,.06,.10,.14,.17,.20,.23,.26,.29,.32,.34,.36,.37,.37,.36,.34,.32,.285,.25,.22,.205]),
    (770, [.005,.03,.06,.095,.13,.16,.19,.22,.25,.28,.30,.33,.345,.35,.355,.35,.335,.315,.292,.255,.218,.205]),
    (780, [.005,.03,.06,.09,.13,.16,.19,.22,.245,.27,.29,.31,.33,.345,.35,.325,.305,.295,.265,.22,.19,.18]),
    (790, [.005,.03,.06,.09,.13,.16,.19,.21,.24,.26,.285,.30,.32,.335,.34,.32,.29,.275,.25,.215,.175,.16]),
    (800, [.005,.03,.06,.09,.12,.15,.185,.21,.235,.255,.275,.29,.30,.31,.305,.285,.263,.25,.23,.18,.14,.13]),
    (810, [.005,.03,.06,.085,.115,.145,.175,.195,.21,.22,.23,.235,.235,.235,.22,.22,.22,.20,.155,.11,.10,.09]),
    (820, [.005,.03,.06,.08,.105,.13,.16,.18,.195,.205,.21,.205,.19,.18,.185,.19,.17,.15,.115,.09,.08,.075]),
    (830, [.005,.03,.06,.08,.105,.13,.155,.18,.195,.205,.205,.20,.19,.19,.185,.18,.16,.14,.12,.09,.08,.075]),
    (840, [.005,.03,.06,.08,.10,.13,.155,.175,.19,.20,.205,.20,.195,.19,.205,.20,.17,.14,.12,.10,.08,.075]),
    (850, [.005,.03,.06,.08,.10,.12,.14,.155,.17,.18,.19,.18,.16,.14,.13,.16,.16,.14,.12,.10,.08,.075]),
    (860, [.005,.03,.06,.08,.10,.12,.135,.145,.15,.15,.155,.15,.14,.125,.13,.14,.13,.13,.11,.10,.085,.075]),
    (880, [.005,.03,.055,.075,.09,.105,.115,.12,.12,.12,.12,.115,.12,.12,.12,.12,.11,.10,.085,.085,.085,.08]),
    (900, [.005,.03,.05,.065,.075,.085,.09,.09,.085,.085,.085,.085,.085,.08,.08,.08,.08,.077,.07,.065,.06,.055]),
    (915, [.005,.03,.05,.06,.07,.075,.08,.08,.078,.077,.077,.078,.078,.078,.078,.078,.075,.07,.065,.06,.055,.05]),
    (922, [.005,.03,.05,.06,.065,.07,.07,.07,.07,.07,.07,.07,.07,.07,.07,.07,.068,.065,.06,.055,.05,.045]),
]

# Sun ribbon floating on the water.
RIBBON: list[Stop] = [
    (596, (254, 229, 183)),
    (612, (254, 228, 184)),
    (630, (254, 226, 182)),
    (650, (254, 224, 178)),
    (670, (254, 222, 174)),
    (690, (253, 218, 172)),
    (710, (253, 214, 171)),
    (730, (251, 208, 171)),
    (745, (249, 203, 172)),
    (760, (245, 199, 175)),
    (769, (241, 197, 177)),
]


def _ribbon_outline() -> list[Point]:
    """Golden light path: broad at the horizon, then scalloped side to side."""
    # (y, x) along the left and right edges, read as a smooth cartoon ribbon.
    left = [
        (596.5, 592), (598, 581), (600, 574), (602, 567), (604, 566),
        (605, 568), (606, 574), (607, 590), (608, 602), (609, 620),
        (610, 638), (612, 660), (614, 673), (616, 668),
        (618, 656), (620, 644), (622, 631), (624, 619), (626, 612),
        (628, 612), (630, 623), (632, 639), (634, 659), (636, 673),
        (638, 685), (640, 682), (642, 662), (644, 637), (646, 625),
        (648, 618), (650, 622), (652, 639), (654, 656), (656, 669),
        (658, 676), (660, 669), (662, 657), (664, 647), (666, 638),
        (668, 637), (670, 640), (672, 649), (674, 656), (676, 665),
        (678, 671), (680, 674), (682, 672), (684, 665), (686, 649),
        (688, 618), (690, 606), (692, 604), (694, 607), (696, 612),
        (698, 618), (700, 620), (702, 623), (704, 622), (706, 619),
        (708, 614), (710, 596), (712, 625), (714, 651), (716, 662),
        (718, 664), (720, 664), (724, 665), (728, 664), (732, 664),
        (736, 664), (740, 664), (744, 664), (748, 664), (752, 664),
        (754, 662), (756, 660), (758, 656), (760, 650), (762, 648),
        (764, 644), (766, 640), (767, 638.5), (768, 640.5),
    ]
    right = [
        (596.5, 827), (598, 826), (600, 821), (602, 828), (604, 829),
        (605, 833), (606, 835), (607, 825), (608, 807), (609, 790),
        (610, 773), (612, 753), (614, 734), (616, 713),
        (618, 716), (620, 729), (622, 743), (624, 757), (626, 769),
        (628, 780), (630, 788), (632, 791), (634, 787), (636, 775),
        (638, 756), (640, 738), (642, 722), (644, 715), (646, 719),
        (648, 729), (650, 739), (652, 751), (654, 758), (656, 762),
        (658, 763), (660, 760), (662, 753), (664, 741), (666, 727),
        (668, 714), (670, 708), (672, 709), (674, 716), (676, 727),
        (678, 741), (680, 754), (682, 763), (684, 769), (686, 772),
        (688, 773), (690, 773), (692, 772), (694, 769), (696, 763),
        (698, 757), (700, 748), (702, 736), (704, 725), (706, 713),
        (708, 700), (710, 693), (712, 692), (714, 696), (716, 704),
        (718, 714), (720, 734), (722, 751), (724, 768), (726, 780),
        (728, 790), (730, 798), (732, 804), (734, 809), (736, 812),
        (738, 813), (740, 814), (742, 813), (744, 811), (746, 807),
        (748, 802), (750, 796), (752, 787), (754, 777), (756, 763),
        (758, 746), (760, 729), (762, 707), (764, 685), (766, 666),
        (767, 655), (768, 640.5),
    ]
    # Down the right edge from the horizon to the tip, then back up the left.
    return [(right[0][1], right[0][0])] + [
        (x, y) for y, x in right[1:]
    ] + [(x, y) for y, x in reversed(left[:-1])] + [(left[0][1], left[0][0])]


# --------------------------------------------------------------------------
# Sky, sun, clouds, mountain, water
# --------------------------------------------------------------------------
def _draw_clouds(canvas: Image.Image) -> None:
    # The long cloud enters from the left edge of the tile.
    cloud1_top = [
        (-40, 300), (94, 297), (100, 295), (120, 293), (140, 291),
        (160, 289.5), (180, 288.5), (200, 288), (220, 289), (240, 290),
        (260, 292), (280, 294.5), (300, 298), (320, 301.5), (340, 305),
        (360, 307.5), (380, 312), (392, 315), (398, 317), (400.5, 319.8),
    ]
    cloud1_bottom = [
        (400.5, 320.3), (396, 321.5), (380, 323), (360, 323.5),
        (340, 324.5), (300, 325.0), (260, 325.2), (220, 325.0),
        (180, 324.6), (140, 324.0), (120, 323.5), (100, 322.3),
        (94, 322), (-40, 322),
    ]
    top = catmull_rom(cloud1_top, 5)
    bottom = catmull_rom(cloud1_bottom, 5)
    mask = poly_mask(top + bottom)
    colours: list[Stop] = [
        (-50, (252, 188, 146)), (100, (253, 192, 151)),
        (160, (253, 195, 154)), (200, (254, 199, 157)),
        (250, (254, 203, 162)), (300, (254, 206, 164)),
        (340, (254, 209, 168)), (380, (254, 212, 172)),
        (402, (254, 216, 177)),
    ]
    canvas.paste(hgrad(colours), (0, 0), mask)

    # The smaller companion cloud sits above the middle-left hillside.
    cloud2_top = [
        (336.5, 380), (341, 376), (350, 373), (360, 371.7),
        (370, 370.7), (380, 369.5), (390, 368.2), (400, 367),
        (410, 365.6), (420, 365), (430, 364.8), (440, 365),
        (450, 365.5), (460, 366), (470, 367), (480, 368),
        (490, 369.5), (500, 372), (510, 373.5), (520, 374.5),
        (530, 376), (540, 379), (546, 380.8), (549.5, 381),
    ]
    cloud2_bottom = [
        (544, 382.8), (536, 384), (528, 384.2), (520, 384.5),
        (504, 384.5), (488, 384.5), (472, 385.2), (456, 385.2),
        (440, 385.2), (424, 385), (408, 384.7), (392, 384.3),
        (376, 383.5), (360, 382.5), (352, 382), (344, 381.2),
        (336.5, 380),
    ]
    mask = poly_mask(catmull_rom(cloud2_top, 5) + catmull_rom(cloud2_bottom, 5))
    colours = [
        (336, (254, 204, 159)), (350, (254, 207, 163)),
        (380, (254, 209, 166)), (400, (254, 210, 167)),
        (430, (254, 215, 172)), (460, (254, 214, 172)),
        (500, (254, 217, 176)), (530, (254, 214, 170)),
        (550, (254, 209, 164)),
    ]
    canvas.paste(hgrad(colours), (0, 0), mask)


def _draw_sun(canvas: Image.Image) -> None:
    mask = Image.new("L", (W, W), 0)
    cx, cy, r = 693.3, 563.0, 130.7
    ImageDraw.Draw(mask).ellipse(
        (
            round((cx - r) * SS), round((cy - r) * SS),
            round((cx + r) * SS), round((cy + r) * SS),
        ),
        fill=255,
    )
    canvas.paste(vgrad(SUN), (0, 0), mask)


MOUNTAIN_CREST: list[Point] = [
    (78, 500), (95, 492.4), (108, 488), (120, 484), (140, 478),
    (160, 474), (180, 472), (200, 472), (220, 475), (240, 479),
    (260, 485), (280, 493), (300, 502), (320, 512), (340, 520),
    (355, 522.6), (372, 523), (392, 523), (410, 524), (430, 527),
    (445, 530), (460, 534), (475, 538.5), (490, 544), (505, 549.5),
    (520, 554), (540, 560), (560, 564), (580, 567), (600, 570),
    (620, 573), (640, 576), (660, 580), (680, 581), (696, 580.8),
    (710, 580), (720, 578), (740, 574), (760, 568), (780, 562),
    (800, 556), (820, 550), (840, 547), (860, 545), (880, 542),
    (900, 537), (920, 531), (935, 528), (944, 526.5),
]

MOUNTAIN: list[Stop] = [
    (78, (100, 122, 183)), (100, (101, 121, 181)), (140, (104, 121, 178)),
    (180, (111, 124, 176)), (220, (114, 124, 178)), (260, (118, 125, 174)),
    (300, (124, 128, 177)), (340, (132, 131, 177)), (380, (144, 135, 177)),
    (420, (155, 138, 174)), (460, (165, 141, 173)), (500, (178, 148, 173)),
    (540, (192, 154, 173)), (580, (204, 156, 167)), (620, (217, 161, 164)),
    (660, (224, 162, 158)), (700, (228, 162, 156)), (740, (221, 159, 159)),
    (780, (209, 157, 164)), (820, (195, 152, 168)), (860, (179, 148, 172)),
    (900, (169, 144, 176)), (944, (159, 141, 179)),
]


def _draw_mountain(canvas: Image.Image) -> None:
    crest = catmull_rom(MOUNTAIN_CREST, 6)
    mask = poly_mask(crest + [(944, 622), (78, 622)])
    canvas.paste(hgrad(MOUNTAIN), (0, 0), mask)


def _draw_afterglow(canvas: Image.Image, water_mask: Image.Image) -> None:
    """Warm, asymmetric glow on the water below the sun."""
    gw = gh = 256
    field = Image.new("L", (gw, gh))
    values: list[int] = []

    def at(vals: Sequence[float], x: float) -> float:
        if x <= AFTERGLOW_X[0]:
            return vals[0]
        if x >= AFTERGLOW_X[-1]:
            return vals[-1]
        for k in range(len(AFTERGLOW_X) - 1):
            x0, x1 = AFTERGLOW_X[k], AFTERGLOW_X[k + 1]
            if x0 <= x <= x1:
                return vals[k] + (vals[k + 1] - vals[k]) * (x - x0) / (x1 - x0)
        return vals[-1]

    rows = AFTERGLOW_ALPHA
    for j in range(gh):
        y = (j + 0.5) / gh * SIZE
        if y <= rows[0][0]:
            row0 = row1 = rows[0][1]
            blend = 0.0
        elif y >= rows[-1][0]:
            row0 = row1 = rows[-1][1]
            blend = 0.0
        else:
            for k in range(len(rows) - 1):
                y0, y1 = rows[k][0], rows[k + 1][0]
                if y0 <= y <= y1:
                    row0, row1 = rows[k][1], rows[k + 1][1]
                    blend = (y - y0) / (y1 - y0)
                    break
        for i in range(gw):
            x = (i + 0.5) / gw * SIZE
            a = at(row0, x) * (1.0 - blend) + at(row1, x) * blend
            values.append(round(max(0.0, min(1.0, a)) * 255))
    field.putdata(values)
    mask = field.resize((W, W), Image.Resampling.BICUBIC)
    # The afterglow belongs to the lake only -- never to the sky or hills.
    mask = ImageChops.multiply(mask, water_mask)
    canvas.paste(vgrad(AFTERGLOW), (0, 0), mask)


def _draw_water(canvas: Image.Image) -> None:
    mask = Image.new("L", (W, W), 0)
    ImageDraw.Draw(mask).rectangle(
        (0, round(596.5 * SS), W - 1, W - 1), fill=255
    )
    canvas.paste(vgrad(WATER), (0, 0), mask)
    _draw_afterglow(canvas, mask)
    canvas.paste(vgrad(RIBBON), (0, 0), poly_mask(_ribbon_outline()))


# --------------------------------------------------------------------------
# Dock: reflections, silhouettes, plank shading
# --------------------------------------------------------------------------
def _reflection_mask(points: Sequence[Point]) -> Image.Image:
    return poly_mask(catmull_rom(points, 4))


def _draw_water_reflections(canvas: Image.Image) -> None:
    # The broad, cool shadow underneath the deck.
    mask = Image.new("L", (W, W), 0)
    ImageDraw.Draw(mask).rectangle(
        (0, round(807.0 * SS), round(589.0 * SS), W - 1), fill=255
    )
    tint_mask(canvas, mask, (26, 61, 132), 0.365)

    # Wavy reflection under the right-hand front leg.
    left = [
        (856, 589), (860, 589), (864, 589), (868, 588.5), (872, 589),
        (876, 589), (880, 589), (884, 588), (888, 586), (892, 587),
        (896, 588.5), (900, 588.5), (904, 589), (908, 589),
        (912, 588.5), (916, 589.5), (921, 589),
    ]
    right = [
        (856, 634), (860, 636), (864, 636.5), (868, 635), (872, 632),
        (876, 629.5), (880, 630), (884, 632), (888, 636), (892, 634),
        (896, 635), (900, 634), (904, 634), (908, 633),
        (912, 633.5), (916, 634), (921, 632),
    ]
    outline = _reflection_mask(
        [(590, 854.5), (633, 854.5)]
        + [(x, y) for y, x in right]
        + [(x, y) for y, x in reversed(left)]
    )
    tint_mask(canvas, outline, (29, 68, 142), 0.60)

    # The second front leg ends just above the bottom edge; its reflection
    # continues as a short, darker blue shape, clipped by the tile curve.
    reflection = poly_mask(
        catmull_rom(
            [
                (465, 904), (502.5, 904), (503, 912), (503.5, 920),
                (502, 930), (466, 930), (465, 921), (464, 912), (465, 904),
            ],
            4,
        )
    )
    tint_mask(canvas, reflection, (25, 52, 104), 0.32)


LEFT_POST = ((49, 66, 123), (52, 72, 126))
MID_POST = ((55, 70, 121), (65, 79, 126))
MAIN_LEG = [(820, (46, 65, 120)), (860, (46, 67, 123)), (900, (47, 71, 128)), (910, (48, 72, 130))]
RIGHT_LEG = [(760, (47, 65, 120)), (810, (47, 68, 123)), (850, (50, 71, 126)), (858, (50, 71, 127))]


def _vertical_solid(stops: Sequence[tuple[float, tuple[int, int, int]]]) -> Image.Image:
    return vgrad([(float(y), c) for y, c in stops])


def _draw_dock(canvas: Image.Image) -> None:
    # Back posts, both tucked behind the deck.
    post = rounded_mask((212.5, 669.5, 253.0, 801.0), 12.0)
    canvas.paste(_vertical_solid([(669.5, LEFT_POST[0]), (760, LEFT_POST[1])]), (0, 0), post)
    post = rounded_mask((482.0, 650.0, 511.5, 801.0), 10.0)
    canvas.paste(_vertical_solid([(650.0, MID_POST[0]), (760, MID_POST[1])]), (0, 0), post)

    # Front legs.  Tops are hidden behind the slab; bottoms are rounded.
    main_leg = rounded_mask((463.0, 818.0, 505.5, 909.2), 10.0)
    canvas.paste(_vertical_solid(MAIN_LEG), (0, 0), main_leg)
    right_leg = rounded_mask((588.8, 758.0, 633.8, 857.6), 10.0)
    canvas.paste(_vertical_solid(RIGHT_LEG), (0, 0), right_leg)

    # The thick, dark indigo front face is a tapering wedge.  Its upper edge
    # is the diagonal front edge of the deck; the right end is softly rounded.
    u = lambda y: 2662.5 - 2.8 * y  # boundary between purple top and blue face
    j = lambda y: 2324.5 - 2.2 * y  # lower edge of the slab
    face: list[Point] = [(658.0, 716.0), (660.7, 719.0), (662.0, 724.0), (662.6, 740.0),
                         (661.0, 751.0), (656.0, 758.5), (646.0, 763.2),
                         (638.0, 767.0), (632.5, 770.0)]
    face += [(j(y), float(y)) for y in range(772, 923, 2)]
    face += [(81.0, 923.0), (u(923.0), 923.0)]
    face += [(u(y), float(y)) for y in range(922, 715, -2)]
    face_mask = poly_mask(face)
    face_grad = _vertical_solid([(715, (49, 67, 121)), (790, (47, 66, 121)), (922, (45, 65, 120))])
    canvas.paste(face_grad, (0, 0), face_mask)

    _draw_deck_top(canvas)


def _interp_stops(points: Sequence[Point]) -> Callable[[float], float]:
    """Return an x -> y evaluator for a piecewise-linear boundary."""
    pts = sorted(points)

    def f(x: float) -> float:
        if x <= pts[0][0]:
            return pts[0][1]
        if x >= pts[-1][0]:
            return pts[-1][1]
        for (x0, y0), (x1, y1) in zip(pts, pts[1:]):
            if x0 <= x <= x1:
                return y0 + (y1 - y0) * (x - x0) / (x1 - x0)
        raise ValueError(x)

    return f


def _band(
    top: Callable[[float], float], bottom: Callable[[float], float],
    x0: float = 40.0, x1: float = 880.0, step: float = 2.0,
) -> Image.Image:
    xs = [x0 + i * step for i in range(int((x1 - x0) / step) + 1)]
    outline = [(x, top(x)) for x in xs] + [(x, bottom(x)) for x in reversed(xs)]
    return poly_mask(outline)


def _draw_deck_top(canvas: Image.Image) -> None:
    """Mauve timber in perspective, with cool, gently curved plank shadows."""
    # Back / upper silhouette of the deck.
    silhouette_ctrl: list[Point] = [
        (88, 755.4), (100, 753), (120, 750), (140, 746), (160, 743),
        (180, 739), (200, 736), (210, 734.1), (220, 732.4), (240, 729.5),
        (260, 726), (280, 722.7), (300, 719.7), (320, 716), (340, 713),
        (360, 709.5), (380, 706.6), (400, 705.0), (420, 705.0),
        (440, 705.6), (460, 706.0), (480, 706.7), (500, 707.3),
        (520, 708.1), (540, 709.0), (560, 710.0), (580, 711.0),
        (600, 711.8), (620, 712.8), (635, 713.8), (645, 714.7),
        (654, 715.4), (658.6, 716.1),
    ]
    crest = catmull_rom(silhouette_ctrl, 8)
    # Front edge: one long diagonal from the rounded right tip to the lower
    # left; filled beyond the tile so the rounded mask can clip it cleanly.
    front_edge = [(2662.5 - 2.8 * y, y) for y in range(716, 934)]
    top_points = crest + front_edge + [(front_edge[-1][0] - 450, 934), (40, 934), (40, 760)]
    top_mask = poly_mask(top_points)

    # Base: warm, dusty purple on the right, cooler slate mauve on the left.
    a_cols: list[Stop] = [
        (80, (82, 86, 136)), (150, (84, 87, 135)), (200, (88, 88, 134)),
        (250, (93, 89, 131)), (300, (99, 90, 128)), (340, (102, 91, 127)),
        (380, (108, 92, 127)), (430, (113, 93, 126)), (480, (116, 93, 124)),
        (520, (119, 94, 122)), (560, (120, 94, 120)), (600, (119, 92, 117)),
        (635, (118, 91, 115)), (670, (116, 90, 114)),
    ]
    top = hgrad(a_cols)

    # Thin dark blue plank shadow, running just below the back rim.
    b_top = _interp_stops([(95, 746), (150, 746), (200, 748), (250, 749.5),
                           (300, 750.5), (350, 751.5), (400, 752.3),
                           (480, 753.5), (560, 755), (650, 756)])
    b_bot = _interp_stops([(95, 755.5), (150, 755.5), (200, 757.5),
                           (250, 759.5), (300, 762), (350, 764),
                           (400, 765.7), (480, 768.3), (560, 768),
                           (650, 765)])
    b_cols: list[Stop] = [
        (80, (69, 82, 134)), (200, (73, 81, 132)), (300, (73, 78, 126)),
        (400, (76, 79, 125)), (480, (81, 80, 124)), (560, (90, 84, 122)),
        (650, (96, 85, 120)),
    ]
    top.paste(hgrad(b_cols), (0, 0), _band(b_top, b_bot))

    # Broad, gentle violet plank field beneath the thin shadow.
    c_cols: list[Stop] = [
        (80, (76, 87, 138)), (130, (77, 87, 138)), (150, (79, 86, 135)),
        (200, (84, 87, 135)), (250, (87, 88, 134)), (300, (89, 87, 132)),
        (350, (93, 87, 128)), (400, (94, 88, 127)), (460, (99, 90, 129)),
        (500, (99, 89, 125)), (600, (99, 89, 125)), (880, (98, 88, 124)),
    ]
    # Everything below the thin dark band.
    top.paste(hgrad(c_cols), (0, 0), _below(b_bot))

    # Darker lens-shaped shadow across the lower-left planks.
    d_top = _interp_stops([(90, 793.5), (150, 794.5), (180, 795.5),
                           (200, 796), (250, 797.5), (300, 799.5),
                           (340, 800.5), (360, 800.8), (380, 801.5),
                           (400, 802), (420, 802.5)])
    d_bot = _interp_stops([(90, 812.5), (150, 813.5), (180, 815.5),
                           (200, 817), (250, 819.5), (300, 821),
                           (340, 822), (360, 821), (380, 816.5),
                           (395, 812), (410, 806), (420, 802.5)])
    d_cols: list[Stop] = [
        (80, (61, 78, 131)), (150, (62, 78, 131)), (200, (64, 78, 131)),
        (250, (67, 78, 130)), (300, (68, 78, 129)), (350, (70, 78, 127)),
        (400, (73, 79, 127)), (430, (75, 80, 127)),
    ]
    top.paste(hgrad(d_cols), (0, 0), _band(d_top, d_bot))

    # Lighter lower section below the shadow; its colour warms toward the
    # front-right corner as it catches the sunset light.
    e_cols: list[Stop] = [
        (80, (69, 83, 135)), (150, (70, 84, 136)), (200, (72, 84, 135)),
        (250, (74, 84, 134)), (300, (76, 84, 134)), (320, (80, 86, 133)),
        (340, (90, 89, 132)), (360, (92, 89, 131)), (380, (95, 91, 131)),
        (430, (99, 92, 128)), (600, (99, 92, 128)),
    ]
    # Region under the lower D boundary, extended to the canvas bottom.
    top.paste(hgrad(e_cols), (0, 0), _below(d_bot))

    canvas.paste(top, (0, 0), top_mask)


def _below(boundary: Callable[[float], float]) -> Image.Image:
    """Mask covering the region below a piecewise-linear curve."""
    xs = [60 + 2 * i for i in range(400)]
    return poly_mask([(x, boundary(x)) for x in xs] + [(x, 960) for x in reversed(xs)])


# --------------------------------------------------------------------------
# Assembly
# --------------------------------------------------------------------------
def render() -> Image.Image:
    canvas = vgrad(SKY)

    _draw_sun(canvas)
    _draw_clouds(canvas)
    _draw_mountain(canvas)
    _draw_water(canvas)
    _draw_water_reflections(canvas)
    _draw_dock(canvas)

    # Rounded-square transparency, like the original Dukou icon.
    tile = Image.new("L", (W, W), 0)
    ImageDraw.Draw(tile).rounded_rectangle(
        (round(95 * SS), round(102 * SS), round(929 * SS) - 1, round(922 * SS) - 1),
        radius=round(204 * SS),
        fill=255,
    )
    canvas = canvas.convert("RGBA")
    canvas.putalpha(tile)
    return canvas.resize((SIZE, SIZE), Image.Resampling.LANCZOS)


def main(out_path: Path | str | None = None) -> Path:
    root = Path(__file__).resolve().parent.parent
    out = Path(out_path) if out_path is not None else root / "resources" / "icon.png"
    out.parent.mkdir(parents=True, exist_ok=True)
    icon = render()
    icon.save(out, "PNG", optimize=True)
    print(f"wrote {out} ({icon.width}x{icon.height}, {icon.mode})")
    return out


if __name__ == "__main__":
    import sys

    # `python scripts/make_icon.py [optional-preview.png]` writes the real
    # resource with no argument, or a preview path when one is supplied.
    main(sys.argv[1] if len(sys.argv) > 1 else None)
