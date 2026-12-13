#!/usr/bin/env python3
"""Draws the built-in reactions and writes them as animated WebP files.

Each reaction is a short looping animation for the 64x32 matrix, drawn here
from simple shapes (no outside artwork). The frames are smoothed by drawing
each dot from 3x3 samples, then handed to pixlet, which writes the WebP.

    python3 tools/gen_reactions.py            # writes builtin/reactions/*.webp
    PIXLET_BIN=/path/to/pixlet python3 tools/gen_reactions.py heart

Needs only Python 3 and pixlet. Run it from the server folder after changing
a drawing, and commit the WebP files it writes.
"""

import base64
import math
import os
import random
import struct
import subprocess
import sys
import tempfile
import zlib

W, H = 64, 32
SS = 3            # samples per dot, each way
FRAMES = 40
DELAY_MS = 50     # 40 frames: a two-second loop
TAU = math.tau


# --- shapes: each is a function (x, y) -> bool, in panel dots

def disc(cx, cy, r):
    r2 = r * r
    return lambda x, y: (x - cx) ** 2 + (y - cy) ** 2 <= r2


def capsule(ax, ay, bx, by, r):
    dx, dy = bx - ax, by - ay
    ll = dx * dx + dy * dy or 1e-9
    r2 = r * r

    def inside(x, y):
        t = max(0.0, min(1.0, ((x - ax) * dx + (y - ay) * dy) / ll))
        return (x - ax - t * dx) ** 2 + (y - ay - t * dy) ** 2 <= r2
    return inside


def rbox(cx, cy, hw, hh, r):
    def inside(x, y):
        qx, qy = abs(x - cx) - (hw - r), abs(y - cy) - (hh - r)
        if qx <= 0 and qy <= 0:
            return True
        if qx > r or qy > r:
            return False
        return max(qx, 0) ** 2 + max(qy, 0) ** 2 <= r * r
    return inside


def heart(cx, cy, s):
    def inside(x, y):
        u, v = (x - cx) / s, -(y - cy) / s + 0.25
        a = u * u + v * v - 1
        return a * a * a - u * u * v * v * v <= 0
    return inside


def sparkle(cx, cy, s):
    """A four-pointed star."""
    def inside(x, y):
        u, v = abs(x - cx) / s, abs(y - cy) / s
        return u + v * 3.2 <= 1 or u * 3.2 + v <= 1
    return inside


def both(a, b):
    return lambda x, y: a(x, y) and b(x, y)


def below(y0):
    return lambda x, y: y >= y0


def moved(shape, cx=0.0, cy=0.0, scale=1.0, rot=0.0, dx=0.0, dy=0.0):
    """shape, scaled and turned about (cx, cy), then shifted."""
    c, s = math.cos(-rot), math.sin(-rot)

    def inside(x, y):
        px, py = (x - dx - cx) / scale, (y - dy - cy) / scale
        return shape(px * c - py * s + cx, px * s + py * c + cy)
    return inside


def group(shapes, **kw):
    """Several (shape, colour) layers moved together."""
    return [(moved(sh, **kw), col) for sh, col in shapes]


def dim(colour, a):
    return tuple(int(c * max(0.0, min(1.0, a))) for c in colour)


# --- drawing

def render(layers):
    """layers: (shape, colour) pairs, the last on top. Returns RGB bytes."""
    out = bytearray(W * H * 3)
    top = list(reversed(layers))
    n = SS * SS
    for py in range(H):
        for px in range(W):
            r = g = b = 0
            for sy in range(SS):
                y = py + (sy + 0.5) / SS
                for sx in range(SS):
                    x = px + (sx + 0.5) / SS
                    for shape, col in top:
                        if shape(x, y):
                            r += col[0]
                            g += col[1]
                            b += col[2]
                            break
            i = (py * W + px) * 3
            out[i], out[i + 1], out[i + 2] = r // n, g // n, b // n
    return bytes(out)


def png(rgb):
    raw = b''.join(b'\x00' + rgb[y * W * 3:(y + 1) * W * 3] for y in range(H))

    def chunk(kind, data):
        body = kind + data
        return struct.pack('>I', len(data)) + body + struct.pack('>I', zlib.crc32(body))
    return (b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', W, H, 8, 2, 0, 0, 0))
            + chunk(b'IDAT', zlib.compress(raw, 9)) + chunk(b'IEND', b''))


def ease_out_back(t):
    c = 1.70158
    return 1 + (c + 1) * (t - 1) ** 3 + c * (t - 1) ** 2


# --- the reactions. Each takes t in [0, 1) round the loop and returns layers.

YELLOW, YELLOW_DARK = (255, 200, 40), (214, 142, 12)
SKIN_LINE = (190, 120, 10)
WHITE = (245, 245, 250)


