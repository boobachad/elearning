package csvimport

import (
	"archive/zip"
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/xuri/excelize/v2"
)

const (
	maxSpreadsheetRawRows     = 10000
	maxSpreadsheetUnzipBytes  = 32 << 20
	maxSpreadsheetUnzipXML    = 8 << 20
	maxExcelDateSerial        = 2958465.0
)

var excelFormulaErrorTokens = map[string]struct{}{
	"#REF!":   {},
	"#NAME?":  {},
	"#VALUE!": {},
	"#N/A":    {},
	"#DIV/0!": {},
	"#NUM!":   {},
	"#NULL!":  {},
	"#SPILL!": {},
	"#CALC!":  {},
}

// BuildTemplateXLSX encodes an .xlsx workbook with @ Text number formatting on header and data columns
// so Excel never converts long numeric identifiers like 2603031050001 to scientific notation.
func BuildTemplateXLSX(headers []string) (out []byte, err error) {
	f := excelize.NewFile()
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	const sheetName = "Sheet1"
	textStyle, err := f.NewStyle(&excelize.Style{NumFmt: 49})
	if err != nil {
		return nil, fmt.Errorf("create text style: %w", err)
	}

	if len(headers) > 0 {
		lastCol, colErr := excelize.ColumnNumberToName(len(headers))
		if colErr != nil {
			return nil, fmt.Errorf("resolve last column name: %w", colErr)
		}
		if colStyleErr := f.SetColStyle(sheetName, "A:"+lastCol, textStyle); colStyleErr != nil {
			return nil, fmt.Errorf("set column text style: %w", colStyleErr)
		}
		for i, h := range headers {
			cell, cellErr := excelize.CoordinatesToCellName(i+1, 1)
			if cellErr != nil {
				return nil, fmt.Errorf("header cell coordinate: %w", cellErr)
			}
			if setErr := f.SetCellStr(sheetName, cell, h); setErr != nil {
				return nil, fmt.Errorf("set header cell %s: %w", cell, setErr)
			}
		}
		if cellStyleErr := f.SetCellStyle(sheetName, "A1", lastCol+"1", textStyle); cellStyleErr != nil {
			return nil, fmt.Errorf("set header text style: %w", cellStyleErr)
		}
	}

	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("encode xlsx template: %w", err)
	}
	return buf.Bytes(), nil
}

// ParseSpreadsheet reads a bounded .xlsx workbook, validates magic bytes and OOXML structure,
// resolves visible non-empty sheets, normalizes Excel dates and formula errors, and outputs CSV text.
func ParseSpreadsheet(r io.Reader, sheetName string) (res ParseSpreadsheetResult, err error) {
	raw, err := io.ReadAll(io.LimitReader(r, MaxCSVBytes+1))
	if err != nil {
		return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to read uploaded spreadsheet: %v", err))
	}
	if len(raw) > MaxCSVBytes {
		return ParseSpreadsheetResult{}, badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("Spreadsheet exceeds %d bytes (5 MiB) limit", MaxCSVBytes))
	}
	if len(raw) < 4 || string(raw[:4]) != "PK\x03\x04" {
		return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, "Uploaded file is not a valid .xlsx workbook")
	}
	if zipErr := validateXLSXArchive(raw); zipErr != nil {
		return ParseSpreadsheetResult{}, zipErr
	}

	f, err := excelize.OpenReader(bytes.NewReader(raw), excelize.Options{
		UnzipSizeLimit:    maxSpreadsheetUnzipBytes,
		UnzipXMLSizeLimit: maxSpreadsheetUnzipXML,
		RawCellValue:      true,
	})
	if err != nil {
		return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to open .xlsx workbook: %v", err))
	}
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	allSheets := f.GetSheetList()
	if len(allSheets) == 0 {
		return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, "Workbook contains no worksheets")
	}

	visibleNonEmpty, err := collectVisibleNonEmptySheets(f, allSheets)
	if err != nil {
		return ParseSpreadsheetResult{}, err
	}

	requested := strings.TrimSpace(sheetName)
	var selectedSheet string
	var reportedSheets []string
	if requested != "" {
		if !slices.Contains(allSheets, requested) {
			return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Worksheet %q was not found in workbook", requested))
		}
		selectedSheet = requested
		reportedSheets = visibleNonEmpty
		if len(reportedSheets) == 0 {
			reportedSheets = []string{selectedSheet}
		}
	} else {
		if len(visibleNonEmpty) == 0 {
			return ParseSpreadsheetResult{}, badRequestError(ErrCodeInvalidSpreadsheet, "Workbook contains no visible non-empty worksheets")
		}
		if len(visibleNonEmpty) > 1 {
			return ParseSpreadsheetResult{}, &Error{
				Status:     http.StatusBadRequest,
				Code:       ErrCodeAmbiguousWorkbookSheets,
				Message:    "Workbook contains multiple visible non-empty worksheets; select a worksheet to import",
				SheetNames: visibleNonEmpty,
			}
		}
		selectedSheet = visibleNonEmpty[0]
		reportedSheets = visibleNonEmpty
	}

	csvText, err := extractNormalizedSheetCSV(f, selectedSheet)
	if err != nil {
		return ParseSpreadsheetResult{}, err
	}

	return ParseSpreadsheetResult{
		SheetNames:    reportedSheets,
		SelectedSheet: selectedSheet,
		CSVText:       csvText,
	}, nil
}

