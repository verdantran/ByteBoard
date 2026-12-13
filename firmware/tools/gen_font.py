#!/usr/bin/env python3
"""Writes src/font.c: the 5x7 dot font the firmware draws text with.

The glyphs are drawn below, one per line, as seven rows of five dots
("X" lit) separated by "/". Characters that are easy to confuse in a
password are kept apart on purpose: 0 has a slash, I has serifs, 1 has a
flag and a foot, l has a tail.

Run:  python3 tools/gen_font.py            rewrites src/font.c
      python3 tools/gen_font.py sheet.png  also draws every glyph to a PNG
"""
import os
import struct
import sys
import zlib

GLYPHS = r"""
  ...../...../...../...../...../...../.....
! ..X../..X../..X../..X../..X../...../..X..
" .X.X./.X.X./.X.X./...../...../...../.....
# .X.X./.X.X./XXXXX/.X.X./XXXXX/.X.X./.X.X.
$ ..X../.XXXX/X.X../.XXX./..X.X/XXXX./..X..
% XX.../XX..X/...X./..X../.X.../X..XX/...XX
& .XX../X..X./X.X../.X.../X.X.X/X..X./.XX.X
' .XX../..X../.X.../...../...../...../.....
( ...X./..X../.X.../.X.../.X.../..X../...X.
) .X.../..X../...X./...X./...X./..X../.X...
* ...../..X../X.X.X/.XXX./X.X.X/..X../.....
+ ...../..X../..X../XXXXX/..X../..X../.....
, ...../...../...../...../.XX../..X../.X...
- ...../...../...../XXXXX/...../...../.....
. ...../...../...../...../...../.XX../.XX..
/ ...../....X/...X./..X../.X.../X..../.....
0 .XXX./X...X/X..XX/X.X.X/XX..X/X...X/.XXX.
1 ..X../.XX../..X../..X../..X../..X../.XXX.
2 .XXX./X...X/....X/...X./..X../.X.../XXXXX
3 XXXXX/...X./..X../...X./....X/X...X/.XXX.
4 ...X./..XX./.X.X./X..X./XXXXX/...X./...X.
5 XXXXX/X..../XXXX./....X/....X/X...X/.XXX.
6 ..XX./.X.../X..../XXXX./X...X/X...X/.XXX.
7 XXXXX/....X/...X./..X../.X.../.X.../.X...
8 .XXX./X...X/X...X/.XXX./X...X/X...X/.XXX.
9 .XXX./X...X/X...X/.XXXX/....X/...X./.XX..
: ...../.XX../.XX../...../.XX../.XX../.....
; ...../.XX../.XX../...../.XX../..X../.X...
< ...X./..X../.X.../X..../.X.../..X../...X.
= ...../...../XXXXX/...../XXXXX/...../.....
> .X.../..X../...X./....X/...X./..X../.X...
? .XXX./X...X/....X/...X./..X../...../..X..
@ .XXX./X...X/....X/.XX.X/X.X.X/X.X.X/.XXX.
A .XXX./X...X/X...X/X...X/XXXXX/X...X/X...X
B XXXX./X...X/X...X/XXXX./X...X/X...X/XXXX.
C .XXX./X...X/X..../X..../X..../X...X/.XXX.
D XXX../X..X./X...X/X...X/X...X/X..X./XXX..
E XXXXX/X..../X..../XXXX./X..../X..../XXXXX
F XXXXX/X..../X..../XXXX./X..../X..../X....
G .XXX./X...X/X..../X.XXX/X...X/X...X/.XXXX
H X...X/X...X/X...X/XXXXX/X...X/X...X/X...X
I XXXXX/..X../..X../..X../..X../..X../XXXXX
J ..XXX/...X./...X./...X./...X./X..X./.XX..
K X...X/X..X./X.X../XX.../X.X../X..X./X...X
L X..../X..../X..../X..../X..../X..../XXXXX
M X...X/XX.XX/X.X.X/X.X.X/X...X/X...X/X...X
N X...X/X...X/XX..X/X.X.X/X..XX/X...X/X...X
O .XXX./X...X/X...X/X...X/X...X/X...X/.XXX.
P XXXX./X...X/X...X/XXXX./X..../X..../X....
Q .XXX./X...X/X...X/X...X/X.X.X/X..X./.XX.X
R XXXX./X...X/X...X/XXXX./X.X../X..X./X...X
S .XXXX/X..../X..../.XXX./....X/....X/XXXX.
T XXXXX/..X../..X../..X../..X../..X../..X..
U X...X/X...X/X...X/X...X/X...X/X...X/.XXX.
V X...X/X...X/X...X/X...X/X...X/.X.X./..X..
W X...X/X...X/X...X/X.X.X/X.X.X/X.X.X/.X.X.
X X...X/X...X/.X.X./..X../.X.X./X...X/X...X
Y X...X/X...X/X...X/.X.X./..X../..X../..X..
Z XXXXX/....X/...X./..X../.X.../X..../XXXXX
[ .XXX./.X.../.X.../.X.../.X.../.X.../.XXX.
\ ...../X..../.X.../..X../...X./....X/.....
] .XXX./...X./...X./...X./...X./...X./.XXX.
^ ..X../.X.X./X...X/...../...../...../.....
_ ...../...../...../...../...../...../XXXXX
` .X.../..X../...X./...../...../...../.....
a ...../...../.XXX./....X/.XXXX/X...X/.XXXX
b X..../X..../X.XX./XX..X/X...X/X...X/XXXX.
c ...../...../.XXX./X..../X..../X...X/.XXX.
d ....X/....X/.XX.X/X..XX/X...X/X...X/.XXXX
e ...../...../.XXX./X...X/XXXXX/X..../.XXX.
f ..XX./.X..X/.X.../XXX../.X.../.X.../.X...
g ...../.XXXX/X...X/X...X/.XXXX/....X/.XXX.
h X..../X..../X.XX./XX..X/X...X/X...X/X...X
i ..X../...../.XX../..X../..X../..X../.XXX.
j ...X./...../..XX./...X./...X./X..X./.XX..
k X..../X..../X..X./X.X../XX.../X.X../X..X.
l .XX../..X../..X../..X../..X../..X../...XX
m ...../...../XX.X./X.X.X/X.X.X/X...X/X...X
n ...../...../X.XX./XX..X/X...X/X...X/X...X
o ...../...../.XXX./X...X/X...X/X...X/.XXX.
p ...../XXXX./X...X/X...X/XXXX./X..../X....
q ...../.XXXX/X...X/X...X/.XXXX/....X/....X
r ...../...../X.XX./XX..X/X..../X..../X....
s ...../...../.XXXX/X..../.XXX./....X/XXXX.
t .X.../.X.../XXX../.X.../.X.../.X..X/..XX.
u ...../...../X...X/X...X/X...X/X..XX/.XX.X
v ...../...../X...X/X...X/X...X/.X.X./..X..
w ...../...../X...X/X...X/X.X.X/X.X.X/.X.X.
x ...../...../X...X/.X.X./..X../.X.X./X...X
y ...../X...X/X...X/.XXXX/....X/....X/.XXX.
z ...../...../XXXXX/...X./..X../.X.../XXXXX
{ ...X./..X../..X../.X.../..X../..X../...X.
| ..X../..X../..X../..X../..X../..X../..X..
} .X.../..X../..X../...X./..X../..X../.X...
~ ...../...../.X.../X.X.X/...X./...../.....
"""

