"""ByteBoard enclosure: one-piece tray for a 64x32 P3 HUB75 panel + Adafruit MatrixPortal S3.

Coordinates (mm): origin at the centre of the outside back face, +z towards the viewer,
+x right and +y up when looking at the display.

The panel drops in from the front and is held by 4x M3 screws through the back into its
threaded bosses: M3 x 20 button/socket-head screws, heads sunk in a deep pocket in the
back. The MatrixPortal S3 sits on 4 tall standoffs on the inside of the back, chip side
(USB-C, buttons and the tall ~10 mm HUB75 socket) facing the back, with its USB-C edge
against the left wall and lined up with a cutout. The panel's ribbon cable plugs into the
2x8 header on the other face, which faces the panel, so the ribbon runs straight across. The board's RESET / UP / DOWN buttons (side-pressed,
on the USB-C edge) are worked by flexible levers cut into the left wall: rooted at the back,
a nub on the inside at button height, a finger pad at the free end, an engraved symbol above.

Run:  python enclosure.py           ->  byteboard_enclosure.stl
      python enclosure.py --test    ->  byteboard_enclosure_testfit.stl (left end of the case)
      python enclosure.py --board   ->  byteboard_board_testfit.stl (board mount + USB-C wall only)
"""

import os

import numpy as np
from manifold3d import CrossSection, JoinType, Manifold

SEG = 64

# Panel (Adafruit 2279 drawing): 191.8 x 95.8, M3 bosses stand 2.7 proud of the frame,
# 15 from the boss tips to the LED face.
PANEL_W, PANEL_H = 191.8, 95.8
PANEL_DEPTH = 15.0
PANEL_SCREWS = [(sx * 87.0, sy * 30.0) for sx in (-1, 1) for sy in (-1, 1)]

CLEAR = 0.5            # gap around the panel on each side
WALL = 3.0
BACK = 3.0             # back plate thickness
GAP = 39.0             # inside back face -> panel boss tips: 12 posts + 1.6 board + ~24 ribbon plug/bend (measured) + ~1
CORNER_R = 4.0
PANEL_SCREW = 20.0      # M3 panel screw length
PANEL_POCKET = BACK + GAP + 5.0 - PANEL_SCREW   # head pocket depth from outside, so the screw goes ~5 mm into the boss

IN_W, IN_H = PANEL_W + 2 * CLEAR, PANEL_H + 2 * CLEAR
OUT_W, OUT_H = IN_W + 2 * WALL, IN_H + 2 * WALL
HEIGHT = BACK + GAP + PANEL_DEPTH + 0.5   # walls finish just proud of the LEDs

# MatrixPortal S3, from Adafruit's EAGLE board file (Adafruit-MatrixPortal-S3-PCB). Board
# frame: u from the USB-C edge, v from the "top" edge, as seen looking at the chip side
# (v = 44.45 - EAGLE y).
PCB_W, PCB_H, PCB_T = 63.5, 44.45, 1.6
PCB_HOLES = [(7.62, 8.89), (7.62, 28.575), (48.26, 8.89), (48.26, 28.575)]   # 2.5 mm plated
USB_V = 36.195         # USB-C centre along the short edge
# Side-pressed TL3330 tact switches: (name, v of centre, u of the plunger tip; < 0 = past the edge)
BUTTONS = [("reset", 6.35, 0.013), ("up", 16.129, -0.495), ("down", 25.908, -0.622)]
BTN_CLEAR = 0.3        # gap between each wall nub and its button at rest
# Engraved icon per button: skip / play / chevrons, star / grid / target, reset
BUTTON_ICONS = {"reset": "reset", "up": "skip", "down": "target"}
PCB_STANDOFF = 12.0    # clears the ~10 mm HUB75 socket on the underside of the board
PCB_POST_D = 5.5       # post diameter; the underside socket starts ~1 mm beyond the right-hand posts
PCB_EDGE_GAP = 1.0     # board edge to inside of left wall (room for the button plungers + nubs)

# Button tabs in the left wall
TAB_W = 6.0            # lever width (along y)
TAB_OFFSET = -1.2      # lever centre relative to its button, shifted away from the USB-C cutout
TAB_SLOT = 0.7         # cut around the lever
TAB_T = 1.2            # lever thickness (wall is thinned from the outside)
TAB_ROOT_Z = BACK + 1.0   # lever joins the wall here, just above the back plate
TAB_TOP_Z = 27.0       # free end, ~11 mm past the buttons for leverage
PAD_LEN = 7.0          # finger pad length at the free end
PAD_PROUD = 0.8        # how far the up/down pads stand out from the wall