def r_heart(t):
    beat = (t * 2) % 1  # two beats a loop: lub-dub
    s = 9.0 * (1 + 0.14 * math.exp(-(beat / 0.08) ** 2) + 0.09 * math.exp(-((beat - 0.24) / 0.08) ** 2))
    layers = []
    # Small hearts drift up either side and fade.
    for i, (x0, phase, size) in enumerate([(9, 0.0, 2.6), (54, 0.35, 3.0), (17, 0.6, 2.0), (47, 0.85, 2.2)]):
        u = (t + phase) % 1
        x = x0 + math.sin(u * TAU + i) * 1.5
        layers.append((heart(x, 31 - u * 30, size), dim((255, 90, 130), math.sin(u * math.pi) * 0.9)))
    layers += [
        (heart(32, 16.5, s), (150, 10, 40)),
        (heart(32, 16.2, s * 0.92), (240, 30, 70)),
        (moved(disc(0, 0, 1), scale=s * 0.16, dx=32 - s * 0.48, dy=16 - s * 0.42), (255, 170, 190)),
    ]
    return layers


def hand_thumb():
    """A thumbs-up, about 22 dots wide, centred on (0, 0)."""
    return [
        (rbox(-9.6, 4.5, 2.6, 6.2, 1.2), (60, 120, 230)),       # cuff
        (capsule(-2.6, 0, -0.6, -9.5, 3.5), YELLOW_DARK),        # thumb, edge
        (rbox(2.2, 4.2, 8.4, 7.3, 3.4), YELLOW_DARK),            # fist, edge
        (capsule(-2.6, 0, -0.6, -9.5, 2.8), YELLOW),
        (rbox(2.2, 4.2, 7.7, 6.6, 3.0), YELLOW),
        (capsule(3.5, 0.9, 9.0, 0.9, 0.45), SKIN_LINE),          # fingers
        (capsule(3.5, 4.3, 9.3, 4.3, 0.45), SKIN_LINE),
        (capsule(3.5, 7.7, 8.8, 7.7, 0.45), SKIN_LINE),
    ]


def r_thumbs(t):
    # Pops in over the first quarter, then nods gently.
    pop = ease_out_back(min(1.0, t / 0.25)) if t < 0.25 else 1.0
    nod = math.sin((t - 0.25) * TAU * 2) * 0.07 if t >= 0.25 else 0.0
    fade = min(1.0, (1 - t) / 0.08)  # ducks out just before the loop restarts
    layers = group(hand_thumb(), scale=max(0.05, pop * fade), rot=-0.12 + nod, dx=31, dy=17)
    for x, y, phase in [(49, 7, 0.0), (13, 9, 0.4), (52, 24, 0.7)]:
        tw = max(0.0, math.sin((t + phase) * TAU * 2))
        layers.append((sparkle(x, y, 0.5 + 3.5 * tw), dim(WHITE, 0.4 + 0.6 * tw)))
    return layers


def cone(tip_x, tip_y, length, half_width, angle):
    """A party popper's cone: its tip at (tip_x, tip_y), opening along angle.
    Returns (stripe A, stripe B, rim) shapes."""
    c, s = math.cos(angle), math.sin(angle)

    def uv(x, y):
        dx, dy = x - tip_x, y - tip_y
        return dx * c + dy * s, -dx * s + dy * c   # along the cone, across it

    def body(x, y):
        u, v = uv(x, y)
        return 0 <= u <= length and abs(v) <= half_width * u / length

    def stripe(x, y):
        u, v = uv(x, y)
        return body(x, y) and int((u + v * 0.9) / 3.2) % 2 == 0

    def rim(x, y):
        u, v = uv(x, y)
        return ((u - length) / 1.6) ** 2 + (v / (half_width + 0.6)) ** 2 <= 1
    return body, stripe, rim


