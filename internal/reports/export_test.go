package reports

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func TestRenderCSV(t *testing.T) {
	data, err := RenderCSV(
		[]string{"Matric No", "Name", "Status"},
		[][]string{{"CSC/2023/001", "Ada Lovelace", "Eligible"}},
	)
	if err != nil {
		t.Fatalf("RenderCSV failed: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "Matric No,Name,Status") || !strings.Contains(text, "CSC/2023/001,Ada Lovelace,Eligible") {
		t.Fatalf("unexpected CSV output: %s", text)
	}
}

func TestRenderTablePDF(t *testing.T) {
	rows := make([][]string, 0, 50)
	for i := 1; i <= 50; i++ {
		rows = append(rows, []string{fmt.Sprintf("MAT/%03d", i), fmt.Sprintf("Student %d", i), "85.00%"})
	}
	pdf := RenderTablePDF("Class Report", "CSC101 (Test)", []string{"Matric", "Name", "Pct"}, rows)
	if !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) {
		t.Fatal("missing PDF-1.4 header")
	}
	if !bytes.Contains(pdf, []byte("%%EOF")) {
		t.Fatal("missing EOF trailer")
	}
	if !bytes.Contains(pdf, []byte("/Count 2")) {
		t.Fatal("expected multi-page PDF pagination for 50 rows")
	}
}
