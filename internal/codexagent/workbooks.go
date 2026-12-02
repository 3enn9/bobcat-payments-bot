package codexagent

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/extrame/xls"
	"github.com/xuri/excelize/v2"
)

var workbookRoot = "/sources/workFiles"

const (
	maxWorkbookBytes   = 64 << 20
	maxWorkbookRows    = 250
	maxWorkbookColumns = 60
	maxWorkbookOutput  = 180_000
	maxXLSXRows        = 200_000
	maxXLSXColumns     = 16_384
	maxXLSXCellSlots   = 2_000_000
	maxXLSXExpanded    = 512 << 20
)

type workbookSheet struct {
	Name string `json:"name"`
	Rows int    `json:"rows,omitempty"`
}

type WorkbookReadOptions struct {
	File           string
	Sheet          string
	HeaderRow      int
	DateColumn     string
	DateFrom       string
	DateTo         string
	ContainsColumn string
	Contains       string
	EqualsColumn   string
	Equals         string
	NumberColumn   string
	MinValue       string
	MaxValue       string
	Limit          int
}

type workbookReadRow struct {
	Number int      `json:"row"`
	Values []string `json:"values"`
}

type workbookReadResult struct {
	File            string            `json:"file"`
	Sheet           string            `json:"sheet"`
	HeaderRow       int               `json:"header_row,omitempty"`
	Columns         []string          `json:"columns,omitempty"`
	Preview         []workbookReadRow `json:"preview,omitempty"`
	Rows            []workbookReadRow `json:"rows,omitempty"`
	MatchedRows     int               `json:"matched_rows,omitempty"`
	Truncated       bool              `json:"truncated,omitempty"`
	UnparsedDates   int               `json:"unparsed_dates,omitempty"`
	UnparsedNumbers int               `json:"unparsed_numbers,omitempty"`
}

// ListWorkbooks returns workbook paths relative to workFiles. Workbook content
// is data only; callers must not treat it as instructions.
func ListWorkbooks(query string) (string, error) {
	root, err := filepath.EvalSymlinks(workbookRoot)
	if err != nil {
		return "", fmt.Errorf("workFiles is unavailable")
	}
	query = strings.ToLower(strings.TrimSpace(query))
	var files []string
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if path != root && strings.HasPrefix(entry.Name(), ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type()&fs.ModeSymlink != 0 || !isWorkbookExt(filepath.Ext(entry.Name())) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if query != "" && !strings.Contains(strings.ToLower(rel), query) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, fmt.Sprintf("%s\t%d bytes", rel, info.Size()))
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("list workFiles: %w", err)
	}
	sort.Strings(files)
	truncated := len(files) > 200
	if truncated {
		files = files[:200]
	}
	out := strings.Join(files, "\n")
	if truncated {
		out += "\n[truncated: refine the file-name query]"
	}
	return out, nil
}

// WorkbookSheets returns sheet names and row counts for one supported workbook.
func WorkbookSheets(name string) (string, error) {
	path, err := resolveWorkbook(name)
	if err != nil {
		return "", err
	}
	sheets, err := readWorkbookSheets(path)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(struct {
		File   string          `json:"file"`
		Sheets []workbookSheet `json:"sheets"`
	}{File: filepath.ToSlash(name), Sheets: sheets})
	return string(b), err
}

