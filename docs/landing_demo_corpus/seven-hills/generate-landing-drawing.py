"""Draws one sheet of the Seven Hills sample as a PDF, for the landing page's
comments chapter, and renders the part of it the landing page shows.

Run from the repository root:

    python docs/landing_demo_corpus/seven-hills/generate-landing-drawing.py

The sample's drawings are title-block records in Markdown (A-101 says what
the sheet shows, its scale and its revisions); nothing in the sample was
drawn. This script draws A-101 Rev D, the ground floor plans of townhouses
1 to 6, from those records: the rooms A-101 and the area schedule A-SCH-01
list, Townhouse 1's bedroom and accessible bathroom at entry level
(ACC-001), separating walls tagged by type (S-001's wording), the site's
levels near RL 47.9 at the street (the level survey), and A-101's title
block, notes and revisions. Every dimension and level on the sheet is this
script's, so a comment on the landing page can only quote what is drawn.

It writes:

    landing-cut/9-drawing-markup/A-101 Ground floor plans townhouses 1 to 6 Rev D.pdf
    web/src/landing/markup.webp   the viewer's zoomed view of Townhouse 1
    web/src/landing/markup.json   that view's size and the drawn features
                                  the landing page marks, in its points

Needs PyMuPDF and Pillow. Everything is invented: the firm, the people, the
project and every figure.
"""

from __future__ import annotations

import io
import json
from pathlib import Path

import pymupdf
from PIL import Image

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
PDF_OUT = HERE / "landing-cut" / "9-drawing-markup" / "A-101 Ground floor plans townhouses 1 to 6 Rev D.pdf"
WEBP_OUT = REPO / "web" / "src" / "landing" / "markup.webp"
JSON_OUT = REPO / "web" / "src" / "landing" / "markup.json"

# A1 landscape, in points; 1:100, so a metre is 10 mm on the sheet.
W, H = 2383.94, 1683.78
S = 72 / 25.4 * 10
YF = 1000.0  # the page y of the front walls
X0 = 240.0   # the page x of Townhouse 6's outer wall

INK = (0.12, 0.12, 0.12)
WALL = (0.22, 0.22, 0.22)
PARTY = (0.72, 0.72, 0.72)
FAINT = (0.55, 0.55, 0.55)
DEPTH = 13.2   # front wall to rear wall, every townhouse
GARAGE_W = 3.3
FFL = "47.550"
PATH_RL = "47.380"

# Left to right on the sheet: Townhouse 1, the adaptable one, is at the
# east end, so the sheet's clear field beside it is where comments go.
UNITS = [(6, 7.2), (5, 6.0), (4, 6.0), (3, 6.0), (2, 6.0), (1, 9.0)]


class Sheet:
    def __init__(self, page: pymupdf.Page):
        self.page = page
        self.shape = page.new_shape()

    # ---- primitives in page points ----
    def rect(self, r, colour=INK, fill=None, width=0.5, dashes=None):
        self.shape.draw_rect(pymupdf.Rect(*r))
        self.shape.finish(color=colour, fill=fill, width=width, dashes=dashes)

    def line(self, a, b, colour=INK, width=0.5, dashes=None):
        self.shape.draw_line(pymupdf.Point(*a), pymupdf.Point(*b))
        self.shape.finish(color=colour, width=width, dashes=dashes)

    def poly(self, pts, colour=INK, fill=None, width=0.5, closed=True):
        self.shape.draw_polyline([pymupdf.Point(*p) for p in pts])
        self.shape.finish(color=colour, fill=fill, width=width, closePath=closed)

    def oval(self, r, colour=INK, width=0.5, fill=None):
        self.shape.draw_oval(pymupdf.Rect(*r))
        self.shape.finish(color=colour, width=width, fill=fill)

    def bezier(self, a, c1, c2, b, colour=INK, width=0.4):
        self.shape.draw_bezier(*(pymupdf.Point(*p) for p in (a, c1, c2, b)))
        self.shape.finish(color=colour, width=width)

    def text(self, at, words, size=7.0, colour=INK, font="helv", align="left"):
        w = pymupdf.get_text_length(words, fontname=font, fontsize=size)
        x = at[0] - (w / 2 if align == "centre" else w if align == "right" else 0)
        self.shape.insert_text(pymupdf.Point(x, at[1]), words, fontsize=size, fontname=font, color=colour)

    def commit(self):
        self.shape.commit()
        self.shape = self.page.new_shape()