def r_party(t):
    rnd = random.Random(11)
    colours = [(255, 80, 90), (255, 200, 40), (70, 200, 255), (120, 230, 110), (200, 120, 255), (255, 140, 40)]
    angle = -0.62                      # the popper points up and to the right
    # It goes off at the start of the loop: a kick back, then it settles.
    kick = math.exp(-(t / 0.05) ** 2) if t < 0.3 else 0.0
    tip_x, tip_y = 6 - 1.6 * kick, 30.5 + 1.2 * kick
    length = 17
    mouth_x = tip_x + math.cos(angle) * length
    mouth_y = tip_y + math.sin(angle) * length
    layers = []

    # Streamers uncurl out of it, then fade.
    for k, (spread, reach, col) in enumerate([(-0.42, 34, colours[2]), (0.12, 46, colours[0]), (0.5, 38, colours[3])]):
        grow = min(1.0, t / 0.35)
        grow = 1 - (1 - grow) ** 3
        fade = min(1.0, (1 - t) / 0.3)
        a = angle + spread
        c, s = math.cos(a), math.sin(a)
        last = None
        for n in range(15):
            u = n / 14 * grow
            along = reach * u
            across = math.sin(u * 9 + k * 2 + t * 4) * 2.6 * u
            x = mouth_x + c * along - s * across
            y = mouth_y + s * along + c * across + 16 * (u * t) ** 2   # it sags as it goes
            if last:
                layers.append((capsule(last[0], last[1], x, y, 0.55), dim(col, fade)))
            last = (x, y)

    # Confetti bursts out of the mouth, tumbles and falls.
    for i in range(54):
        a = angle + rnd.uniform(-0.75, 0.75)
        speed = rnd.uniform(40, 150)
        delay = rnd.uniform(0.0, 0.1)
        spin = rnd.uniform(2, 5) * rnd.choice([-1, 1])
        col = rnd.choice(colours)
        size = rnd.uniform(0.9, 1.5)
        u = t - delay
        if u <= 0:
            continue
        sec = u * 2.0                                   # the loop is two seconds
        slow = (1 - math.exp(-2.6 * sec)) / 2.6         # the air takes their speed off
        x = mouth_x + math.cos(a) * speed * slow
        y = mouth_y + math.sin(a) * speed * slow + 11 * sec * sec
        if not (-3 < x < W + 3 and -3 < y < H + 3):
            continue
        wide = 0.3 + size * abs(math.cos(u * TAU * spin))   # it tumbles
        piece = moved(rbox(0, 0, wide, size * 0.85, 0.3), rot=u * TAU * spin * 0.5, dx=x, dy=y)
        layers.append((piece, dim(col, min(1.0, (1 - t) * 3.5))))

    # The flash as it goes off.
    if t < 0.12:
        layers.append((sparkle(mouth_x + 1.5, mouth_y - 1.5, 2 + 60 * t), dim(WHITE, 1 - t / 0.12)))

    body, stripe, rim = cone(tip_x, tip_y, length * (1 + 0.1 * kick), 6.6, angle)
    layers += [
        (body, (245, 180, 40)),
        (stripe, (225, 70, 150)),
        (rim, (120, 60, 20)),
    ]
    return layers


def face(mouth_open):
    eye, r = (92, 52, 14), 0.95
    mouth = both(disc(0, 1.2, 7.2), below(1.2))
    return [
        (disc(0, 0, 12.6), YELLOW_DARK),
        (disc(0, -0.3, 11.9), YELLOW),
        (capsule(-8, -5.6, -3.6, -3.6, r), eye), (capsule(-3.6, -3.6, -8, -1.6, r), eye),   # > <
        (capsule(8, -5.6, 3.6, -3.6, r), eye), (capsule(3.6, -3.6, 8, -1.6, r), eye),
        (moved(mouth, cy=1.2, scale=mouth_open), (110, 40, 20)),
        (moved(both(mouth, rbox(0, 2.1, 7, 1.0, 0.3)), cy=1.2, scale=mouth_open), WHITE),
        (moved(both(mouth, disc(0, 9.2, 4.6)), cy=1.2, scale=mouth_open), (235, 80, 90)),
    ]


def r_laugh(t):
    shake = math.sin(t * TAU * 6)
    layers = group(face(0.88 + 0.12 * abs(shake)), rot=shake * 0.09, dx=32, dy=16 + shake * 1.3)
    # Tears fly off either side.
    for side in (-1, 1):
        for phase in (0.0, 0.5):
            u = (t * 2 + phase) % 1
            x = 32 + side * (11.5 + u * 11)
            y = 12 - math.sin(u * math.pi) * 5 + u * 9
            drop = [(disc(0, 0.8, 1.9), (80, 180, 255)), (capsule(0, -2.2, 0, 0.4, 0.8), (80, 180, 255))]
            for shape, col in group(drop, rot=side * (0.9 - u), scale=1 - 0.3 * u, dx=x, dy=y):
                layers.append((shape, dim(col, min(1.0, (1 - u) * 2.5))))
    return layers


def mitt():
    """An open hand, palm towards us, fingers up, centred on (0, 0)."""
    return [
        (rbox(0, 9.6, 3.9, 2.6, 0.8), (70, 130, 235)),        # cuff
        (capsule(3.6, 3.2, 7.0, -1.2, 2.3), YELLOW_DARK),     # thumb, edge
        (rbox(0, 0, 5.0, 8.4, 4.0), YELLOW_DARK),             # palm and fingers, edge
        (capsule(3.6, 3.2, 7.0, -1.2, 1.6), YELLOW),
        (rbox(0, 0, 4.3, 7.7, 3.6), YELLOW),
        (capsule(-1.5, -6.6, -1.5, -2.2, 0.4), SKIN_LINE),    # between the fingers
        (capsule(0.9, -7.0, 0.9, -2.2, 0.4), SKIN_LINE),
        (capsule(3.0, -6.0, 3.0, -2.6, 0.4), SKIN_LINE),
    ]