func validateXLSXArchive(raw []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return badRequestError(ErrCodeInvalidSpreadsheet, "Uploaded file is not a valid .xlsx archive")
	}

	var totalUncompressed uint64
	hasWorkbook := false
	hasContentTypes := false
	isMacroEnabled := false

	for _, entry := range zr.File {
		if entry.UncompressedSize64 > maxSpreadsheetUnzipBytes || totalUncompressed > maxSpreadsheetUnzipBytes-entry.UncompressedSize64 {
			return badRequestError(ErrCodeCSVLimitExceeded, "Spreadsheet uncompressed size exceeds 32 MiB safety limit")
		}
		totalUncompressed += entry.UncompressedSize64

		lowerName := strings.ToLower(entry.Name)
		switch lowerName {
		case "xl/workbook.xml":
			hasWorkbook = true
		case "xl/vbaproject.bin":
			return badRequestError(ErrCodeInvalidSpreadsheet, "Macro-enabled workbooks (.xlsm) are not supported; save as .xlsx")
		case "[content_types].xml":
			hasContentTypes = true
			ctBytes, readErr := readZipEntryBounded(entry, maxSpreadsheetUnzipXML)
			if readErr != nil {
				return badRequestError(ErrCodeInvalidSpreadsheet, "Malformed [Content_Types].xml in .xlsx archive")
			}
			ctText := string(ctBytes)
			if strings.Contains(ctText, "macroEnabled") {
				isMacroEnabled = true
			}
			if !strings.Contains(ctText, "spreadsheetml.sheet") {
				return badRequestError(ErrCodeInvalidSpreadsheet, "Uploaded archive is not an Excel .xlsx workbook")
			}
		}
	}

	if isMacroEnabled {
		return badRequestError(ErrCodeInvalidSpreadsheet, "Macro-enabled workbooks (.xlsm) are not supported; save as .xlsx")
	}
	if !hasWorkbook || !hasContentTypes {
		return badRequestError(ErrCodeInvalidSpreadsheet, "Uploaded archive is not a valid .xlsx workbook")
	}
	return nil
}

