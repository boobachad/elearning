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

const (
	// MaxCSVBytes is the 5 MiB raw csv_text payload ceiling.
	MaxCSVBytes = 5 * 1024 * 1024
	// MaxCSVRows is the 5,000 data row ceiling per import request.
	MaxCSVRows = 5000
)

// ParseCSVWithMapping strips UTF-8 BOM, enforces size/row limits, resolves headers
// order-independently with optional column_mapping, records unrecognized columns in
// ignoredColumns, and strips a single leading "'" before "+" on phone cells when
// re-uploading an error_csv (both error_code and error_message ignored).
func ParseCSVWithMapping(
	csvText string,
	requiredHeaders []string,
	optionalHeaders []string,
	knownHeaders []string,
	columnMapping map[string]string,
) ([]parsedCSVRow, []string, error) {
	if len(csvText) > MaxCSVBytes {
		return nil, nil, badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("CSV payload exceeds %d bytes (5 MiB) limit", MaxCSVBytes))
	}

	cleaned := StripBOM(csvText)
	if strings.TrimSpace(cleaned) == "" {
		return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("CSV header row is missing; expected [%s]", strings.Join(requiredHeaders, ", ")))
	}

	reader := csv.NewReader(strings.NewReader(cleaned))
	reader.FieldsPerRecord = -1
	records, err := reader.ReadAll()
	if err != nil {
		return nil, nil, badRequestError(ErrCodeInvalidCSVFormat, fmt.Sprintf("Malformed CSV input: %v", err))
	}
	if len(records) == 0 {
		return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("CSV header row is missing; expected [%s]", strings.Join(requiredHeaders, ", ")))
	}

	dataRowCount := len(records) - 1
	if dataRowCount > MaxCSVRows {
		return nil, nil, badRequestError(ErrCodeCSVLimitExceeded, fmt.Sprintf("CSV contains %d data rows, exceeding the %d row limit", dataRowCount, MaxCSVRows))
	}

	normMap := make(map[string]string, len(columnMapping))
	seenTargets := make(map[string]struct{}, len(columnMapping))
	for raw, target := range columnMapping {
		rawKey := strings.ToLower(strings.TrimSpace(raw))
		targetTrim := strings.TrimSpace(target)
		if rawKey == "" || targetTrim == "" {
			continue
		}
		if _, dupRaw := normMap[rawKey]; dupRaw {
			return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("Duplicate source header %q in column_mapping", strings.TrimSpace(raw)))
		}
		targetLower := strings.ToLower(targetTrim)
		if _, dupTarget := seenTargets[targetLower]; dupTarget {
			return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("Duplicate canonical target %q in column_mapping", targetTrim))
		}
		seenTargets[targetLower] = struct{}{}
		normMap[rawKey] = targetTrim
	}

	knownByLower := make(map[string]string, len(requiredHeaders)+len(optionalHeaders)+len(knownHeaders))
	for _, h := range knownHeaders {
		knownByLower[strings.ToLower(h)] = h
	}
	for _, h := range optionalHeaders {
		knownByLower[strings.ToLower(h)] = h
	}
	for _, h := range requiredHeaders {
		knownByLower[strings.ToLower(h)] = h
	}

	actualHeaders := records[0]
	colToCanonical := make([]string, len(actualHeaders))
	seenCanonical := make(map[string]struct{}, len(actualHeaders))
	ignoredColumns := make([]string, 0)

	for i, raw := range actualHeaders {
		hdr := strings.TrimSpace(StripBOM(raw))
		if hdr == "" {
			return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("CSV header at column %d is empty", i+1))
		}
		target := hdr
		if mapped, ok := normMap[strings.ToLower(hdr)]; ok {
			target = mapped
		}
		targetLower := strings.ToLower(target)
		if canonical, ok := knownByLower[targetLower]; ok {
			if _, dup := seenCanonical[targetLower]; dup {
				return nil, nil, badRequestError(ErrCodeInvalidCSVHeaders, fmt.Sprintf("Duplicate canonical column %q", canonical))
			}
			seenCanonical[targetLower] = struct{}{}
			colToCanonical[i] = canonical
		} else {
			ignoredColumns = append(ignoredColumns, hdr)
		}
	}

	missing := make([]string, 0)
	for _, req := range requiredHeaders {
		if _, ok := seenCanonical[strings.ToLower(req)]; !ok {
			missing = append(missing, req)
		}
	}
	if len(missing) > 0 {
		return nil, nil, badRequestError(
			ErrCodeInvalidCSVHeaders,
			fmt.Sprintf("Missing required CSV header(s): [%s]", strings.Join(missing, ", ")),
		)
	}

	hasErrorCode := false
	hasErrorMsg := false
	for _, col := range ignoredColumns {
		if strings.EqualFold(col, "error_code") {
			hasErrorCode = true
		} else if strings.EqualFold(col, "error_message") {
			hasErrorMsg = true
		}
	}
	isErrorCSVReupload := hasErrorCode && hasErrorMsg

	rows := make([]parsedCSVRow, 0, dataRowCount)
	for idx, rec := range records[1:] {
		rowNum := idx + 1
		values := make(map[string]string, len(seenCanonical))
		for i, canonical := range colToCanonical {
			if canonical == "" {
				continue
			}
			val := ""
			if i < len(rec) {
				val = strings.TrimSpace(rec[i])
			}
			if isErrorCSVReupload && canonical == "phone" && strings.HasPrefix(val, "'+") {
				val = val[1:]
			}
			values[canonical] = val
		}
		var colErr string
		if len(rec) != len(actualHeaders) {
			colErr = fmt.Sprintf("Row %d has %d columns; expected %d", rowNum, len(rec), len(actualHeaders))
		}
		rows = append(rows, parsedCSVRow{
			rowNumber: rowNum,
			values:    values,
			colErr:    colErr,
		})
	}
	return rows, ignoredColumns, nil
}