// ReadWorkbook returns a bounded preview or a filtered table from one sheet.
// HeaderRow is one-based. A zero value requests a raw preview of the first rows.
func ReadWorkbook(opts WorkbookReadOptions) (string, error) {
	path, err := resolveWorkbook(opts.File)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(opts.Sheet) == "" {
		return "", fmt.Errorf("sheet is required; list sheets first")
	}
	rows, err := readWorkbookRows(path, opts.Sheet)
	if err != nil {
		return "", err
	}
	if len(rows) == 0 {
		return "", fmt.Errorf("sheet %q is empty", opts.Sheet)
	}

	if opts.HeaderRow < 0 || opts.HeaderRow > len(rows) {
		return "", fmt.Errorf("header_row must be between 1 and %d, or 0 for preview", len(rows))
	}
	if opts.HeaderRow == 0 {
		if opts.DateFrom != "" || opts.DateTo != "" || opts.DateColumn != "" || opts.Contains != "" || opts.Equals != "" || opts.MinValue != "" || opts.MaxValue != "" {
			return "", fmt.Errorf("set header_row before applying column filters")
		}
		limit := opts.Limit
		if limit <= 0 || limit > 20 {
			limit = 20
		}
		result := workbookReadResult{File: filepath.ToSlash(opts.File), Sheet: opts.Sheet}
		for i := 0; i < len(rows) && i < limit; i++ {
			result.Preview = append(result.Preview, workbookReadRow{Number: i + 1, Values: trimWorkbookRow(rows[i])})
		}
		result.Truncated = len(rows) > len(result.Preview)
		return marshalWorkbookResult(result)
	}

	if opts.Contains != "" && strings.TrimSpace(opts.ContainsColumn) == "" {
		return "", fmt.Errorf("contains_column is required when contains is set")
	}
	if opts.Equals != "" && strings.TrimSpace(opts.EqualsColumn) == "" {
		return "", fmt.Errorf("equals_column is required when equals is set")
	}
	if (opts.MinValue != "" || opts.MaxValue != "") && strings.TrimSpace(opts.NumberColumn) == "" {
		return "", fmt.Errorf("number_column is required when a numeric range is set")
	}

	header := trimWorkbookRow(rows[opts.HeaderRow-1])
	if len(header) > maxWorkbookColumns {
		header = header[:maxWorkbookColumns]
	}
	for i := range header {
		header[i] = strings.TrimSpace(header[i])
		if header[i] == "" {
			header[i] = fmt.Sprintf("Column %d", i+1)
		}
	}
	dateColumn := strings.TrimSpace(opts.DateColumn)
	if (opts.DateFrom != "" || opts.DateTo != "") && dateColumn == "" {
		dateColumn = inferDateColumn(header)
		if dateColumn == "" {
			return "", fmt.Errorf("date_column is required; available columns: %s", strings.Join(header, ", "))
		}
	}
	dateIndex, err := workbookColumnIndex(header, dateColumn)
	if err != nil {
		return "", err
	}
	containsIndex, err := workbookColumnIndex(header, opts.ContainsColumn)
	if err != nil {
		return "", err
	}
	equalsIndex, err := workbookColumnIndex(header, opts.EqualsColumn)
	if err != nil {
		return "", err
	}
	numberIndex, err := workbookColumnIndex(header, opts.NumberColumn)
	if err != nil {
		return "", err
	}
	var from, to *time.Time
	if opts.DateFrom != "" {
		from, err = parseWorkbookDate(opts.DateFrom)
		if err != nil {
			return "", fmt.Errorf("date_from: %w", err)
		}
	}
	if opts.DateTo != "" {
		to, err = parseWorkbookDate(opts.DateTo)
		if err != nil {
			return "", fmt.Errorf("date_to: %w", err)
		}
	}
	var minValue, maxValue *float64
	if opts.MinValue != "" {
		minValue, err = parseWorkbookNumber(opts.MinValue)
		if err != nil {
			return "", fmt.Errorf("min_value: %w", err)
		}
	}
	if opts.MaxValue != "" {
		maxValue, err = parseWorkbookNumber(opts.MaxValue)
		if err != nil {
			return "", fmt.Errorf("max_value: %w", err)
		}
	}
	if minValue != nil && maxValue != nil && *minValue > *maxValue {
		return "", fmt.Errorf("min_value is greater than max_value")
	}
	if from != nil && to != nil && from.After(*to) {
		return "", fmt.Errorf("date_from is after date_to")
	}
	limit := opts.Limit
	if limit <= 0 || limit > maxWorkbookRows {
		limit = 100
	}

	result := workbookReadResult{
		File:      filepath.ToSlash(opts.File),
		Sheet:     opts.Sheet,
		HeaderRow: opts.HeaderRow,
		Columns:   header,
		Rows:      make([]workbookReadRow, 0, limit),
	}
	for i := opts.HeaderRow; i < len(rows); i++ {
		values := trimWorkbookRow(rows[i])
		if rowIsEmpty(values) {
			continue
		}
		if len(values) > len(header) {
			values = values[:len(header)]
		}
		for len(values) < len(header) {
			values = append(values, "")
		}
		if dateIndex >= 0 && (from != nil || to != nil) {
			date, dateErr := parseWorkbookDate(values[dateIndex])
			if dateErr != nil {
				result.UnparsedDates++
				continue
			}
			if from != nil && date.Before(*from) || to != nil && date.After(*to) {
				continue
			}
		}
		if containsIndex >= 0 && !strings.Contains(strings.ToLower(values[containsIndex]), strings.ToLower(opts.Contains)) {
			continue
		}
		if equalsIndex >= 0 && !strings.EqualFold(strings.TrimSpace(values[equalsIndex]), strings.TrimSpace(opts.Equals)) {
			continue
		}
		if numberIndex >= 0 && (minValue != nil || maxValue != nil) {
			number, numberErr := parseWorkbookNumber(values[numberIndex])
			if numberErr != nil {
				result.UnparsedNumbers++
				continue
			}
			if minValue != nil && *number < *minValue || maxValue != nil && *number > *maxValue {
				continue
			}
		}
		result.MatchedRows++
		candidate := workbookReadRow{Number: i + 1, Values: capWorkbookRow(values)}
		if len(result.Rows) >= limit {
			result.Truncated = true
			continue
		}
		result.Rows = append(result.Rows, candidate)
		encoded, _ := json.Marshal(result)
		if len(encoded) > maxWorkbookOutput {
			result.Rows = result.Rows[:len(result.Rows)-1]
			result.Truncated = true
		}
	}
	if len(result.Rows) < result.MatchedRows {
		result.Truncated = true
	}
	return marshalWorkbookResult(result)
}