func readZipEntryBounded(entry *zip.File, limit int64) (data []byte, err error) {
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		if cerr := rc.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()
	data, err = io.ReadAll(io.LimitReader(rc, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("entry %s exceeds limit", entry.Name)
	}
	return data, nil
}

func collectVisibleNonEmptySheets(f *excelize.File, sheets []string) ([]string, error) {
	out := make([]string, 0, len(sheets))
	for _, name := range sheets {
		visible, err := f.GetSheetVisible(name)
		if err != nil {
			return nil, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to inspect worksheet %q visibility: %v", name, err))
		}
		if !visible {
			continue
		}
		nonEmpty, err := isSheetNonEmpty(f, name)
		if err != nil {
			return nil, err
		}
		if nonEmpty {
			out = append(out, name)
		}
	}
	return out, nil
}

func isSheetNonEmpty(f *excelize.File, sheet string) (nonEmpty bool, err error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return false, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to stream worksheet %q: %v", sheet, err))
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	rawRowIdx := 0
	for rows.Next() {
		rawRowIdx++
		if rawRowIdx > maxSpreadsheetRawRows {
			return false, badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("Worksheet %q exceeds the %d raw row limit", sheet, maxSpreadsheetRawRows))
		}
		cols, colErr := rows.Columns()
		if colErr != nil {
			return false, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Malformed row in worksheet %q: %v", sheet, colErr))
		}
		if !isBlankRow(cols) {
			return true, nil
		}
	}
	if rErr := rows.Error(); rErr != nil {
		return false, badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to read worksheet %q: %v", sheet, rErr))
	}
	return false, nil
}

func extractNormalizedSheetCSV(f *excelize.File, sheet string) (csvOut string, err error) {
	wbProps, propsErr := f.GetWorkbookProps()
	date1904 := propsErr == nil && wbProps.Date1904 != nil && *wbProps.Date1904

	rows, err := f.Rows(sheet)
	if err != nil {
		return "", badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to read worksheet %q: %v", sheet, err))
	}
	defer func() {
		if cerr := rows.Close(); cerr != nil && err == nil {
			err = cerr
		}
	}()

	styleDateCache := make(map[int]bool)
	collected := make([][]string, 0)
	headerSeen := false
	nonEmptyDataRows := 0
	rawRowIdx := 0

	for rows.Next() {
		rawRowIdx++
		if rawRowIdx > maxSpreadsheetRawRows {
			return "", badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("Worksheet %q exceeds the %d raw row limit", sheet, maxSpreadsheetRawRows))
		}

		cols, colErr := rows.Columns()
		if colErr != nil {
			return "", badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Malformed row %d in worksheet %q: %v", rawRowIdx, sheet, colErr))
		}

		for colIdx, rawCell := range cols {
			trimmed := strings.TrimSpace(rawCell)
			if trimmed == "" {
				continue
			}
			if _, isErrTok := excelFormulaErrorTokens[strings.ToUpper(trimmed)]; isErrTok {
				return "", badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Worksheet %q row %d column %d contains Excel formula error %s", sheet, rawRowIdx, colIdx+1, trimmed))
			}
			if serial, ok := parseDateSerialCandidate(trimmed); ok {
				isDate, dateCheckErr := isCellDateFormatted(f, sheet, colIdx+1, rawRowIdx, styleDateCache)
				if dateCheckErr != nil {
					return "", dateCheckErr
				}
				if isDate {
					t, tErr := excelize.ExcelDateToTime(serial, date1904)
					if tErr == nil {
						cols[colIdx] = formatExcelDateTime(t)
					}
				}
			}
		}

		if !headerSeen {
			if isBlankRow(cols) {
				continue
			}
			cols = trimTrailingEmptyCells(cols)
			headerSeen = true
			collected = append(collected, cols)
			continue
		}

		if !isBlankRow(cols) {
			nonEmptyDataRows++
			if nonEmptyDataRows > MaxCSVRows {
				return "", badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("Spreadsheet contains more than %d data rows", MaxCSVRows))
			}
		}
		collected = append(collected, cols)
	}

	if rErr := rows.Error(); rErr != nil {
		return "", badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Unable to read worksheet %q: %v", sheet, rErr))
	}

	for len(collected) > 1 && isBlankRow(collected[len(collected)-1]) {
		collected = collected[:len(collected)-1]
	}
	if len(collected) == 0 {
		return "", badRequestError(ErrCodeInvalidSpreadsheet, fmt.Sprintf("Worksheet %q contains no header or data rows", sheet))
	}

	headerWidth := len(collected[0])
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	for rowIdx, row := range collected {
		normalized := normalizeRowWidth(row, headerWidth)
		if writeErr := w.Write(normalized); writeErr != nil {
			return "", fmt.Errorf("encode normalized csv row %d: %w", rowIdx+1, writeErr)
		}
	}
	w.Flush()
	if flushErr := w.Error(); flushErr != nil {
		return "", fmt.Errorf("flush normalized csv: %w", flushErr)
	}
	return buf.String(), nil
}