def parse():
    glyphs = {}
    for line in GLYPHS.strip("\n").split("\n"):
        ch, rows = line[0], line[2:].split("/")
        assert len(rows) == 7 and all(len(r) == 5 and set(r) <= set("X.") for r in rows), repr(line)
        glyphs[ch] = rows
    assert [ord(c) for c in glyphs] == list(range(32, 127)), "every character from space to ~, in order"
    return glyphs

def write_c(glyphs, path):
    out = [
        "// Generated by tools/gen_font.py: edit the glyphs there, not here.",
        "//",
        "// A 5x7 dot font for every printable ASCII character. One byte per row,",
        "// the leftmost dot in bit 4.",
        "",
        '#include "font.h"',
        "",
        "const uint8_t font_glyphs[95][FONT_H] = {",
    ]
    for ch, rows in glyphs.items():
        bits = ", ".join("0x%02x" % int(r.replace("X", "1").replace(".", "0"), 2) for r in rows)
        name = {"\\": "backslash", "*": "asterisk", "/": "slash"}.get(ch, ch)
        out.append("    {%s},  // %s" % (bits, name if ch != " " else "space"))
    out.append("};")
    with open(path, "w") as f:
        f.write("\n".join(out) + "\n")

def write_png(glyphs, path, scale=6):
    cols = 16
    rows = (len(glyphs) + cols - 1) // cols
    w, h = cols * 6 * scale + scale, rows * 9 * scale + scale
    px = [[(20, 20, 24)] * w for _ in range(h)]
    for n, g in enumerate(glyphs.values()):
        ox, oy = scale + (n % cols) * 6 * scale, scale + (n // cols) * 9 * scale
        for y, row in enumerate(g):
            for x, v in enumerate(row):
                colour = (245, 251, 255) if v == "X" else (38, 38, 44)
                for dy in range(scale - 1):
                    for dx in range(scale - 1):
                        px[oy + y * scale + dy][ox + x * scale + dx] = colour
    raw = b"".join(b"\x00" + bytes(v for p in row for v in p) for row in px)
    def chunk(t, d):
        return struct.pack(">I", len(d)) + t + d + struct.pack(">I", zlib.crc32(t + d) & 0xFFFFFFFF)
    with open(path, "wb") as f:
        f.write(b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
                + chunk(b"IDAT", zlib.compress(raw, 9)) + chunk(b"IEND", b""))

if __name__ == "__main__":
    glyphs = parse()
    here = os.path.dirname(os.path.abspath(__file__))
    write_c(glyphs, os.path.join(here, "..", "src", "font.c"))
    if len(sys.argv) > 1:
        write_png(glyphs, sys.argv[1])
