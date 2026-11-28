"""A minimal text-only PDF writer for the tender simulation (stdlib only).

The firm's link takes PDF, Word and Excel only, and each synthetic tender is
authored as markdown, so the harness renders it at lodgement. This writes
what a word processor's "Save as PDF" of a plain letter would hold: real
text (Helvetica, WinAnsi), headings in bold, tables as positioned cells on
one line per row, page breaks. No images, no compression, so the server's
own text extraction reads it as a firm's PDF.

    from pdfmini import markdown_to_pdf
    data = markdown_to_pdf(markdown_text)
"""
import re

PAGE_W, PAGE_H = 595.0, 842.0  # A4 in points
MARGIN = 56.0
LEADING = 1.35

# Approximate Helvetica advance widths (per 1000 em) for wrapping and
# column widths; exact metrics do not matter for reading.
_NARROW = set("iljtfI.,;:'!|()[] ")
_WIDE = set("mwMW@%")


def text_width(s: str, size: float, bold: bool = False) -> float:
    w = 0.0
    for ch in s:
        if ch in _NARROW:
            w += 280
        elif ch in _WIDE:
            w += 830
        elif ch.isupper() or ch in "&$#":
            w += 660
        elif ch.isdigit():
            w += 556
        else:
            w += 520
    return w * size / 1000 * (1.06 if bold else 1.0)


def _encode(s: str) -> bytes:
    b = s.encode("cp1252", "replace")
    return b.replace(b"\\", b"\\\\").replace(b"(", b"\\(").replace(b")", b"\\)")


def _inline(s: str) -> str:
    """Markdown emphasis and code marks off; the words stay."""
    s = re.sub(r"\*\*(.+?)\*\*", r"\1", s)
    s = re.sub(r"(?<!\w)\*(.+?)\*(?!\w)", r"\1", s)
    s = re.sub(r"`([^`]*)`", r"\1", s)
    s = re.sub(r"\[([^\]]+)\]\([^)]*\)", r"\1", s)
    return s


def _wrap(s: str, size: float, width: float, bold=False):
    words, lines, cur = s.split(), [], ""
    for w in words:
        trial = (cur + " " + w).strip()
        if cur and text_width(trial, size, bold) > width:
            lines.append(cur)
            cur = w
        else:
            cur = trial
    if cur or not lines:
        lines.append(cur)
    return lines


class _Pages:
    def __init__(self):
        self.pages = []
        self.ops = []
        self.y = PAGE_H - MARGIN
        self.new_page()

    def new_page(self):
        if self.ops:
            self.pages.append(self.ops)
        self.ops = []
        self.y = PAGE_H - MARGIN

    def need(self, h):
        if self.y - h < MARGIN:
            self.new_page()

    def text(self, x, s, size, bold=False):
        font = "F2" if bold else "F1"
        self.ops.append(b"BT /%s %.1f Tf %.2f %.2f Td (%s) Tj ET" % (font.encode(), size, x, self.y, _encode(s)))

    def line(self, s, size=10.0, bold=False, indent=0.0, gap_after=0.0):
        width = PAGE_W - 2 * MARGIN - indent
        for part in _wrap(s, size, width, bold):
            self.need(size * LEADING)
            self.y -= size * LEADING
            self.text(MARGIN + indent, part, size, bold)
        self.y -= gap_after

    def table(self, rows, size=9.0):
        if not rows:
            return
        n = max(len(r) for r in rows)
        rows = [r + [""] * (n - len(r)) for r in rows]
        avail = PAGE_W - 2 * MARGIN
        natural = [max(text_width(r[i], size, True) for r in rows) + 10 for i in range(n)]
        # Columns after the first are usually figures: keep them natural and
        # give the first (the description) what is left, wrapped.
        rest = sum(natural[1:])
        first = max(avail - rest, avail * 0.35)
        widths = [first] + [min(w, (avail - first) / max(n - 1, 1)) if rest > avail - first else w for w in natural[1:]]
        for ri, r in enumerate(rows):
            bold = ri == 0 or r[0].startswith("**") or any(c.startswith("**") for c in r)
            cells = [_inline(c) for c in r]
            wrapped = [_wrap(c, size, widths[i] - 8, bold) for i, c in enumerate(cells)]
            height = max(len(w) for w in wrapped)
            self.need(height * size * LEADING + 2)
            top = self.y
            x = MARGIN
            for i, lines in enumerate(wrapped):
                self.y = top
                for part in lines:
                    self.y -= size * LEADING
                    # Figures right-aligned in their column, as a firm's table prints them.
                    if i > 0 and re.fullmatch(r"[-$\d,.()%\s]+|Nil|N/?A|Included|Excluded", part.strip() or "x"):
                        tx = x + widths[i] - 8 - text_width(part, size, bold)
                    else:
                        tx = x
                    self.text(tx, part, size, bold)
                x += widths[i]
            self.y = top - height * size * LEADING - 2

    def done(self):
        if self.ops:
            self.pages.append(self.ops)
        return self.pages