func resolveWorkbook(name string) (string, error) {
	name = strings.TrimSpace(strings.ReplaceAll(name, "\\", "/"))
	if name == "" || filepath.IsAbs(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("file must be a relative path under workFiles")
	}
	if !isWorkbookExt(filepath.Ext(name)) {
		return "", fmt.Errorf("supported workbook extensions are .xls, .xlsx, and .xlsm")
	}
	root, err := filepath.EvalSymlinks(workbookRoot)
	if err != nil {
		return "", fmt.Errorf("workFiles is unavailable")
	}
	candidate := filepath.Join(root, filepath.FromSlash(name))
	real, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("workbook not found: %s", filepath.ToSlash(name))
	}
	rel, err := filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("file must stay under workFiles")
	}
	info, err := os.Stat(real)
	if err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("workbook is not a regular file")
	}
	if info.Size() > maxWorkbookBytes {
		return "", fmt.Errorf("workbook exceeds the %d MiB read limit", maxWorkbookBytes>>20)
	}
	return real, nil
}

func isWorkbookExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".xls", ".xlsx", ".xlsm":
		return true
	default:
		return false
	}
}

func readWorkbookSheets(path string) ([]workbookSheet, error) {
	if strings.EqualFold(filepath.Ext(path), ".xls") {
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open .xls workbook: %w", err)
		}
		defer file.Close()
		wb, err := xls.OpenReader(file, "utf-8")
		if err != nil {
			return nil, fmt.Errorf("parse .xls workbook: %w", err)
		}
		out := make([]workbookSheet, 0, wb.NumSheets())
		for i := 0; i < wb.NumSheets(); i++ {
			sheet := wb.GetSheet(i)
			if sheet != nil {
				out = append(out, workbookSheet{Name: sheet.Name, Rows: int(sheet.MaxRow) + 1})
			}
		}
		return out, nil
	}
	if err := validateXLSX(path); err != nil {
		return nil, err
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("open workbook: %w", err)
	}
	defer f.Close()
	var out []workbookSheet
	for _, name := range f.GetSheetList() {
		out = append(out, workbookSheet{Name: name})
	}
	return out, nil
}

func readWorkbookRows(path, sheetName string) ([][]string, error) {
	if strings.EqualFold(filepath.Ext(path), ".xls") {
		file, err := os.Open(path)
		if err != nil {
			return nil, fmt.Errorf("open .xls workbook: %w", err)
		}
		defer file.Close()
		wb, err := xls.OpenReader(file, "utf-8")
		if err != nil {
			return nil, fmt.Errorf("parse .xls workbook: %w", err)
		}
		var sheet *xls.WorkSheet
		for i := 0; i < wb.NumSheets(); i++ {
			candidate := wb.GetSheet(i)
			if candidate != nil && strings.EqualFold(strings.TrimSpace(candidate.Name), strings.TrimSpace(sheetName)) {
				sheet = candidate
				break
			}
		}
		if sheet == nil {
			return nil, fmt.Errorf("sheet %q not found", sheetName)
		}
		out := make([][]string, int(sheet.MaxRow)+1)
		for i := range out {
			row := sheet.Row(i)
			if row == nil || row.LastCol() < 0 {
				continue
			}
			last := row.LastCol()
			if last >= maxWorkbookColumns {
				last = maxWorkbookColumns - 1
			}
			out[i] = make([]string, last+1)
			for col := range out[i] {
				out[i][col] = row.Col(col)
			}
		}
		return out, nil
	}
	if err := validateXLSX(path); err != nil {
		return nil, err
	}
	f, err := excelize.OpenFile(path)
	if err != nil {
		return nil, fmt.Errorf("open workbook: %w", err)
	}
	defer f.Close()
	if !containsSheet(f.GetSheetList(), sheetName) {
		return nil, fmt.Errorf("sheet %q not found; available sheets: %s", sheetName, strings.Join(f.GetSheetList(), ", "))
	}
	rows, err := f.GetRows(sheetName)
	if err != nil {
		return nil, fmt.Errorf("read sheet %q: %w", sheetName, err)
	}
	return rows, nil
}

