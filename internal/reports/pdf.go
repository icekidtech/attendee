package reports

import (
	"bytes"
	"fmt"
	"strings"
)

// RenderTablePDF renders a multi-page PDF 1.4 document with a title, subtitle, and tabular rows
// using standard PDF Type1 Helvetica fonts with zero external dependencies.
func RenderTablePDF(title, subtitle string, headers []string, rows [][]string) []byte {
	const (
		pageWidth  = 595
		pageHeight = 842
		marginX    = 40
		topY       = 795
		bottomY    = 50
		rowHeight  = 18
	)

	colCount := len(headers)
	if colCount == 0 {
		colCount = 1
	}
	usableWidth := pageWidth - 2*marginX
	colWidth := usableWidth / colCount

	// Split rows into pages
	rowsPerPage := (topY - 70 - bottomY) / rowHeight
	if rowsPerPage < 1 {
		rowsPerPage = 1
	}
	var pages [][][]string
	if len(rows) == 0 {
		pages = append(pages, [][]string{})
	} else {
		for i := 0; i < len(rows); i += rowsPerPage {
			end := i + rowsPerPage
			if end > len(rows) {
				end = len(rows)
			}
			pages = append(pages, rows[i:end])
		}
	}

	// Build content streams for each page
	pageStreams := make([]string, len(pages))
	for pIdx, pageRows := range pages {
		var sb strings.Builder
		y := topY

		// Title
		sb.WriteString("BT\n/F2 15 Tf\n")
		sb.WriteString(fmt.Sprintf("%d %d Td\n(%s) Tj\nET\n", marginX, y, escapePDFText(title)))
		y -= 18

		// Subtitle + page indicator
		sub := fmt.Sprintf("%s  |  Page %d of %d", subtitle, pIdx+1, len(pages))
		sb.WriteString("BT\n/F1 9 Tf\n")
		sb.WriteString(fmt.Sprintf("%d %d Td\n(%s) Tj\nET\n", marginX, y, escapePDFText(sub)))
		y -= 22

		// Header separator line
		sb.WriteString(fmt.Sprintf("0.5 w\n%d %d m %d %d l S\n", marginX, y+12, pageWidth-marginX, y+12))

		// Column headers
		for cIdx, h := range headers {
			x := marginX + cIdx*colWidth
			sb.WriteString("BT\n/F2 9 Tf\n")
			sb.WriteString(fmt.Sprintf("%d %d Td\n(%s) Tj\nET\n", x, y, escapePDFText(truncateCell(h, colWidth/5))))
		}
		y -= 6
		sb.WriteString(fmt.Sprintf("0.5 w\n%d %d m %d %d l S\n", marginX, y, pageWidth-marginX, y))
		y -= 14

		// Data rows
		for _, r := range pageRows {
			for cIdx := 0; cIdx < colCount; cIdx++ {
				val := ""
				if cIdx < len(r) {
					val = r[cIdx]
				}
				x := marginX + cIdx*colWidth
				sb.WriteString("BT\n/F1 8 Tf\n")
				sb.WriteString(fmt.Sprintf("%d %d Td\n(%s) Tj\nET\n", x, y, escapePDFText(truncateCell(val, colWidth/4))))
			}
			y -= rowHeight
		}

		pageStreams[pIdx] = sb.String()
	}

	// Assemble PDF objects:
	// 1: Catalog, 2: Pages, 3: F1 Helvetica, 4: F2 Helvetica-Bold,
	// then for each page i: (5 + 2*i) Page object, (6 + 2*i) Content stream
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")

	totalObjs := 4 + 2*len(pages)
	offsets := make([]int, totalObjs+1)

	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		buf.WriteString(fmt.Sprintf("%d 0 obj\n%s\nendobj\n", id, body))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")

	var kids []string
	for i := range pages {
		kids = append(kids, fmt.Sprintf("%d 0 R", 5+2*i))
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(pages)))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	writeObj(4, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold >>")

	for i, stream := range pageStreams {
		pageObjID := 5 + 2*i
		contentObjID := 6 + 2*i
		writeObj(pageObjID, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %d %d] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>",
			pageWidth, pageHeight, contentObjID,
		))
		writeObj(contentObjID, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(stream), stream))
	}

	xrefStart := buf.Len()
	buf.WriteString(fmt.Sprintf("xref\n0 %d\n", totalObjs+1))
	buf.WriteString("0000000000 65535 f \n")
	for id := 1; id <= totalObjs; id++ {
		buf.WriteString(fmt.Sprintf("%010d 00000 n \n", offsets[id]))
	}
	buf.WriteString(fmt.Sprintf("trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefStart))
	return buf.Bytes()
}

func escapePDFText(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, "(", `\(`)
	s = strings.ReplaceAll(s, ")", `\)`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func truncateCell(s string, maxChars int) string {
	if maxChars < 4 {
		maxChars = 4
	}
	runes := []rune(s)
	if len(runes) <= maxChars {
		return s
	}
	return string(runes[:maxChars-2]) + ".."
}