def markdown_to_pdf(md: str, title: str = "") -> bytes:
    p = _Pages()
    lines = md.replace("\r\n", "\n").split("\n")
    i = 0
    while i < len(lines):
        raw = lines[i].rstrip()
        if raw.startswith("|"):
            block = []
            while i < len(lines) and lines[i].strip().startswith("|"):
                cells = [c.strip() for c in lines[i].strip().strip("|").split("|")]
                if not all(re.fullmatch(r":?-{2,}:?", c) for c in cells if c):
                    block.append(cells)
                i += 1
            p.y -= 3
            p.table(block)
            p.y -= 6
            continue
        i += 1
        if not raw.strip():
            p.y -= 5
            continue
        m = re.match(r"(#{1,6})\s+(.*)", raw)
        if m:
            level = len(m.group(1))
            size = {1: 16, 2: 12.5, 3: 11}.get(level, 10.5)
            p.y -= 6
            p.line(_inline(m.group(2)), size, True, gap_after=2)
            continue
        m = re.match(r"\s*[-*]\s+(.*)", raw)
        if m:
            p.line("• " + _inline(m.group(1)), 10, indent=10)
            continue
        m = re.match(r"\s*(\d+)[.)]\s+(.*)", raw)
        if m:
            p.line(f"{m.group(1)}. " + _inline(m.group(2)), 10, indent=10)
            continue
        p.line(_inline(raw), 10)
    return _assemble(p.done(), title)


def _assemble(pages, title: str) -> bytes:
    objs = []  # index 0 is object 1

    def add(body: bytes) -> int:
        objs.append(body)
        return len(objs)

    font1 = add(b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
    font2 = add(b"<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")
    pages_id = len(objs) + 1 + 2 * len(pages)  # after every page and its content
    kids = []
    for ops in pages:
        stream = b"\n".join(ops)
        content = add(b"<< /Length %d >>\nstream\n%s\nendstream" % (len(stream), stream))
        kids.append(add(b"<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %d %d] /Contents %d 0 R "
                        b"/Resources << /Font << /F1 %d 0 R /F2 %d 0 R >> >> >>"
                        % (pages_id, PAGE_W, PAGE_H, content, font1, font2)))
    got = add(b"<< /Type /Pages /Kids [%s] /Count %d >>" % (b" ".join(b"%d 0 R" % k for k in kids), len(kids)))
    assert got == pages_id
    info = add(b"<< /Title (%s) /Producer (SiteWise harness pdfmini) >>" % _encode(title))
    catalog = add(b"<< /Type /Catalog /Pages %d 0 R >>" % pages_id)
    out = bytearray(b"%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")
    offsets = []
    for n, body in enumerate(objs, 1):
        offsets.append(len(out))
        out += b"%d 0 obj\n" % n + body + b"\nendobj\n"
    xref = len(out)
    out += b"xref\n0 %d\n0000000000 65535 f \n" % (len(objs) + 1)
    for off in offsets:
        out += b"%010d 00000 n \n" % off
    out += b"trailer\n<< /Size %d /Root %d 0 R /Info %d 0 R >>\nstartxref\n%d\n%%%%EOF\n" % (len(objs) + 1, catalog, info, xref)
    return bytes(out)
