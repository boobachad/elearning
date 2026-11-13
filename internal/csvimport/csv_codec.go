package csvimport

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"strings"
)

// UTF8BOM is prepended to CSV downloads for reliable Excel UTF-8 decoding.
const UTF8BOM = "\xEF\xBB\xBF"

// StripBOM removes a leading UTF-8 byte order mark if present.
func StripBOM(raw string) string {
	return strings.TrimPrefix(raw, UTF8BOM)
}

// SanitizeCSVCell prefixes a single quote before leading OWASP CSV formula triggers
// (=, +, -, @, \t, \r) to prevent spreadsheet formula injection on export.
func SanitizeCSVCell(cell string) string {
	if cell == "" {
		return ""
	}
	if isFormulaTrigger(cell[0]) {
		return "'" + cell
	}
	trimmedLeft := strings.TrimLeft(cell, " ")
	if trimmedLeft != "" && isFormulaTrigger(trimmedLeft[0]) {
		return "'" + cell
	}
	return cell
}

func isFormulaTrigger(b byte) bool {
	switch b {
	case '=', '+', '-', '@', '\t', '\r':
		return true
	default:
		return false
	}
}

// BuildTemplateCSV encodes a UTF-8 BOM-prefixed CSV file containing the header row.
func BuildTemplateCSV(headers []string) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(UTF8BOM)

	w := csv.NewWriter(&buf)
	sanitized := make([]string, len(headers))
	for i, h := range headers {
		sanitized[i] = SanitizeCSVCell(h)
	}
	if err := w.Write(sanitized); err != nil {
		return "", fmt.Errorf("write csv template header: %w", err)
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("flush csv template: %w", err)
	}
	return buf.String(), nil
}

// BuildErrorCSV encodes a UTF-8 BOM-prefixed, formula-sanitized CSV report of failed rows.
func BuildErrorCSV(headers []string, failedRows []ExecuteRow) (string, error) {
	var buf bytes.Buffer
	buf.WriteString(UTF8BOM)

	w := csv.NewWriter(&buf)
	headerRow := make([]string, 0, len(headers)+2)
	for _, h := range headers {
		headerRow = append(headerRow, SanitizeCSVCell(h))
	}
	headerRow = append(headerRow, "error_code", "error_message")
	if err := w.Write(headerRow); err != nil {
		return "", fmt.Errorf("write error csv header: %w", err)
	}

	for _, row := range failedRows {
		record := make([]string, 0, len(headers)+2)
		for _, h := range headers {
			record = append(record, SanitizeCSVCell(row.Values[h]))
		}
		errCode := ""
		if row.ErrorCode != nil {
			errCode = *row.ErrorCode
		}
		errMsg := ""
		if row.ErrorMessage != nil {
			errMsg = *row.ErrorMessage
		}
		record = append(record, SanitizeCSVCell(errCode), SanitizeCSVCell(errMsg))
		if err := w.Write(record); err != nil {
			return "", fmt.Errorf("write error csv row %d: %w", row.RowNumber, err)
		}
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return "", fmt.Errorf("flush error csv: %w", err)
	}
	return buf.String(), nil
}

// ParseAndValidateHeaders strips UTF-8 BOM, parses CSV records, and enforces exact
// case-insensitive trimmed header parity with expectedHeaders.
func ParseAndValidateHeaders(csvText string, expectedHeaders []string) ([]parsedCSVRow, error) {
	cleaned := StripBOM(csvText)
	if strings.TrimSpace(cleaned) == "" {
		return nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("CSV header row is missing; expected [%s]", strings.Join(expectedHeaders, ", ")))
	}

	reader := csv.NewReader(strings.NewReader(cleaned))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, badRequestError(ErrCodeInvalidCSVFormat, fmt.Sprintf("Malformed CSV input: %v", err))
	}
	if len(records) == 0 {
		return nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("CSV header row is missing; expected [%s]", strings.Join(expectedHeaders, ", ")))
	}

	actualHeaders := records[0]
	if len(actualHeaders) != len(expectedHeaders) {
		return nil, badRequestError(
			ErrCodeInvalidCSVHeaders,
			fmt.Sprintf("CSV headers mismatch: expected [%s], got [%s]", strings.Join(expectedHeaders, ", "), strings.Join(trimAll(actualHeaders), ", ")),
		)
	}
	for i, expected := range expectedHeaders {
		actual := strings.TrimSpace(StripBOM(actualHeaders[i]))
		if !strings.EqualFold(actual, expected) {
			return nil, badRequestError(
				ErrCodeInvalidCSVHeaders,
				fmt.Sprintf("CSV header mismatch at column %d: expected %q, got %q", i+1, expected, actual),
			)
		}
	}

	rows := make([]parsedCSVRow, 0, len(records)-1)
	for idx, rec := range records[1:] {
		rowNum := idx + 1
		values := make(map[string]string, len(expectedHeaders))
		for i, hdr := range expectedHeaders {
			if i < len(rec) {
				values[hdr] = strings.TrimSpace(rec[i])
			} else {
				values[hdr] = ""
			}
		}
		var colErr string
		if len(rec) != len(expectedHeaders) {
			colErr = fmt.Sprintf("Row %d has %d columns; expected %d", rowNum, len(rec), len(expectedHeaders))
		}
		rows = append(rows, parsedCSVRow{
			rowNumber: rowNum,
			values:    values,
			colErr:    colErr,
		})
	}
	return rows, nil
}

func trimAll(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = strings.TrimSpace(s)
	}
	return out
}