def r_clap(t):
    u = (t * 3) % 1                        # three claps a loop
    # Apart, a quick swing together, a beat held, and apart again.
    swing = (1 + math.cos(u * TAU)) / 2    # 1 apart, 0 together
    apart = swing ** 1.6
    hit = max(0.0, 1 - abs(u - 0.5) * 7)   # 1 at the moment they meet
    tilt = -0.5                            # both hands lean the same way
    c, s = math.cos(tilt), math.sin(tilt)
    cx, cy = 31.5, 15.2 + hit * 0.8
    gap = 1.9 + 8.2 * apart                # half the distance between them

    layers = []
    # The burst when they meet, fanned round the fingertips.
    if hit > 0:
        for a in (-2.5, -2.05, -1.6, -1.15, -0.7):
            ca, sa = math.cos(a + tilt + 0.5), math.sin(a + tilt + 0.5)
            r0, r1 = 12.5 + (1 - hit) * 2.5, 15.5 + (1 - hit) * 4
            layers.append((capsule(cx + 3 + ca * r0, cy + sa * r0, cx + 3 + ca * r1, cy + sa * r1, 0.6), dim(WHITE, hit)))

    # The far hand sits a little up and behind; the near one covers it as
    # they come together, palms flat to each other the whole way.
    squash = 1 - 0.08 * hit
    far = [(moved_x(sh), dim(col, 0.78)) for sh, col in mitt()]
    layers += group(far, scale=squash, rot=tilt, dx=cx + c * gap + 1.2, dy=cy + s * gap - 1.4)
    layers += group(mitt(), scale=squash, rot=tilt, dx=cx - c * gap, dy=cy - s * gap + 0.6)
    return layers


def moved_x(shape):
    return lambda x, y: shape(-x, y)


def flame(cx, base, height, width, t, speed, colour):
    top = base - height

    def inside(x, y):
        if y < top or y > base:
            return False
        u = (y - top) / height                       # 0 at the tip, 1 at the base
        w = width * (u ** 0.75) * math.sqrt(max(0.0, 1 - u ** 5))
        sway = math.sin(t * TAU * speed + u * 5) * 2.2 * (1 - u) ** 1.3
        return abs(x - cx - sway) <= w
    return (inside, colour)


def r_fire(t):
    f = lambda k, p: 1 + 0.09 * math.sin(t * TAU * k + p)  # whole turns, so it loops
    layers = []
    for i, (x0, phase) in enumerate([(22, 0.1), (41, 0.45), (30, 0.8)]):   # embers
        u = (t + phase) % 1
        x = x0 + math.sin(u * TAU * 2 + i) * 2.5
        layers.append((disc(x, 22 - u * 24, 0.8), dim((255, 170, 40), (1 - u) * 0.9)))
    layers += [
        flame(32, 31, 29 * f(2, 0), 10.5, t, 2, (225, 45, 10)),
        flame(32.5, 31, 22 * f(3, 1), 7.6, t, 3, (255, 130, 15)),
        flame(32, 31, 14.5 * f(4, 2), 4.8, t, 4, (255, 215, 70)),
        flame(32, 31, 7 * f(5, 3), 2.3, t, 5, (255, 250, 220)),
    ]
    return layers


REACTIONS = {
    'heart': r_heart,
    'thumbs-up': r_thumbs,
    'party': r_party,
    'laugh': r_laugh,
    'clap': r_clap,
    'fire': r_fire,
}

STAR = '''load("encoding/base64.star", "base64")
load("render.star", "render")

FRAMES = [
%s
]

def main():
    return render.Root(
        delay = %d,
        child = render.Animation(children = [render.Image(src = base64.decode(f)) for f in FRAMES]),
    )
'''


def main():
    here = os.path.dirname(os.path.abspath(__file__))
    out_dir = os.path.join(here, '..', 'builtin', 'reactions')
    os.makedirs(out_dir, exist_ok=True)
    pixlet = os.environ.get('PIXLET_BIN', 'pixlet')
    names = sys.argv[1:] or list(REACTIONS)
    for name in names:
        draw = REACTIONS[name]
        frames = [png(render(draw(i / FRAMES))) for i in range(FRAMES)]
        lines = '\n'.join('    "%s",' % base64.b64encode(f).decode() for f in frames)
        with tempfile.TemporaryDirectory() as tmp:
            star = os.path.join(tmp, 'reaction.star')
            with open(star, 'w') as f:
                f.write(STAR % (lines, DELAY_MS))
            out = os.path.join(out_dir, name + '.webp')
            subprocess.run([pixlet, 'render', star, '--output', out], check=True)
        print('%s: %d bytes' % (name, os.path.getsize(out)))


if __name__ == '__main__':
    main()