def board_to_xy(u, v):
    # Chip side faces the back, so seen from the front the fab print is mirrored top-to-bottom:
    # v runs upwards. (Checked on a test print: chip side up puts the USB-C at y_top - v.)
    x0 = -IN_W / 2 + PCB_EDGE_GAP
    y_bottom = -PCB_H / 2
    return x0 + u, y_bottom + v


def wall_prism(polys_zy, x0, x1):
    """Prism through the left wall: polygons drawn in world (z, y), spanning x0..x1."""
    pts = []
    for poly in polys_zy:
        q = [(-z, y) for z, y in poly]          # rotate((0, 90, 0)) maps 2D x -> world -z
        if sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(q, q[1:] + q[:1])) < 0:
            q = q[::-1]
        pts.append(q)
    return CrossSection(pts).extrude(x1 - x0).rotate((0, 90, 0)).translate((x0, 0, 0))


def xz_prism(pts_xz, y0, y1):
    """Prism along y: polygon drawn in world (x, z), spanning y0..y1."""
    q = list(pts_xz)
    if sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(q, q[1:] + q[:1])) < 0:
        q = q[::-1]
    return CrossSection([q]).extrude(y1 - y0).rotate((90, 0, 0)).translate((0, y1, 0))


def rect_zy(z0, z1, y0, y1):
    return [(z0, y0), (z1, y0), (z1, y1), (z0, y1)]


def _poly(pts):
    q = list(pts)
    if sum(a[0] * b[1] - b[0] * a[1] for a, b in zip(q, q[1:] + q[:1])) < 0:
        q = q[::-1]
    return CrossSection([q])


def _soft(cs, r):
    """Round the outside corners of a shape."""
    return cs.offset(-r, JoinType.Round, quality=SEG).offset(r, JoinType.Round, quality=SEG)


def icon(name):
    """Engraved button icon, ~6.4 mm, centred on 0,0. Drawn as seen on the wall with the case
    hanging: first coordinate towards the front of the case (right), second up. Nothing is
    thinner than ~0.9 mm so it prints cleanly with a 0.4 mm nozzle."""
    sq = lambda w, h, x, y: CrossSection.square((w, h), center=True).translate((x, y))
    if name == "skip":      # next: play triangle against a bar
        return _soft(_poly([(-3.1, 3.0), (-3.1, -3.0), (1.5, 0)]), 0.4) + _soft(sq(1.2, 6.0, 2.5, 0), 0.3)
    if name == "play":
        return _soft(_poly([(-2.3, 3.1), (-2.3, -3.1), (3.1, 0)]), 0.45)
    if name == "chevrons":  # next: two chevrons
        one = _poly([(-1.5, 3.0), (-0.2, 3.0), (2.0, 0), (-0.2, -3.0), (-1.5, -3.0), (0.7, 0)])
        return _soft(one.translate((-1.6, 0)), 0.2) + _soft(one.translate((1.2, 0)), 0.2)
    if name == "star":      # user key: chunky star
        pts = [((3.4 if i % 2 == 0 else 1.7) * np.sin(i * np.pi / 5),
                (3.4 if i % 2 == 0 else 1.7) * np.cos(i * np.pi / 5) - 0.25) for i in range(10)]
        return _soft(_poly(pts), 0.35)
    if name == "grid":      # user key: four tiles (a shortcut / QR-ish mark)
        t = _soft(sq(2.7, 2.7, 0, 0), 0.6)
        return t.translate((-1.75, 1.75)) + t.translate((1.75, 1.75)) + t.translate((-1.75, -1.75)) + t.translate((1.75, -1.75))
    if name == "target":    # user key: dot in a ring
        return CrossSection.circle(3.2, SEG) - CrossSection.circle(2.2, SEG) + CrossSection.circle(1.1, SEG)
    # reset: open ring, clockwise, ending in an arrowhead that sits square on the stroke
    r, w = 2.5, 1.15                       # ring mid radius and stroke width
    head = np.radians(40)                  # ring runs from here anticlockwise round to 310 deg
    a = np.linspace(head, np.radians(310), 40)
    ring = [((r + w / 2) * np.cos(t), (r + w / 2) * np.sin(t)) for t in a]
    ring += [((r - w / 2) * np.cos(t), (r - w / 2) * np.sin(t)) for t in a[::-1]]
    rad = np.array([np.cos(head), np.sin(head)])       # radial direction at the arrow end
    tan = np.array([np.sin(head), -np.cos(head)])      # clockwise direction of travel
    base = r * rad - 0.05 * tan                        # tuck the base just under the stroke end
    tip = [tuple(base + 1.45 * rad), tuple(base - 1.45 * rad), tuple(base + 2.1 * tan)]
    return _poly(ring) + _soft(_poly(tip), 0.2)