class Unit:
    """One townhouse, in metres: x from its west party wall, y from its front wall towards the rear."""

    def __init__(self, sheet: Sheet, number: int, left: float, width: float):
        self.s, self.n, self.left, self.w = sheet, number, left, width

    def p(self, x, y):
        return (self.left + x * S, YF - y * S)

    def wall_h(self, y, x1, x2, t, gaps=(), fill=WALL):
        edges = [x1] + [v for g in sorted(gaps) for v in g] + [x2]
        for a, b in zip(edges[0::2], edges[1::2]):
            if b > a:
                (px1, py1), (px2, py2) = self.p(a, y + t / 2), self.p(b, y - t / 2)
                self.s.rect((px1, py1, px2, py2), colour=INK, fill=fill, width=0.3)

    def wall_v(self, x, y1, y2, t, gaps=(), fill=WALL):
        edges = [y1] + [v for g in sorted(gaps) for v in g] + [y2]
        for a, b in zip(edges[0::2], edges[1::2]):
            if b > a:
                (px1, py1), (px2, py2) = self.p(x - t / 2, b), self.p(x + t / 2, a)
                self.s.rect((px1, py1, px2, py2), colour=INK, fill=fill, width=0.3)

    def door(self, hinge, open_end, closed_end):
        """A leaf drawn open at 90 degrees and its swing back to the far jamb."""
        h, a, b = self.p(*hinge), self.p(*open_end), self.p(*closed_end)
        self.s.line(h, a, width=0.6)
        k = 0.5523
        c1 = (a[0] + k * (b[0] - h[0]), a[1] + k * (b[1] - h[1]))
        c2 = (b[0] + k * (a[0] - h[0]), b[1] + k * (a[1] - h[1]))
        self.s.bezier(a, c1, c2, b, width=0.35)

    def window_h(self, y, x1, x2, t):
        (a, b), (c, d) = self.p(x1, y + t / 2), self.p(x2, y - t / 2)
        self.s.rect((a, b, c, d), width=0.35)
        self.s.line(self.p(x1, y), self.p(x2, y), width=0.35)

    def window_v(self, x, y1, y2, t):
        (a, b), (c, d) = self.p(x - t / 2, y2), self.p(x + t / 2, y1)
        self.s.rect((a, b, c, d), width=0.35)
        self.s.line(self.p(x, y1), self.p(x, y2), width=0.35)

    def box(self, x1, y1, x2, y2, **kw):
        (a, b), (c, d) = self.p(x1, y2), self.p(x2, y1)
        self.s.rect((a, b, c, d), **kw)

    def label(self, x, y, name, dims=None, size=9.5):
        px, py = self.p(x, y)
        self.s.text((px, py), name, size=size, align="centre")
        if dims:
            self.s.text((px, py + 9), dims, size=6.5, colour=FAINT, align="centre")

    def level(self, x, y, words):
        px, py = self.p(x, y)
        r = 3.2
        self.s.oval((px - r, py - r, px + r, py + r), width=0.4)
        self.s.poly([(px - r, py), (px, py - r), (px, py), (px + r, py), (px, py + r), (px, py)], fill=INK, width=0.1)
        self.s.text((px + 6, py + 2.4), words, size=6.8)

    def wc(self, x, y, facing_up=True):
        # A cistern against the wall, the pan in front of it.
        sgn = 1 if facing_up else -1
        self.box(x - 0.2, y, x + 0.2, y + sgn * 0.18, width=0.4)
        cx, cy = self.p(x, y + sgn * 0.45)
        self.s.oval((cx - 0.18 * S, cy - 0.26 * S, cx + 0.18 * S, cy + 0.26 * S), width=0.4)

    def basin(self, x, y, facing_up=True):
        sgn = 1 if facing_up else -1
        self.box(x - 0.25, y, x + 0.25, y + sgn * 0.42, width=0.4)
        cx, cy = self.p(x, y + sgn * 0.22)
        self.s.oval((cx - 0.16 * S, cy - 0.11 * S, cx + 0.16 * S, cy + 0.11 * S), width=0.35)

    def stair(self, x1, y1, x2, y2):
        self.box(x1, y1, x2, y2, width=0.45)
        y = y1 + 0.25
        while y < y2 - 0.01:
            self.s.line(self.p(x1, y), self.p(x2, y), width=0.3)
            y += 0.25
        mid = (x1 + x2) / 2
        self.s.line(self.p(mid, y1 + 0.3), self.p(mid, y2 - 0.4), width=0.4)
        tip = self.p(mid, y2 - 0.2)
        a, b = self.p(mid - 0.12, y2 - 0.45), self.p(mid + 0.12, y2 - 0.45)
        self.s.poly([tip, a, b], fill=INK, width=0.2)
        px, py = self.p(mid, y1 + 0.55)
        self.s.text((px, py), "UP", size=6, align="centre")

    def car(self, x1, x2):
        cx = (x1 + x2) / 2
        self.box(cx - 0.9, 0.7, cx + 0.9, 5.3, colour=FAINT, width=0.4, dashes="[3 2] 0")

    # ---- the townhouse ----
    def draw(self):
        w, d = self.w, DEPTH
        adapt = self.n == 1
        core = 6.0 if adapt else w   # the entry, hall, powder and laundry run to here
        # Front wall: the garage door, the front door and, on Townhouse 1, bedroom 4's window.
        front_door = (4.2, 5.07) if adapt else (3.7, 4.57)
        gaps = [(0.3, 3.0), front_door]
        if adapt:
            gaps.append((6.8, 8.3))
        self.wall_h(0, 0, w, 0.25, gaps)
        self.box(0.3, -0.06, 3.0, 0.06, colour=INK, width=0.4, dashes="[4 2] 0")  # panel lift door
        hinge = (front_door[0], 0.125)
        self.door(hinge, (front_door[0], 0.125 + 0.87), (front_door[1], 0.125))
        if adapt:
            self.window_h(0, 6.8, 8.3, 0.25)
        # Rear wall: sliding door and window to the courtyard.
        self.wall_h(d, 0, w, 0.25, [(0.9, 3.9), (4.6, w - 0.7)])
        self.box(0.9, d - 0.06, 3.9, d + 0.06, width=0.4)
        self.s.line(self.p(2.4, d - 0.06), self.p(2.4, d + 0.06), width=0.4)
        self.window_h(d, 4.6, w - 0.7, 0.25)

        # Garage, with its door into the hall.
        self.wall_v(GARAGE_W, 0.125, 6.0, 0.09, [(4.3, 5.12)])
        self.door((GARAGE_W, 5.12), (GARAGE_W + 0.82, 5.12), (GARAGE_W, 4.3))
        self.wall_h(6.0, 0.125, GARAGE_W, 0.09)
        self.car(0.125, GARAGE_W)
        self.label(GARAGE_W / 2, 3.0, "GARAGE", "3300 x 6000")

        # Entry and hall; powder and laundry off the hall.
        self.wall_h(1.8, 4.7, core, 0.09)
        self.wall_v(4.7, 1.8, 5.0, 0.09, [(2.2, 2.92), (3.85, 4.67)])
        self.door((4.7, 2.92), (4.7 + 0.72, 2.92), (4.7, 2.2))
        self.door((4.7, 4.67), (4.7 + 0.82, 4.67), (4.7, 3.85))
        self.wall_h(3.4, 4.7, core, 0.09)
        self.wall_h(5.0, 4.7, core, 0.09)
        self.wc((4.7 + core) / 2 + 0.15, 1.85, facing_up=True)
        self.box(core - 0.75, 3.45, core - 0.05, 4.05, width=0.4)  # laundry tub
        self.label((4.7 + core) / 2, 3.05, "PDR", size=7)
        self.label((4.7 + core) / 2, 4.72, "LDRY", size=7)
        self.label(4.0, 3.3, "ENTRY")
        self.level(3.5, 1.4, f"FFL {FFL}")

        # Kitchen, stair and the living room at the rear.
        stair_x = core - 1.0
        self.stair(stair_x, 6.0, core, 9.6)
        self.box(0.125, 6.0, GARAGE_W, 6.6, width=0.45)  # bench against the garage wall
        sx, sy = self.p(1.7, 6.3)
        self.s.rect((sx - 0.3 * S, sy - 0.18 * S, sx + 0.3 * S, sy + 0.18 * S), width=0.35)
        self.box(0.9, 7.6, 3.6, 8.5, width=0.45)  # island
        self.box(stair_x - 0.75, 6.05, stair_x - 0.05, 6.75, width=0.4)  # fridge
        self.label(2.25, 7.15, "KITCHEN")
        self.label(w / 2, 11.4, "LIVING / DINING" if not adapt else "LIVING")
        if adapt:
            # Bedroom 4 and the accessible bathroom at entry level, then dining.
            self.wall_v(6.0, 0.125, 6.0, 0.09, [(0.5, 1.37), (5.05, 5.92)])
            self.door((6.0, 1.37), (6.0 + 0.87, 1.37), (6.0, 0.5))
            self.door((6.0, 5.92), (6.0 + 0.87, 5.92), (6.0, 5.05))
            self.wall_h(3.6, 6.0, w, 0.09)
            self.wall_h(6.0, 6.0, w, 0.09)
            self.box(6.3, 2.95, 8.2, 3.55, width=0.4, dashes="[3 2] 0")  # robe
            self.label(7.5, 1.9, "BED 4", "3000 x 3600")
            px, py = self.p(7.25, 3.15)
            self.s.text((px, py + 2), "ROBE", size=5.5, colour=FAINT, align="centre")
            # Accessible bathroom: hobless shower, WC and basin, grab rail.
            self.box(7.7, 4.75, 8.85, 5.9, width=0.4, dashes="[3 2] 0")
            dx, dy = self.p(8.27, 5.32)
            self.s.oval((dx - 2, dy - 2, dx + 2, dy + 2), width=0.4)
            self.wc(6.65, 3.65, facing_up=True)
            self.basin(7.65, 3.65, facing_up=True)
            self.s.line(self.p(6.2, 3.75), self.p(6.2, 4.6), width=1.2)
            self.label(6.9, 4.62, "ACC. BATH", size=7.5)
            self.label(7.5, 8.0, "DINING")
            self.window_v(w, 1.0, 2.6, 0.25)
            self.window_v(w, 4.35, 5.05, 0.25)
            self.window_v(w, 6.8, 8.9, 0.25)
        # The townhouse's number in the courtyard.
        px, py = self.p(w / 2, d + 2.6)
        self.s.text((px, py), f"TOWNHOUSE {self.n}", size=13, font="hebo", align="centre")
        self.s.text((px, py + 13), "PRIVATE OPEN SPACE", size=6.5, colour=FAINT, align="centre")