func isBlankRow(cols []string) bool {
	for _, c := range cols {
		if strings.TrimSpace(c) != "" {
			return false
		}
	}
	return true
}

func trimTrailingEmptyCells(cols []string) []string {
	end := len(cols)
	for end > 0 && strings.TrimSpace(cols[end-1]) == "" {
		end--
	}
	return cols[:end]
}

func normalizeRowWidth(row []string, headerWidth int) []string {
	if len(row) > headerWidth {
		trimmed := trimTrailingEmptyCells(row)
		if len(trimmed) >= headerWidth {
			return trimmed
		}
		row = trimmed
	}
	if len(row) == headerWidth {
		return row
	}
	padded := make([]string, headerWidth)
	copy(padded, row)
	return padded
}

func parseDateSerialCandidate(trimmed string) (float64, bool) {
	if len(trimmed) > 1 && trimmed[0] == '0' && trimmed[1] >= '0' && trimmed[1] <= '9' {
		return 0, false
	}
	if strings.ContainsAny(trimmed, "+-eE") {
		return 0, false
	}
	serial, err := strconv.ParseFloat(trimmed, 64)
	if err != nil || math.IsNaN(serial) || math.IsInf(serial, 0) {
		return 0, false
	}
	if serial < 1 || serial > maxExcelDateSerial {
		return 0, false
	}
	return serial, true
}

func isCellDateFormatted(f *excelize.File, sheet string, col1Based, row1Based int, cache map[int]bool) (bool, error) {
	cellRef, err := excelize.CoordinatesToCellName(col1Based, row1Based)
	if err != nil {
		return false, nil
	}
	styleID, err := f.GetCellStyle(sheet, cellRef)
	if err != nil || styleID == 0 {
		return false, nil
	}
	if cached, ok := cache[styleID]; ok {
		return cached, nil
	}
	st, err := f.GetStyle(styleID)
	if err != nil || st == nil {
		cache[styleID] = false
		return false, nil
	}
	isDate := isBuiltInDateNumFmt(st.NumFmt) || (st.CustomNumFmt != nil && isCustomDateFormat(*st.CustomNumFmt))
	cache[styleID] = isDate
	return isDate, nil
}

func isBuiltInDateNumFmt(numFmt int) bool {
	if numFmt >= 14 && numFmt <= 22 {
		return true
	}
	if numFmt >= 27 && numFmt <= 36 {
		return true
	}
	if numFmt >= 45 && numFmt <= 47 {
		return true
	}
	if numFmt >= 50 && numFmt <= 58 {
		return true
	}
	if numFmt >= 71 && numFmt <= 81 {
		return true
	}
	return false
}

func isCustomDateFormat(fmtCode string) bool {
	trimmed := strings.TrimSpace(fmtCode)
	if trimmed == "" || strings.EqualFold(trimmed, "General") || trimmed == "@" {
		return false
	}
	var cleaned strings.Builder
	inQuote := false
	inBracket := false
	bracketStart := 0
	escaped := false
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' || ch == '_' || ch == '*' {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '[' {
			inBracket = true
			bracketStart = i + 1
			continue
		}
		if ch == ']' {
			if inBracket {
				inner := strings.ToLower(trimmed[bracketStart:i])
				if inner == "h" || inner == "hh" || inner == "m" || inner == "mm" || inner == "s" || inner == "ss" {
					return true
				}
			}
			inBracket = false
			continue
		}
		if inBracket {
			continue
		}
		cleaned.WriteByte(ch)
	}
	lower := strings.ToLower(cleaned.String())
	return strings.ContainsAny(lower, "ydhs")
}

func formatExcelDateTime(t time.Time) string {
	utc := t.UTC()
	if utc.Hour() == 0 && utc.Minute() == 0 && utc.Second() == 0 && utc.Nanosecond() == 0 {
		return utc.Format("2006-01-02")
	}
	return utc.Format(time.RFC3339)
}