def engrave(cs, zc, yc, x0, x1):
    """Cutter for a 2D icon on the left wall, centred at world (z, y), spanning x0..x1."""
    cs = cs.translate((zc, yc)).mirror((1, 0))        # rotate((0, 90, 0)) maps 2D x -> world -z
    return cs.extrude(x1 - x0).rotate((0, 90, 0)).translate((x0, 0, 0))


def rounded_rect(w, h, r):
    return CrossSection.square((w - 2 * r, h - 2 * r), center=True).offset(r, JoinType.Round, quality=SEG)


def cyl(d, h, x=0.0, y=0.0, z=0.0):
    return Manifold.cylinder(h, d / 2, d / 2, SEG).translate((x, y, z))


def box(w, h, d, x, y, z):
    """Box centred on x, y, starting at z."""
    return Manifold.cube((w, h, d), center=False).translate((x - w / 2, y - h / 2, z))


def slot(length, width, depth, x, y, z, along_y=False):
    """Stadium-shaped slot, through depth starting at z."""
    cs = rounded_rect(width if along_y else length, length if along_y else width, width / 2 - 1e-3)
    return cs.extrude(depth).translate((x, y, z))


def build():
    shell = rounded_rect(OUT_W, OUT_H, CORNER_R).extrude(HEIGHT)
    cavity = rounded_rect(IN_W, IN_H, 1.0).extrude(HEIGHT).translate((0, 0, BACK))
    body = shell - cavity

    eps = 0.01

    # Panel standoffs: M3 x 20 from the back, head sunk PANEL_POCKET deep.
    pocket_top = PANEL_POCKET
    for x, y in PANEL_SCREWS:
        body += cyl(10.0, GAP + eps, x, y, BACK - eps)
        body -= cyl(3.4, HEIGHT, x, y, -1)                 # M3 clearance
        body -= cyl(6.5, pocket_top + 1, x, y, -1)         # head pocket from outside

    # MatrixPortal standoffs: M2.5 x 8 screws thread into the plastic; the pilot runs into
    # the back plate, leaving 1.5 mm under it so nothing shows outside.
    for u, v in PCB_HOLES:
        x, y = board_to_xy(u, v)
        body += cyl(PCB_POST_D, PCB_STANDOFF + eps, x, y, BACK - eps)
        body -= cyl(2.2, BACK + PCB_STANDOFF, x, y, 1.5)

    # USB-C cutout in the left wall. The connector sits on the board's chip side, which faces
    # the back, so its centre is ~1.6 mm below the board.
    _, usb_y = board_to_xy(0, USB_V)
    usb_z = BACK + PCB_STANDOFF - 1.6
    cut = rounded_rect(7.5, 13.0, 3.0).extrude(WALL + 2)   # 7.5 becomes depth (z), 13 runs along the wall (y)
    # extruded along z; rotate so it runs along x through the left wall
    cut = cut.rotate((0, 90, 0)).translate((-OUT_W / 2 - 1, usb_y, usb_z))
    body -= cut

    # Button levers: each is a strip of wall cut free at the sides and top, rooted near the
    # back plate (so it prints upwards from solid) and thinned from the outside so it flexes.
    # A nub on its inside sits BTN_CLEAR short of the button; a finger pad at the free end,
    # well past the button, gives leverage. 45-degree undersides keep it printable.
    wall_out, wall_in = -OUT_W / 2, -IN_W / 2
    chip_face = BACK + PCB_STANDOFF          # buttons hang below this face, towards the back
    tab_out = wall_in - TAB_T                # outer face of the thinned lever
    for name, v, tip_u in BUTTONS:
        _, y = board_to_xy(0, v)
        tip_x, _ = board_to_xy(tip_u, v)
        y0, y1 = y + TAB_OFFSET - TAB_W / 2, y + TAB_OFFSET + TAB_W / 2
        slot_polys = [rect_zy(TAB_ROOT_Z, TAB_TOP_Z + TAB_SLOT, y0 - TAB_SLOT, y0),
                      rect_zy(TAB_ROOT_Z, TAB_TOP_Z + TAB_SLOT, y1, y1 + TAB_SLOT),
                      rect_zy(TAB_TOP_Z, TAB_TOP_Z + TAB_SLOT, y0 - TAB_SLOT, y1 + TAB_SLOT)]
        body -= wall_prism(slot_polys, wall_out - 1, wall_in + 1)
        body -= wall_prism([rect_zy(TAB_ROOT_Z, TAB_TOP_Z + TAB_SLOT, y0 - TAB_SLOT, y1 + TAB_SLOT)],
                           wall_out - 1, tab_out)
        # finger pad: proud of the wall, except reset which stays flush
        pad_x = wall_out - (0.0 if name == "reset" else PAD_PROUD)
        d = tab_out - pad_x
        body += xz_prism([(tab_out + 0.01, TAB_TOP_Z - PAD_LEN - d), (pad_x, TAB_TOP_Z - PAD_LEN),
                          (pad_x, TAB_TOP_Z), (tab_out + 0.01, TAB_TOP_Z)], y0, y1)
        # nub
        nub_x = tip_x - BTN_CLEAR
        n = nub_x - wall_in
        body += xz_prism([(wall_in - 0.01, chip_face - 3.0 - n), (nub_x, chip_face - 3.0),
                          (nub_x, chip_face + 0.5), (wall_in - 0.01, chip_face + 0.5)], y - 1.5, y + 1.5)
        body -= engrave(icon(BUTTON_ICONS[name]), TAB_TOP_Z + TAB_SLOT + 4.6, y + TAB_OFFSET, wall_out - 1, wall_out + 0.6)

    # Ventilation slots in the back, clear of the board and the hanging holes.
    for i in range(7):
        x = -10 + i * 12
        body -= slot(40, 4, BACK + 2, x, -6, -1, along_y=True)

    # Keyhole hangers (screw head <= 7.5 mm, shank <= 4 mm), screw slides to the top.
    for x in (-40, 40):
        y = 30
        body -= cyl(8.0, BACK + 2, x, y, -1)
        body -= slot(10, 4.2, BACK + 2, x, y + 5, -1, along_y=True)

    return body


