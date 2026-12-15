package handlers

import (
	"bytes"
	"fmt"
	"strings"
)

const (
	pdfPageWidth   = 612.0
	pdfPageHeight  = 792.0
	pdfMarginX     = 46.0
	pdfTopY        = 742.0
	pdfBottomLimit = 56.0
	pdfMaxTextW    = pdfPageWidth - 2*pdfMarginX
)

// pdfDoc writes clean multi-page Letter PDF 1.4 documents using standard Type1
// Helvetica and Helvetica-Bold fonts with zero external dependencies.
type pdfDoc struct {
	pages   []*bytes.Buffer
	curY    float64
	header  string
	subhead string
}

func newPDFDoc(header, subhead string) *pdfDoc {
	d := &pdfDoc{
		header:  sanitizePDFText(header),
		subhead: sanitizePDFText(subhead),
	}
	d.newPage()
	return d
}

func (d *pdfDoc) page() *bytes.Buffer {
	return d.pages[len(d.pages)-1]
}

func (d *pdfDoc) newPage() {
	b := &bytes.Buffer{}
	d.pages = append(d.pages, b)

	// Top brand bar (#990000 crimson accent strip)
	fmt.Fprintf(b, "0.600 0.000 0.000 rg %.2f %.2f %.2f 4 re f\n", 0.0, pdfPageHeight-4.0, pdfPageWidth)

	if len(d.pages) == 1 {
		fmt.Fprintf(b, "BT /F2 16 Tf 0.08 0.08 0.09 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX, pdfTopY, escapePDFString(d.header))
		fmt.Fprintf(b, "BT /F1 9.5 Tf 0.40 0.40 0.44 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX, pdfTopY-16, escapePDFString(d.subhead))
		fmt.Fprintf(b, "0.86 0.86 0.88 RG 0.7 w %.2f %.2f m %.2f %.2f l S\n", pdfMarginX, pdfTopY-28, pdfPageWidth-pdfMarginX, pdfTopY-28)
		d.curY = pdfTopY - 46
	} else {
		fmt.Fprintf(b, "BT /F2 10 Tf 0.35 0.35 0.38 rg %.2f %.2f Td (%s (continued)) Tj ET\n", pdfMarginX, pdfTopY+6, escapePDFString(d.header))
		fmt.Fprintf(b, "0.88 0.88 0.90 RG 0.5 w %.2f %.2f m %.2f %.2f l S\n", pdfMarginX, pdfTopY-2, pdfPageWidth-pdfMarginX, pdfTopY-2)
		d.curY = pdfTopY - 22
	}
}

func (d *pdfDoc) ensureSpace(needed float64) {
	if d.curY-needed < pdfBottomLimit {
		d.newPage()
	}
}

func (d *pdfDoc) addSection(title string) {
	d.ensureSpace(44)
	d.curY -= 8
	fmt.Fprintf(d.page(), "BT /F2 11.5 Tf 0.60 0.00 0.00 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX, d.curY, escapePDFString(sanitizePDFText(title)))
	d.curY -= 6
	fmt.Fprintf(d.page(), "0.86 0.86 0.89 RG 0.6 w %.2f %.2f m %.2f %.2f l S\n", pdfMarginX, d.curY, pdfPageWidth-pdfMarginX, d.curY)
	d.curY -= 14
}

func (d *pdfDoc) addKeyValue(label, value string) {
	cleanVal := sanitizePDFText(value)
	if strings.TrimSpace(cleanVal) == "" {
		cleanVal = "-"
	}
	cleanLabel := sanitizePDFText(label) + ":"
	lines := wrapPDFText(cleanVal, 68)
	d.ensureSpace(float64(len(lines)*13 + 6))

	fmt.Fprintf(d.page(), "BT /F2 9.5 Tf 0.25 0.25 0.28 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX, d.curY, escapePDFString(cleanLabel))
	for idx, line := range lines {
		y := d.curY - float64(idx*13)
		fmt.Fprintf(d.page(), "BT /F1 9.5 Tf 0.12 0.12 0.14 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX+145, y, escapePDFString(line))
	}
	d.curY -= float64(len(lines)*13 + 2)
}

func (d *pdfDoc) addParagraph(text string, bold bool, muted bool) {
	clean := sanitizePDFText(text)
	if strings.TrimSpace(clean) == "" {
		return
	}
	lines := wrapPDFText(clean, 92)
	d.ensureSpace(float64(len(lines))*12.5 + 4)

	fontTag := "/F1"
	if bold {
		fontTag = "/F2"
	}
	color := "0.14 0.14 0.16 rg"
	if muted {
		color = "0.42 0.42 0.46 rg"
	}
	for _, line := range lines {
		fmt.Fprintf(d.page(), "BT %s 9.2 Tf %s %.2f %.2f Td (%s) Tj ET\n", fontTag, color, pdfMarginX, d.curY, escapePDFString(line))
		d.curY -= 12.5
	}
	d.curY -= 2
}

func (d *pdfDoc) addBulletItem(heading, metaLine, bodyLine string) {
	headLines := wrapPDFText(sanitizePDFText(heading), 88)
	metaLines := wrapPDFText(sanitizePDFText(metaLine), 90)
	bodyLines := wrapPDFText(sanitizePDFText(bodyLine), 90)
	needed := float64(len(headLines)*12 + len(metaLines)*11 + len(bodyLines)*11 + 8)
	d.ensureSpace(needed)

	for idx, l := range headLines {
		prefix := "- "
		if idx > 0 {
			prefix = "  "
		}
		fmt.Fprintf(d.page(), "BT /F2 9.2 Tf 0.10 0.10 0.12 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX+4, d.curY, escapePDFString(prefix+l))
		d.curY -= 12
	}
	for _, l := range metaLines {
		fmt.Fprintf(d.page(), "BT /F1 8.5 Tf 0.40 0.40 0.44 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX+14, d.curY, escapePDFString(l))
		d.curY -= 11
	}
	for _, l := range bodyLines {
		fmt.Fprintf(d.page(), "BT /F1 8.8 Tf 0.22 0.22 0.25 rg %.2f %.2f Td (%s) Tj ET\n", pdfMarginX+14, d.curY, escapePDFString(l))
		d.curY -= 11.5
	}
	d.curY -= 4
}

func (d *pdfDoc) bytes() []byte {
	pageCount := len(d.pages)
	totalObjects := 4 + pageCount*2

	// Append footers with final Page X of N once total page count is known.
	for idx, p := range d.pages {
		footer := fmt.Sprintf("Limitless Hoops Account Data Export  |  Page %d of %d", idx+1, pageCount)
		fmt.Fprintf(p, "0.88 0.88 0.90 RG 0.5 w %.2f 38 m %.2f 38 l S\n", pdfMarginX, pdfPageWidth-pdfMarginX)
		fmt.Fprintf(p, "BT /F1 8 Tf 0.45 0.45 0.49 rg %.2f 26 Td (%s) Tj ET\n", pdfMarginX, escapePDFString(footer))
	}

	var out bytes.Buffer
	out.WriteString("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n")

	offsets := make([]int, totalObjects+1)
	writeObj := func(id int, body string) {
		offsets[id] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	kids := make([]string, 0, pageCount)
	for i := 0; i < pageCount; i++ {
		pageObjID := 5 + i*2
		kids = append(kids, fmt.Sprintf("%d 0 R", pageObjID))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pageCount))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>")

	for i, p := range d.pages {
		pageObjID := 5 + i*2
		contentObjID := 6 + i*2
		writeObj(
			pageObjID,
			fmt.Sprintf(
				"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.0f %.0f] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
				pdfPageWidth, pdfPageHeight, contentObjID,
			),
		)
		streamBytes := p.Bytes()
		writeObj(
			contentObjID,
			fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(streamBytes), string(streamBytes)),
		)
	}

	xrefStart := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n", totalObjects+1)
	out.WriteString("0000000000 65535 f \n")
	for id := 1; id <= totalObjects; id++ {
		fmt.Fprintf(&out, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjects+1, xrefStart)

	return out.Bytes()
}

func sanitizePDFText(s string) string {
	if s == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"•", "-",
		"–", "-",
		"—", "--",
		"’", "'",
		"‘", "'",
		"“", `"`,
		"”", `"`,
		"\r\n", " ",
		"\n", " ",
		"\r", " ",
		"\t", " ",
	)
	clean := replacer.Replace(s)
	var b strings.Builder
	b.Grow(len(clean))
	for _, r := range clean {
		if r >= 32 && r <= 126 {
			b.WriteRune(r)
		} else if r >= 160 && r <= 255 {
			b.WriteByte(byte(r))
		} else {
			b.WriteByte(' ')
		}
	}
	return strings.TrimSpace(b.String())
}

func escapePDFString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "(", `\(`)
	s = strings.ReplaceAll(s, ")", `\)`)
	return s
}

func wrapPDFText(text string, maxChars int) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if maxChars <= 10 || len(text) <= maxChars {
		return []string{text}
	}
	words := strings.Fields(text)
	lines := make([]string, 0, len(words)/6+1)
	cur := ""
	for _, w := range words {
		if len(w) > maxChars {
			if cur != "" {
				lines = append(lines, cur)
				cur = ""
			}
			for len(w) > maxChars {
				lines = append(lines, w[:maxChars])
				w = w[maxChars:]
			}
			cur = w
			continue
		}
		if cur == "" {
			cur = w
		} else if len(cur)+1+len(w) <= maxChars {
			cur += " " + w
		} else {
			lines = append(lines, cur)
			cur = w
		}
	}
	if cur != "" {
		lines = append(lines, cur)
	}
	return lines
}