def draw_sheet(page: pymupdf.Page) -> dict:
    s = Sheet(page)
    m = 28.0
    s.rect((m, m, W - m, H - m), width=1.2)
    tb_left = W - m - 425
    s.line((tb_left, m), (tb_left, H - m), width=1.0)

    lefts = []
    x = X0
    for n, w in UNITS:
        lefts.append((n, x, w))
        x += w * S
    east = x
    units = [Unit(s, n, left, w) for n, left, w in lefts]

    # Separating walls between townhouses, tagged SW1; outer walls at each end.
    for u in units:
        u.draw()
    for i, u in enumerate(units):
        u.wall_v(0, 0.125, DEPTH - 0.125, 0.25, fill=PARTY if i > 0 else WALL)
        if i > 0:
            px, py = u.p(0, 10.0)
            s.rect((px - 9, py - 5, px + 9, py + 5), fill=(1, 1, 1), width=0.4)
            s.text((px, py + 2.3), "SW1", size=5.8, align="centre")
    last = units[-1]
    last.wall_v(last.w, 0.125, DEPTH - 0.125, 0.25, [(1.0, 2.6), (4.35, 5.05), (6.8, 8.9)])

    # Courtyard fences, the side boundary and the common driveway.
    yr = YF - (DEPTH + 7.0) * S
    s.line((X0, yr), (east, yr), width=0.6, dashes="[6 2 1 2] 0")
    for u in units + [None]:
        xx = u.left if u else east
        s.line((xx, YF - DEPTH * S), (xx, yr), width=0.5)
    boundary = east + 1.5 * S
    s.line((boundary, yr - 20), (boundary, YF + 7.4 * S), width=0.8, dashes="[12 3 2 3] 0")
    bx, by = boundary + 6, YF - 15.5 * S
    s.text((bx, by), "SIDE BOUNDARY", size=6.5, colour=FAINT)
    # Paths from each front door to the driveway, and the driveway's edge.
    for u in units:
        door = (4.2, 5.07) if u.n == 1 else (3.7, 4.57)
        u.box(door[0] - 0.2, -0.8, door[1] + 0.25, 0, colour=FAINT, width=0.35)
    path_unit = units[-1]
    path_unit.level(5.55, -0.45, f"PATH RL {PATH_RL}")
    for u in units[:-1]:
        u.level(4.85, -0.45, f"RL {PATH_RL}")
    s.line((X0, YF + 0.8 * S), (east, YF + 0.8 * S), width=0.5)
    s.line((X0, YF + 6.8 * S), (east, YF + 6.8 * S), width=0.5)
    s.line((X0, YF + 3.8 * S), (east, YF + 3.8 * S), colour=FAINT, width=0.4, dashes="[10 6] 0")
    s.text(((X0 + east) / 2 - 140, YF + 5.6 * S), "COMMON DRIVEWAY", size=9.5, colour=FAINT, align="centre")

    # Widths along the front, and the side setback.
    yd = YF + 2.0 * S
    s.line((X0, yd), (boundary, yd), width=0.35)
    for xx in [u.left for u in units] + [east, boundary]:
        s.line((xx, yd - 5), (xx, yd + 5), width=0.35)
        s.line((xx - 3, yd + 3), (xx + 3, yd - 3), width=0.7)
    for u in units:
        s.text((u.left + u.w * S / 2, yd - 3), f"{int(u.w * 1000)}", size=6.8, align="centre")
    s.text(((east + boundary) / 2, yd - 3), "1500", size=6.8, align="centre")
    # Depth at the west end.
    xd = X0 - 1.4 * S
    s.line((xd, YF), (xd, YF - DEPTH * S), width=0.35)
    for yy in (YF, YF - DEPTH * S):
        s.line((xd - 5, yy), (xd + 5, yy), width=0.35)
        s.line((xd - 3, yy + 3), (xd + 3, yy - 3), width=0.7)
    s.page.insert_text(pymupdf.Point(xd - 3, YF - DEPTH * S / 2 + 12), "13200", fontsize=6.8, fontname="helv", rotate=90)

    # The plan's title and scale bar.
    ty = YF + 10.5 * S
    s.text((X0, ty), "GROUND FLOOR PLAN  -  TOWNHOUSES 1 TO 6", size=14, font="hebo")
    s.text((X0, ty + 16), "SCALE 1:100", size=8)
    for i in range(5):
        a = X0 + 70 + i * S
        s.rect((a, ty + 8, a + S, ty + 13), fill=INK if i % 2 == 0 else None, width=0.4)
    s.text((X0 + 70 + 5 * S + 5, ty + 13), "5 m", size=7)

    # North point.
    nx, ny = tb_left - 120, 140
    s.oval((nx - 22, ny - 22, nx + 22, ny + 22), width=0.6)
    s.poly([(nx, ny - 30), (nx - 8, ny + 10), (nx, ny + 4), (nx + 8, ny + 10)], fill=INK, width=0.3)
    s.text((nx, ny - 34), "N", size=9, font="hebo", align="centre")

    # Legend and notes at the foot of the drawing field.
    ly = H - 260
    s.text((X0, ly), "LEGEND", size=8, font="hebo")
    s.rect((X0, ly + 10, X0 + 30, ly + 18), fill=PARTY, width=0.4)
    s.text((X0 + 40, ly + 17), "SW1  Twin timber stud fire and sound rated separating wall, FRL 60/60/60,", size=7)
    s.text((X0 + 40, ly + 27), "carried to the underside of the roof sheeting", size=7)
    s.rect((X0, ly + 36, X0 + 30, ly + 44), fill=WALL, width=0.4)
    s.text((X0 + 40, ly + 43), "Brick veneer external wall and internal stud wall", size=7)
    s.oval((X0 + 12, ly + 52, X0 + 18, ly + 58), width=0.4)
    s.text((X0 + 40, ly + 58), "Level, metres AHD", size=7)
    s.text((X0 + 560, ly), "NOTES", size=8, font="hebo")
    notes = [
        "1. Do not scale from this drawing. Use written dimensions.",
        "2. Read with the other consultants' drawings and the outline specification SP-001.",
        "3. All work to the National Construction Code 2022 and the conditions of consent DA/2025/0733.",
    ]
    for i, n in enumerate(notes):
        s.text((X0 + 560, ly + 17 + i * 11), n, size=7)

    # Title block.
    tx = tb_left + 18
    s.text((tx, 70), "AXIS STUDIO", size=20, font="hebo")
    s.text((tx, 86), "Axis Studio Pty Ltd  ABN 19 105 263 881", size=7)
    s.text((tx, 96), "Studio 3, 18 Railway Parade, Blacktown NSW 2148", size=7)
    s.text((tx, 106), "02 9831 4470", size=7)
    rows = [
        ("PROJECT", ["11 townhouses and Torrens subdivision", "14-18 Wianamatta Avenue, Seven Hills NSW 2147"]),
        ("CLIENT", ["Wianamatta Developments Pty Ltd"]),
        ("DRAWING", ["Ground floor plans, townhouses 1 to 6"]),
    ]
    y = 150
    for head, lines in rows:
        s.line((tb_left, y - 16), (W - m, y - 16), width=0.5)
        s.text((tx, y), head, size=6.5, colour=FAINT)
        for i, l in enumerate(lines):
            s.text((tx, y + 14 + i * 12), l, size=9.5 if head == "DRAWING" else 8)
        y += 30 + 12 * len(lines)
    s.line((tb_left, H - 330), (W - m, H - 330), width=0.5)
    s.text((tx, H - 312), "REVISIONS", size=6.5, colour=FAINT)
    revs = [("A", "14.07.2025", "Issued for coordination"), ("B", "22.09.2025", "Issued for the development application"),
            ("C", "12.12.2025", "Issued for tender"), ("D", "30.01.2026", "For construction")]
    for i, (r, d, what) in enumerate(revs):
        yy = H - 296 + i * 12
        s.text((tx, yy), r, size=7.5)
        s.text((tx + 20, yy), d, size=7.5)
        s.text((tx + 80, yy), what, size=7.5)
    s.line((tb_left, H - 230), (W - m, H - 230), width=0.5)
    cells = [("SCALE", "1:100 @ A1"), ("DATE", "30.01.2026"), ("STATUS", "FOR CONSTRUCTION"), ("DRAWN", "MC")]
    for i, (head, val) in enumerate(cells):
        cx = tx + (i % 2) * 200
        cy = H - 212 + (i // 2) * 36
        s.text((cx, cy), head, size=6.5, colour=FAINT)
        s.text((cx, cy + 14), val, size=9)
    s.line((tb_left, H - 140), (W - m, H - 140), width=0.5)
    s.text((tx, H - 122), "DRAWING NO.", size=6.5, colour=FAINT)
    s.text((tx + 260, H - 122), "REV", size=6.5, colour=FAINT)
    s.text((tx, H - 70), "A-101", size=40, font="hebo")
    s.text((tx + 260, H - 70), "D", size=40, font="hebo")
    s.commit()

    # What the landing page marks, in page points.
    t1 = units[-1]
    def pt(x, y):
        return t1.p(x, y)
    return {
        "bath": [*pt(6.0, 6.0), *pt(9.0, 3.6)],            # x1 y1 x2 y2 (top left, bottom right)
        "entry": [*pt(3.3, 1.75), *pt(8.05, -0.75)],        # the entry's floor level, the front door and the path's level
        "garageDoor": list(pt(1.65, -0.1)),
        "boundary": boundary,
        "east": east,
        "t1": [t1.left, t1.left + t1.w * S],
        "front": YF,
        "metre": S,
    }


def main() -> None:
    doc = pymupdf.open()
    page = doc.new_page(width=W, height=H)
    marks = draw_sheet(page)
    doc.set_metadata({
        "title": "A-101 Ground floor plans, townhouses 1 to 6, Rev D",
        "author": "Axis Studio Pty Ltd",
        "subject": "11 townhouses and Torrens subdivision, 14-18 Wianamatta Avenue, Seven Hills NSW 2147",
        "creator": "generate-landing-drawing.py (Seven Hills sample; invented)",
    })
    PDF_OUT.parent.mkdir(parents=True, exist_ok=True)
    doc.save(PDF_OUT, garbage=4, deflate=True)

    # The viewer zoomed on Townhouse 1: part of Townhouse 2, the whole of
    # Townhouse 1 front to rear, the side setback and the clear field east
    # of the boundary, where the comments sit.
    t1_left = marks["t1"][0]
    clip = pymupdf.Rect(t1_left - 3.6 * S, YF - 14.0 * S, t1_left + 17.4 * S, YF + 4.8 * S)
    zoom = 3
    pix = page.get_pixmap(matrix=pymupdf.Matrix(zoom, zoom), clip=clip, alpha=False)
    img = Image.open(io.BytesIO(pix.tobytes("png")))
    WEBP_OUT.parent.mkdir(parents=True, exist_ok=True)
    img.save(WEBP_OUT, "WEBP", quality=82, method=6)

    def local(x, y):
        return [round(x - clip.x0, 2), round(y - clip.y0, 2)]

    out = {
        "width": pix.width,
        "height": pix.height,
        "view": [round(clip.width, 2), round(clip.height, 2)],
        "metre": round(S, 4),
        "bath": local(*marks["bath"][:2]) + local(*marks["bath"][2:]),
        "entry": local(*marks["entry"][:2]) + local(*marks["entry"][2:]),
        "garageDoor": local(*marks["garageDoor"]),
        "boundary": round(marks["boundary"] - clip.x0, 2),
    }
    JSON_OUT.write_text(json.dumps(out, indent=2) + "\n", encoding="utf-8", newline="\n")
    print(f"{PDF_OUT.relative_to(REPO)}\n{WEBP_OUT.relative_to(REPO)} {pix.width}x{pix.height} {WEBP_OUT.stat().st_size} bytes\n{json.dumps(out)}")


if __name__ == "__main__":
    main()