def to_stl(m, path):
    mesh = m.to_mesh()
    v = np.asarray(mesh.vert_properties)[:, :3]
    f = np.asarray(mesh.tri_verts)
    tri = v[f]
    n = np.cross(tri[:, 1] - tri[:, 0], tri[:, 2] - tri[:, 0])
    n /= np.linalg.norm(n, axis=1, keepdims=True) + 1e-12
    data = np.zeros(len(f), dtype=[("n", "<f4", 3), ("v", "<f4", (3, 3)), ("a", "<u2")])
    data["n"], data["v"] = n, tri
    with open(path, "wb") as fh:
        fh.write(b"ByteBoard enclosure".ljust(80, b" "))
        fh.write(np.uint32(len(f)).tobytes())
        fh.write(data.tobytes())


TEST_CUT_X = -26.0     # test-fit piece keeps everything left of this (board, USB-C, 2 panel screws)


def build_test_piece():
    """Left end of the full enclosure, unchanged, for checking fit before the full print."""
    keep = Manifold.cube((TEST_CUT_X + OUT_W / 2 + 1, OUT_H + 2, HEIGHT + 2)).translate((-OUT_W / 2 - 1, -OUT_H / 2 - 1, -1))
    return build() ^ keep


def build_board_piece():
    """Just the board mount: a patch of back plate, the 4 posts and the USB-C / button wall."""
    x_hi = board_to_xy(PCB_W, 0)[0] + 4
    keep = Manifold.cube((x_hi + OUT_W / 2 + 1, PCB_H + 4, TAB_TOP_Z + 10))
    keep = keep.translate((-OUT_W / 2 - 1, -PCB_H / 2 - 2, -0.001))
    return build() ^ keep


def report(body, out):
    to_stl(body, out)
    lo, hi = body.bounding_box()[:3], body.bounding_box()[3:]
    print(f"wrote {out}")
    print("size: %.1f x %.1f x %.1f mm" % tuple(h - l for l, h in zip(lo, hi)))
    print("volume: %.0f cm^3, genus %d, valid=%s" % (body.volume() / 1000, body.genus(), body.status()))


if __name__ == "__main__":
    import sys

    here = os.path.dirname(os.path.abspath(__file__))
    if "--board" in sys.argv:
        report(build_board_piece(), os.path.join(here, "byteboard_board_testfit.stl"))
    elif "--test" in sys.argv:
        report(build_test_piece(), os.path.join(here, "byteboard_enclosure_testfit.stl"))
    else:
        report(build(), os.path.join(here, "byteboard_enclosure.stl"))