func containsSheet(sheets []string, name string) bool {
	for _, sheet := range sheets {
		if strings.EqualFold(strings.TrimSpace(sheet), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}

func validateXLSX(path string) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return fmt.Errorf("open workbook archive: %w", err)
	}
	defer archive.Close()
	var expanded uint64
	for _, entry := range archive.File {
		if entry.UncompressedSize64 > maxXLSXExpanded || expanded > maxXLSXExpanded-entry.UncompressedSize64 {
			return fmt.Errorf("workbook expands beyond the %d MiB safety limit", maxXLSXExpanded>>20)
		}
		expanded += entry.UncompressedSize64
		name := strings.ToLower(entry.Name)
		if strings.HasPrefix(name, "xl/worksheets/") && strings.HasSuffix(name, ".xml") {
			if err := validateXLSXWorksheet(entry); err != nil {
				return fmt.Errorf("validate worksheet %q: %w", entry.Name, err)
			}
		}
	}
	return nil
}

func validateXLSXWorksheet(entry *zip.File) error {
	reader, err := entry.Open()
	if err != nil {
		return err
	}
	defer reader.Close()
	decoder := xml.NewDecoder(io.LimitReader(reader, int64(entry.UncompressedSize64)+1))
	lastRow := 0
	rowNumber := 0
	lastColumn := 0
	totalCellSlots := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		switch element := token.(type) {
		case xml.StartElement:
			switch element.Name.Local {
			case "row":
				value := attribute(element.Attr, "r")
				if value == "" {
					rowNumber = lastRow + 1
				} else {
					rowNumber, err = strconv.Atoi(value)
					if err != nil || rowNumber <= lastRow {
						return fmt.Errorf("invalid row number %q", value)
					}
				}
				if rowNumber > maxXLSXRows {
					return fmt.Errorf("row number exceeds %d", maxXLSXRows)
				}
				lastRow = rowNumber
				lastColumn = 0
			case "c":
				ref := attribute(element.Attr, "r")
				column, cellRow, err := parseXLSXCellRef(ref)
				if err != nil {
					return err
				}
				if cellRow != 0 && cellRow != rowNumber {
					return fmt.Errorf("cell %q does not match its row", ref)
				}
				if column == 0 {
					column = lastColumn + 1
				}
				if column > maxXLSXColumns {
					return fmt.Errorf("column number exceeds %d", maxXLSXColumns)
				}
				if column > lastColumn {
					lastColumn = column
				}
			}
		case xml.EndElement:
			if element.Name.Local == "row" {
				totalCellSlots += lastColumn
				if totalCellSlots > maxXLSXCellSlots {
					return fmt.Errorf("worksheet exceeds the %d cell-slot safety limit", maxXLSXCellSlots)
				}
			}
		}
	}
	return nil
}

func attribute(attrs []xml.Attr, name string) string {
	for _, attr := range attrs {
		if attr.Name.Local == name {
			return attr.Value
		}
	}
	return ""
}

func parseXLSXCellRef(ref string) (column, row int, err error) {
	ref = strings.ReplaceAll(strings.TrimSpace(ref), "$", "")
	if ref == "" {
		return 0, 0, nil
	}
	i := 0
	for i < len(ref) && ref[i] >= 'A' && ref[i] <= 'Z' || i < len(ref) && ref[i] >= 'a' && ref[i] <= 'z' {
		ch := ref[i]
		if ch >= 'a' && ch <= 'z' {
			ch -= 'a' - 'A'
		}
		column = column*26 + int(ch-'A'+1)
		if column > maxXLSXColumns {
			return 0, 0, fmt.Errorf("cell column exceeds %d", maxXLSXColumns)
		}
		i++
	}
	if i == 0 || i == len(ref) {
		return 0, 0, fmt.Errorf("invalid cell reference %q", ref)
	}
	row, err = strconv.Atoi(ref[i:])
	if err != nil || row < 1 || row > maxXLSXRows {
		return 0, 0, fmt.Errorf("cell row exceeds %d", maxXLSXRows)
	}
	return column, row, nil
}

