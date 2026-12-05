// PDFs made in code for the viewer's tests, so no client file is ever
// committed. Each page is a plain sheet at the given size in points with a
// border, a grid when asked (a drawing's weight of line work) and a line of
// text in Helvetica and a row of ZapfDingbats marks: standard fonts the PDF
// names without embedding, which the viewer must still draw.

export interface FixturePage {
  width: number;
  height: number;
  text: string;
  /** Grid lines each way, for a sheet that should feel like a drawing. */
  grid?: number;
}

function escapeText(text: string): string {
  return text.replace(/[\\()]/g, ch => `\\${ch}`);
}

function content(page: FixturePage): string {
  const { width: w, height: h } = page;
  const lines = ["0.6 w", `24 24 ${w - 48} ${h - 48} re S`];
  if (page.grid) {
    lines.push("0.25 w");
    for (let i = 1; i < page.grid; i++) {
      const x = 24 + ((w - 48) * i) / page.grid;
      const y = 24 + ((h - 48) * i) / page.grid;
      lines.push(`${x.toFixed(2)} 24 m ${x.toFixed(2)} ${h - 24} l S`, `24 ${y.toFixed(2)} m ${w - 24} ${y.toFixed(2)} l S`);
    }
  }
  const size = Math.max(14, Math.round(w / 40));
  lines.push(`BT /F1 ${size} Tf 60 ${h - 60 - size} Td (${escapeText(page.text)}) Tj ET`);
  lines.push(`BT /F2 ${size} Tf 60 ${h - 60 - size * 3} Td (3333) Tj ET`);
  return lines.join("\n");
}

/** A valid PDF with one object per part and a correct cross-reference table. */
export function makePdf(pages: FixturePage[]): Buffer {
  const objects: string[] = [];
  const pageIds: number[] = [];
  // 1 catalog, 2 page tree, 3 and 4 fonts; then a page and its content per page.
  objects[1] = "<< /Type /Catalog /Pages 2 0 R >>";
  objects[3] = "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>";
  objects[4] = "<< /Type /Font /Subtype /Type1 /BaseFont /ZapfDingbats >>";
  pages.forEach((page, i) => {
    const pageId = 5 + i * 2, contentId = pageId + 1;
    const stream = content(page);
    pageIds.push(pageId);
    objects[pageId] = `<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ${page.width} ${page.height}] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents ${contentId} 0 R >>`;
    objects[contentId] = `<< /Length ${Buffer.byteLength(stream, "latin1")} >>\nstream\n${stream}\nendstream`;
  });
  objects[2] = `<< /Type /Pages /Kids [${pageIds.map(id => `${id} 0 R`).join(" ")}] /Count ${pages.length} >>`;

  let out = "%PDF-1.4\n";
  const offsets: number[] = [];
  for (let id = 1; id < objects.length; id++) {
    offsets[id] = Buffer.byteLength(out, "latin1");
    out += `${id} 0 obj\n${objects[id]}\nendobj\n`;
  }
  const xref = Buffer.byteLength(out, "latin1");
  out += `xref\n0 ${objects.length}\n0000000000 65535 f \n`;
  for (let id = 1; id < objects.length; id++) out += `${String(offsets[id]).padStart(10, "0")} 00000 n \n`;
  out += `trailer\n<< /Size ${objects.length} /Root 1 0 R >>\nstartxref\n${xref}\n%%EOF\n`;
  return Buffer.from(out, "latin1");
}

export const A4 = { width: 595, height: 842 };
/** A1 landscape, as a drawing sheet is plotted. */
export const A1 = { width: 2384, height: 1684 };
