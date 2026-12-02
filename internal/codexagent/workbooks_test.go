package codexagent

import (
	"archive/zip"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"
)

func TestParseWorkbookDate(t *testing.T) {
	for _, value := range []string{"2026-03-05", "05.03.2026", "5.3.2026", "05/03/2026", "46086"} {
		parsed, err := parseWorkbookDate(value)
		if err != nil {
			t.Errorf("parseWorkbookDate(%q): %v", value, err)
			continue
		}
		want := time.Date(2026, 3, 5, 0, 0, 0, 0, time.Local)
		if !parsed.Equal(want) {
			t.Errorf("parseWorkbookDate(%q) = %s, want %s", value, parsed.Format("2006-01-02"), want.Format("2006-01-02"))
		}
	}
}

func TestWorkbookColumnIndex(t *testing.T) {
	got, err := workbookColumnIndex([]string{"Дата выезда", "Маршрут"}, "  ДАТА   выезда ")
	if err != nil {
		t.Fatal(err)
	}
	if got != 0 {
		t.Fatalf("column index = %d, want 0", got)
	}
	if _, err := workbookColumnIndex([]string{"A", "A"}, "a"); err == nil {
		t.Fatal("expected duplicate column name to be rejected")
	}
}

func TestParseWorkbookNumber(t *testing.T) {
	for value, want := range map[string]float64{"1 234,50 ₽": 1234.5, "1,234.50": 1234.5, "-25,75": -25.75} {
		got, err := parseWorkbookNumber(value)
		if err != nil {
			t.Errorf("parseWorkbookNumber(%q): %v", value, err)
			continue
		}
		if *got != want {
			t.Errorf("parseWorkbookNumber(%q) = %v, want %v", value, *got, want)
		}
	}
}

func TestValidateXLSXBounds(t *testing.T) {
	valid := writeTestXLSX(t, `<worksheet><sheetData><row r="1"><c r="A1"/><c r="C1"/></row><row r="3"><c r="B3"/></row></sheetData></worksheet>`)
	if err := validateXLSX(valid); err != nil {
		t.Fatalf("valid workbook rejected: %v", err)
	}
	tooManyRows := writeTestXLSX(t, `<worksheet><sheetData><row r="200001"><c r="A200001"/></row></sheetData></worksheet>`)
	if err := validateXLSX(tooManyRows); err == nil {
		t.Fatal("expected oversized row number to be rejected")
	}
	tooManyColumns := writeTestXLSX(t, `<worksheet><sheetData><row r="1"><c r="XFE1"/></row></sheetData></worksheet>`)
	if err := validateXLSX(tooManyColumns); err == nil {
		t.Fatal("expected oversized column number to be rejected")
	}
}

func TestReadWorkbookDateAndValueFilters(t *testing.T) {
	root := t.TempDir()
	oldRoot := workbookRoot
	workbookRoot = root
	t.Cleanup(func() { workbookRoot = oldRoot })

	book := excelize.NewFile()
	defer book.Close()
	sheet := book.GetSheetName(0)
	values := [][]any{
		{"Дата", "Клиент", "Сумма"},
		{"01.03.2026", "Альфа", "1 234,50 ₽"},
		{"02.04.2026", "Альфа", "900,00"},
		{"15.03.2026", "Бета", "150,00"},
	}
	for row, values := range values {
		for col, value := range values {
			cell, err := excelize.CoordinatesToCellName(col+1, row+1)
			if err != nil {
				t.Fatal(err)
			}
			if err := book.SetCellValue(sheet, cell, value); err != nil {
				t.Fatal(err)
			}
		}
	}
	path := filepath.Join(root, "sample.xlsx")
	if err := book.SaveAs(path); err != nil {
		t.Fatal(err)
	}

	encoded, err := ReadWorkbook(WorkbookReadOptions{
		File:           "sample.xlsx",
		Sheet:          sheet,
		HeaderRow:      1,
		DateColumn:     "Дата",
		DateFrom:       "01.03.2026",
		DateTo:         "31.03.2026",
		ContainsColumn: "Клиент",
		Contains:       "Альфа",
		NumberColumn:   "Сумма",
		MinValue:       "100",
		MaxValue:       "1 300,00",
	})
	if err != nil {
		t.Fatal(err)
	}
	var result workbookReadResult
	if err := json.Unmarshal([]byte(encoded), &result); err != nil {
		t.Fatal(err)
	}
	if result.MatchedRows != 1 || len(result.Rows) != 1 {
		t.Fatalf("matched rows = %d, returned %d; want 1", result.MatchedRows, len(result.Rows))
	}
	if got := result.Rows[0].Values[1]; got != "Альфа" {
		t.Fatalf("client = %q, want Альфа", got)
	}
}

func writeTestXLSX(t *testing.T, worksheet string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.xlsx")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	archive := zip.NewWriter(file)
	entry, err := archive.Create("xl/worksheets/sheet1.xml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = entry.Write([]byte(worksheet)); err != nil {
		t.Fatal(err)
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	if err = file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}