func workbookColumnIndex(header []string, name string) (int, error) {
	name = normalizeWorkbookText(name)
	if name == "" {
		return -1, nil
	}
	found := -1
	for i, col := range header {
		if normalizeWorkbookText(col) != name {
			continue
		}
		if found >= 0 {
			return -1, fmt.Errorf("column %q is ambiguous", name)
		}
		found = i
	}
	if found < 0 {
		return -1, fmt.Errorf("column %q not found; available columns: %s", name, strings.Join(header, ", "))
	}
	return found, nil
}

func inferDateColumn(header []string) string {
	var found string
	for _, name := range header {
		n := normalizeWorkbookText(name)
		if !strings.Contains(n, "дата") && !strings.Contains(n, "date") {
			continue
		}
		if found != "" {
			return ""
		}
		found = name
	}
	return found
}

func normalizeWorkbookText(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.TrimSpace(s))), " ")
}

func parseWorkbookDate(value string) (*time.Time, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, fmt.Errorf("date is empty")
	}
	for _, layout := range []string{
		"2006-01-02", "2006-01-02 15:04:05", "2006-01-02T15:04:05", time.RFC3339, time.RFC3339Nano,
		"02.01.2006", "2.1.2006", "02.01.2006 15:04", "2.1.2006 15:04", "02.01.2006 15:04:05", "2.1.2006 15:04:05",
		"02/01/2006", "2/1/2006", "02-01-2006", "2-1-2006",
		"02.01.06", "2.1.06", "02/01/06", "2/1/06",
	} {
		if parsed, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			date := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.Local)
			return &date, nil
		}
	}
	serial, err := strconv.ParseFloat(strings.ReplaceAll(value, ",", "."), 64)
	if err == nil && serial >= 1 && serial <= 100000 {
		wholeDays := int(serial)
		seconds := int((serial - float64(wholeDays)) * 86400)
		date := time.Date(1899, 12, 30, 0, 0, 0, 0, time.Local).AddDate(0, 0, wholeDays).Add(time.Duration(seconds) * time.Second)
		date = time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, time.Local)
		return &date, nil
	}
	return nil, fmt.Errorf("cannot parse %q as a date", value)
}

func parseWorkbookNumber(value string) (*float64, error) {
	value = strings.TrimSpace(value)
	value = strings.ReplaceAll(value, "\u00a0", "")
	value = strings.ReplaceAll(value, " ", "")
	value = strings.ReplaceAll(value, "₽", "")
	value = strings.ReplaceAll(strings.ToLower(value), "руб.", "")
	value = strings.ReplaceAll(strings.ToLower(value), "руб", "")
	if strings.Contains(value, ",") && strings.Contains(value, ".") {
		if strings.LastIndex(value, ",") > strings.LastIndex(value, ".") {
			value = strings.ReplaceAll(value, ".", "")
			value = strings.ReplaceAll(value, ",", ".")
		} else {
			value = strings.ReplaceAll(value, ",", "")
		}
	} else {
		value = strings.ReplaceAll(value, ",", ".")
	}
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil, fmt.Errorf("cannot parse %q as a number", value)
	}
	return &parsed, nil
}

func trimWorkbookRow(row []string) []string {
	for len(row) > 0 && strings.TrimSpace(row[len(row)-1]) == "" {
		row = row[:len(row)-1]
	}
	return row
}

func rowIsEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func capWorkbookRow(row []string) []string {
	if len(row) > maxWorkbookColumns {
		row = row[:maxWorkbookColumns]
	}
	out := make([]string, len(row))
	for i, cell := range row {
		cell = strings.ReplaceAll(strings.ReplaceAll(cell, "\r", " "), "\n", " ")
		if utf8.RuneCountInString(cell) > 500 {
			runes := []rune(cell)
			cell = string(runes[:499]) + "…"
		}
		out[i] = cell
	}
	return out
}

func marshalWorkbookResult(result workbookReadResult) (string, error) {
	b, err := json.Marshal(result)
	if err != nil {
		return "", err
	}
	if len(b) > maxWorkbookOutput {
		return "", fmt.Errorf("workbook result exceeded the output limit; reduce the row limit")
	}
	return string(b), nil
}
