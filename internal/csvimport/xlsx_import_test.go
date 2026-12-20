package csvimport_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"github.com/boobachad/elearning/internal/academic"
	"github.com/boobachad/elearning/internal/apperr"
	"github.com/boobachad/elearning/internal/auth"
	"github.com/boobachad/elearning/internal/csvimport"
	"github.com/boobachad/elearning/internal/db/pgtest"
	"github.com/boobachad/elearning/internal/person"
)

func TestParseSpreadsheetSecurityBoundsAndNormalization(t *testing.T) {
	t.Parallel()

	// Reject non-.xlsx bytes (.xls OLE2, plain text, .ods zip, .xlsm macro workbook).
	for name, payload := range map[string][]byte{
		"plain_text": []byte("name,email\nAsha,asha@inst.edu\n"),
		"xls_ole2":   append([]byte{0xD0, 0xCF, 0x11, 0xE0, 0xA1, 0xB1, 0x1A, 0xE1}, make([]byte, 64)...),
		"ods_zip": func() []byte {
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			w, wErr := zw.Create("mimetype")
			mustTestOp(t, wErr, "ods mimetype create")
			_, writeErr := w.Write([]byte("application/vnd.oasis.opendocument.spreadsheet"))
			mustTestOp(t, writeErr, "ods mimetype write")
			mustTestOp(t, zw.Close(), "ods zip close")
			return buf.Bytes()
		}(),
		"xlsm_macro": func() []byte {
			f := excelize.NewFile()
			defer func() {
				mustTestOp(t, f.Close(), "xlsm source close")
			}()
			mustTestOp(t, f.SetCellValue("Sheet1", "A1", "name"), "xlsm set cell")
			raw, bufErr := f.WriteToBuffer()
			mustTestOp(t, bufErr, "xlsm WriteToBuffer")
			zr, zrErr := zip.NewReader(bytes.NewReader(raw.Bytes()), int64(raw.Len()))
			mustTestOp(t, zrErr, "xlsm zip.NewReader")
			var out bytes.Buffer
			zw := zip.NewWriter(&out)
			for _, zf := range zr.File {
				rc, openErr := zf.Open()
				mustTestOp(t, openErr, "xlsm entry open")
				var content bytes.Buffer
				_, readErr := content.ReadFrom(rc)
				mustTestOp(t, readErr, "xlsm entry read")
				mustTestOp(t, rc.Close(), "xlsm entry close")
				body := content.Bytes()
				if zf.Name == "[Content_Types].xml" {
					body = bytes.ReplaceAll(body,
						[]byte("application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"),
						[]byte("application/vnd.ms-excel.sheet.macroEnabled.main+xml"),
					)
				}
				w, createErr := zw.Create(zf.Name)
				mustTestOp(t, createErr, "xlsm out create")
				_, writeErr := w.Write(body)
				mustTestOp(t, writeErr, "xlsm out write")
			}
			vba, vbaErr := zw.Create("xl/vbaProject.bin")
			mustTestOp(t, vbaErr, "xlsm vba create")
			_, writeVbaErr := vba.Write([]byte("macro"))
			mustTestOp(t, writeVbaErr, "xlsm vba write")
			mustTestOp(t, zw.Close(), "xlsm zip close")
			return out.Bytes()
		}(),
	} {
		_, err := csvimport.ParseSpreadsheet(bytes.NewReader(payload), "")
		cErr, ok := apperr.As(err)
		if !ok || cErr.Code != csvimport.ErrCodeInvalidSpreadsheet {
			t.Fatalf("%s: expected INVALID_SPREADSHEET, got %v", name, err)
		}
	}

	// Reject oversized > 5 MiB payload with CSV_LIMIT_EXCEEDED.
	oversized := append([]byte("PK\x03\x04"), make([]byte, csvimport.MaxCSVBytes+10)...)
	_, err := csvimport.ParseSpreadsheet(bytes.NewReader(oversized), "")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("oversized: expected CSV_LIMIT_EXCEEDED, got %v", err)
	}

	// Reject every Excel formula error token.
	for _, errTok := range []string{"#REF!", "#NAME?", "#VALUE!", "#N/A", "#DIV/0!", "#NUM!", "#NULL!", "#SPILL!", "#CALC!"} {
		f := excelize.NewFile()
		mustTestOp(t, f.SetCellValue("Sheet1", "A1", "name"), "errTok header")
		mustTestOp(t, f.SetCellValue("Sheet1", "A2", errTok), "errTok cell")
		buf, wErr := f.WriteToBuffer()
		mustTestOp(t, f.Close(), "errTok close")
		if wErr != nil {
			t.Fatalf("WriteToBuffer(%s): %v", errTok, wErr)
		}
		_, pErr := csvimport.ParseSpreadsheet(bytes.NewReader(buf.Bytes()), "")
		if cErr, ok := apperr.As(pErr); !ok || cErr.Code != csvimport.ErrCodeInvalidSpreadsheet {
			t.Fatalf("formula error %s: expected INVALID_SPREADSHEET, got %v", errTok, pErr)
		}
	}

	// Multi-sheet handling: ignores hidden and empty visible tabs; fails closed on >1 visible non-empty tab.
	multi := excelize.NewFile()
	mustTestOp(t, multi.SetSheetName("Sheet1", "Students"), "rename sheet1")
	mustTestOp(t, multi.SetCellValue("Students", "A1", "name"), "students A1")
	mustTestOp(t, multi.SetCellValue("Students", "A2", "Asha"), "students A2")
	_, sErr := multi.NewSheet("Instructors")
	mustTestOp(t, sErr, "new sheet Instructors")
	mustTestOp(t, multi.SetCellValue("Instructors", "A1", "name"), "instructors A1")
	mustTestOp(t, multi.SetCellValue("Instructors", "A2", "Prof"), "instructors A2")
	_, sErr = multi.NewSheet("EmptyVisible")
	mustTestOp(t, sErr, "new sheet EmptyVisible")
	_, sErr = multi.NewSheet("HiddenMeta")
	mustTestOp(t, sErr, "new sheet HiddenMeta")
	mustTestOp(t, multi.SetCellValue("HiddenMeta", "A1", "secret"), "hidden A1")
	mustTestOp(t, multi.SetSheetVisible("HiddenMeta", false), "hide sheet")
	multiBuf, bufErr := multi.WriteToBuffer()
	mustTestOp(t, bufErr, "multi WriteToBuffer")
	mustTestOp(t, multi.Close(), "multi close")

	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(multiBuf.Bytes()), "")
	cErr, ok := errors.AsType[*csvimport.AmbiguousWorkbookSheetsError](err)
	if !ok || cErr.Err.Code != csvimport.ErrCodeAmbiguousWorkbookSheets {
		t.Fatalf("expected AMBIGUOUS_WORKBOOK_SHEETS, got %v", err)
	}
	if len(cErr.SheetNames) != 2 || cErr.SheetNames[0] != "Students" || cErr.SheetNames[1] != "Instructors" {
		t.Fatalf("expected visible non-empty sheets [Students Instructors], got %+v", cErr.SheetNames)
	}

	// Explicit sheet_name selects requested sheet (even hidden) and unknown sheet_name fails.
	resSel, err := csvimport.ParseSpreadsheet(bytes.NewReader(multiBuf.Bytes()), "Instructors")
	if err != nil || resSel.SelectedSheet != "Instructors" || !strings.Contains(resSel.CSVText, "Prof") {
		t.Fatalf("expected Instructors sheet parsed, got res=%+v err=%v", resSel, err)
	}
	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(multiBuf.Bytes()), "HiddenMeta")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeInvalidSpreadsheet {
		t.Fatalf("expected INVALID_SPREADSHEET for hidden sheet, got %v", err)
	}
	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(multiBuf.Bytes()), "DoesNotExist")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeInvalidSpreadsheet {
		t.Fatalf("expected INVALID_SPREADSHEET for missing sheet_name, got %v", err)
	}

	// 13-digit ID verbatim preservation, Date1900 & Date1904 serial conversion, short-row padding, trailing blank trimming.
	use1904 := true
	wb1904 := excelize.NewFile()
	mustTestOp(t, wb1904.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &use1904}), "set Date1904")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "A1", "enrollment_number"), "1904 A1")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "B1", "effective_from"), "1904 B1")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "C1", "started_at"), "1904 C1")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "D1", "phone"), "1904 D1")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "E1", "error_code"), "1904 E1")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "F1", "error_message"), "1904 F1")

	// Row 2: 13-digit ID stored as string, pure date serial (1904), datetime serial (1904), '+ phone, short/trailing cells.
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "A2", "2603031050001"), "1904 A2")
	dateStyle, stErr := wb1904.NewStyle(&excelize.Style{NumFmt: 14})
	mustTestOp(t, stErr, "date style")
	dtStyle, dtStErr := wb1904.NewStyle(&excelize.Style{NumFmt: 22})
	mustTestOp(t, dtStErr, "datetime style")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "B2", 44743), "1904 B2")
	mustTestOp(t, wb1904.SetCellStyle("Sheet1", "B2", "B2", dateStyle), "1904 B2 style")
	mustTestOp(t, wb1904.SetCellValue("Sheet1", "C2", 44743.375), "1904 C2")
	mustTestOp(t, wb1904.SetCellStyle("Sheet1", "C2", "C2", dtStyle), "1904 C2 style")
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "D2", "'+91-9876543210"), "1904 D2")
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "E2", "INVALID_INPUT"), "1904 E2")
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "F2", "prior error"), "1904 F2")
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "A3", "2603031050002"), "1904 A3")
	mustTestOp(t, wb1904.SetCellStr("Sheet1", "A4", ""), "1904 A4")
	wb1904Buf, wbBufErr := wb1904.WriteToBuffer()
	mustTestOp(t, wbBufErr, "1904 WriteToBuffer")
	mustTestOp(t, wb1904.Close(), "1904 close")

	parsed1904, err := csvimport.ParseSpreadsheet(bytes.NewReader(wb1904Buf.Bytes()), "")
	if err != nil {
		t.Fatalf("ParseSpreadsheet 1904: %v", err)
	}
	recs, rErr := csv.NewReader(strings.NewReader(parsed1904.CSVText)).ReadAll()
	if rErr != nil {
		t.Fatalf("read normalized CSV: %v", rErr)
	}
	if len(recs) != 3 {
		t.Fatalf("expected 3 rows (header + 2 data, trailing blank trimmed), got %d: %+v", len(recs), recs)
	}
	if recs[1][0] != "2603031050001" {
		t.Fatalf("expected 13-digit ID preserved verbatim, got %q", recs[1][0])
	}
	if recs[1][3] != "'+91-9876543210" {
		t.Fatalf("expected '+ phone preserved in normalized CSV, got %q", recs[1][3])
	}
	wantDate, err := excelize.ExcelDateToTime(44743, true)
	mustTestOp(t, err, "ExcelDateToTime pure")
	if recs[1][1] != wantDate.UTC().Format("2006-01-02") {
		t.Fatalf("expected 1904 pure date %q, got %q", wantDate.UTC().Format("2006-01-02"), recs[1][1])
	}
	wantDT, err := excelize.ExcelDateToTime(44743.375, true)
	mustTestOp(t, err, "ExcelDateToTime dt")
	if recs[1][2] != wantDT.UTC().Format(time.RFC3339) {
		t.Fatalf("expected 1904 datetime %q, got %q", wantDT.UTC().Format(time.RFC3339), recs[1][2])
	}
	if len(recs[2]) != 6 {
		t.Fatalf("expected short row padded to header width 6, got %d (%+v)", len(recs[2]), recs[2])
	}

	// Row limit: > 5,000 non-empty data rows rejected with CSV_LIMIT_EXCEEDED.
	tooMany := excelize.NewFile()
	mustTestOp(t, tooMany.SetCellValue("Sheet1", "A1", "name"), "tooMany A1")
	for i := 2; i <= csvimport.MaxCSVRows+2; i++ {
		cell, cErr := excelize.CoordinatesToCellName(1, i)
		mustTestOp(t, cErr, "tooMany coord")
		mustTestOp(t, tooMany.SetCellValue("Sheet1", cell, "Student"), "tooMany cell")
	}
	tooManyBuf, tmErr := tooMany.WriteToBuffer()
	mustTestOp(t, tmErr, "tooMany WriteToBuffer")
	mustTestOp(t, tooMany.Close(), "tooMany close")
	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(tooManyBuf.Bytes()), "")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED for >5000 rows, got %v", err)
	}

	// Sparse row guard: > 10,000 raw rows rejected with CSV_LIMIT_EXCEEDED.
	sparse := excelize.NewFile()
	mustTestOp(t, sparse.SetCellValue("Sheet1", "A1", "name"), "sparse A1")
	mustTestOp(t, sparse.SetCellValue("Sheet1", "A10002", "tail"), "sparse A10002")
	sparseBuf, spErr := sparse.WriteToBuffer()
	mustTestOp(t, spErr, "sparse WriteToBuffer")
	mustTestOp(t, sparse.Close(), "sparse close")
	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(sparseBuf.Bytes()), "")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED for >10000 sparse rows, got %v", err)
	}

	// Valid formula cell with cached <v> reads cached value without invoking formula evaluation.
	formulaWB := excelize.NewFile()
	mustTestOp(t, formulaWB.SetCellValue("Sheet1", "A1", "name"), "formula A1")
	mustTestOp(t, formulaWB.SetCellValue("Sheet1", "A2", "placeholder"), "formula A2")
	formulaRaw, fBufErr := formulaWB.WriteToBuffer()
	mustTestOp(t, fBufErr, "formula WriteToBuffer")
	mustTestOp(t, formulaWB.Close(), "formula close")
	formulaZR, fZrErr := zip.NewReader(bytes.NewReader(formulaRaw.Bytes()), int64(formulaRaw.Len()))
	mustTestOp(t, fZrErr, "formula zip.NewReader")
	var formulaPatched bytes.Buffer
	formulaZW := zip.NewWriter(&formulaPatched)
	for _, zf := range formulaZR.File {
		rc, openErr := zf.Open()
		mustTestOp(t, openErr, "formula entry open")
		var content bytes.Buffer
		_, readErr := content.ReadFrom(rc)
		mustTestOp(t, readErr, "formula entry read")
		mustTestOp(t, rc.Close(), "formula entry close")
		body := content.Bytes()
		if zf.Name == "xl/worksheets/sheet1.xml" {
			// Replace A2 cell XML with an unimplemented formula + cached <v>.
			startIdx := bytes.Index(body, []byte(`<c r="A2"`))
			endOffset := bytes.Index(body[startIdx:], []byte(`</c>`))
			if startIdx < 0 || endOffset < 0 {
				t.Fatalf("failed to locate A2 cell in sheet1.xml: %s", body)
			}
			replacement := []byte(`<c r="A2" t="str"><f>UNKNOWN_FUNC()</f><v>cached-value</v></c>`)
			var updated bytes.Buffer
			updated.Write(body[:startIdx])
			updated.Write(replacement)
			updated.Write(body[startIdx+endOffset+len(`</c>`):])
			body = updated.Bytes()
		}
		w, cErr := formulaZW.Create(zf.Name)
		mustTestOp(t, cErr, "formula out create")
		_, wErr := w.Write(body)
		mustTestOp(t, wErr, "formula out write")
	}
	mustTestOp(t, formulaZW.Close(), "formula zip close")

	formulaRes, err := csvimport.ParseSpreadsheet(bytes.NewReader(formulaPatched.Bytes()), "")
	if err != nil {
		t.Fatalf("ParseSpreadsheet formula cached <v>: %v", err)
	}
	if formulaRes.CSVText != "name\ncached-value\n" {
		t.Fatalf("expected cached formula value without CalcCellValue, got %q", formulaRes.CSVText)
	}

	// Compressed < 5 MiB .xlsx archive exceeding 32 MiB uncompressed size limit is rejected with CSV_LIMIT_EXCEEDED.
	bombZR, bZrErr := zip.NewReader(bytes.NewReader(formulaRaw.Bytes()), int64(formulaRaw.Len()))
	mustTestOp(t, bZrErr, "bomb zip.NewReader")
	var bombBuf bytes.Buffer
	bombZW := zip.NewWriter(&bombBuf)
	for _, zf := range bombZR.File {
		rc, openErr := zf.Open()
		mustTestOp(t, openErr, "bomb entry open")
		var content bytes.Buffer
		_, readErr := content.ReadFrom(rc)
		mustTestOp(t, readErr, "bomb entry read")
		mustTestOp(t, rc.Close(), "bomb entry close")
		w, cErr := bombZW.Create(zf.Name)
		mustTestOp(t, cErr, "bomb copy create")
		_, wErr := w.Write(content.Bytes())
		mustTestOp(t, wErr, "bomb copy write")
	}
	padEntry, padErr := bombZW.CreateHeader(&zip.FileHeader{
		Name:   "xl/media/pad.bin",
		Method: zip.Deflate,
	})
	mustTestOp(t, padErr, "bomb pad create")
	zeroChunk := make([]byte, 1<<20)
	for range 33 {
		_, wErr := padEntry.Write(zeroChunk)
		mustTestOp(t, wErr, "bomb pad write")
	}
	mustTestOp(t, bombZW.Close(), "bomb zip close")
	if bombBuf.Len() >= csvimport.MaxCSVBytes {
		t.Fatalf("expected compressed bomb < 5 MiB, got %d", bombBuf.Len())
	}
	_, err = csvimport.ParseSpreadsheet(bytes.NewReader(bombBuf.Bytes()), "")
	if cErr, ok := apperr.As(err); !ok || cErr.Code != csvimport.ErrCodeCSVLimitExceeded {
		t.Fatalf("expected CSV_LIMIT_EXCEEDED for >32 MiB uncompressed zip bomb, got %v", err)
	}
}

func TestBuildTemplateXLSXAndDownloadTemplateXLSX(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	seedHierarchy(t, acadSvc)
	svc, svcErr17 := csvimport.NewService(pool, acadSvc, time.UTC)
	if svcErr17 != nil {
		panic(svcErr17)
	}

	filename, raw, err := svc.DownloadTemplateXLSX(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, map[string]string{"college": "ENG"})
	if err != nil {
		t.Fatalf("DownloadTemplateXLSX: %v", err)
	}
	if filename != "student_onboarding_template.xlsx" {
		t.Fatalf("unexpected xlsx filename %q", filename)
	}
	if len(raw) < 4 || string(raw[:4]) != "PK\x03\x04" {
		t.Fatalf("expected PK zip signature in xlsx template")
	}

	f, err := excelize.OpenReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("open template xlsx: %v", err)
	}
	defer func() {
		mustTestOp(t, f.Close(), "template xlsx close")
	}()

	rows, err := f.GetRows("Sheet1")
	if err != nil || len(rows) == 0 {
		t.Fatalf("GetRows: %v", err)
	}
	joined := strings.Join(rows[0], ",")
	if strings.Contains(joined, "college") || !strings.Contains(joined, "enrollment_number") || !strings.Contains(joined, "batch") {
		t.Fatalf("expected pinned 'college' omitted and enrollment_number/batch present, got %q", joined)
	}

	// Verify @ Text number format (NumFmt 49 or CustomNumFmt "@") on data row cells.
	for colIdx := 1; colIdx <= len(rows[0]); colIdx++ {
		cell, cErr := excelize.CoordinatesToCellName(colIdx, 2)
		mustTestOp(t, cErr, "template cell coord")
		styleID, sErr := f.GetCellStyle("Sheet1", cell)
		if sErr != nil {
			t.Fatalf("GetCellStyle(%s): %v", cell, sErr)
		}
		st, stErr := f.GetStyle(styleID)
		if stErr != nil {
			t.Fatalf("GetStyle(%d): %v", styleID, stErr)
		}
		isTextFmt := st.NumFmt == 49 || (st.CustomNumFmt != nil && *st.CustomNumFmt == "@")
		if !isTextFmt {
			t.Fatalf("column %s expected @ Text format (NumFmt 49), got NumFmt=%d CustomNumFmt=%v", cell, st.NumFmt, st.CustomNumFmt)
		}
	}
}

func TestXLSXErrorReuploadRoundTripWithPhoneAndIgnoredColumns(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := pgtest.NewPool(t)
	acadSvc := academic.NewService(pool, time.UTC)
	pSvc, svcErr18 := person.NewService(pool, time.UTC)
	if svcErr18 != nil {
		panic(svcErr18)
	}
	seedHierarchy(t, acadSvc)
	svc, svcErr19 := csvimport.NewService(pool, acadSvc, time.UTC)
	if svcErr19 != nil {
		panic(svcErr19)
	}

	now := time.Now().UTC()
	todayPureDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	use1904 := true
	wb := excelize.NewFile()
	mustTestOp(t, wb.SetWorkbookProps(&excelize.WorkbookPropsOptions{Date1904: &use1904}), "set Date1904")
	headers := []string{
		"name", "email", "phone", "enrollment_number",
		"college", "specialization", "batch", "semester",
		"effective_from", "error_code", "error_message",
	}
	for i, h := range headers {
		cell, cErr := excelize.CoordinatesToCellName(i+1, 1)
		mustTestOp(t, cErr, "header coord")
		mustTestOp(t, wb.SetCellStr("Sheet1", cell, h), "header cell")
	}
	mustTestOp(t, wb.SetCellStr("Sheet1", "A2", "Riya XLSX"), "name")
	mustTestOp(t, wb.SetCellStr("Sheet1", "B2", "riya.roundtrip@inst.edu"), "email")
	mustTestOp(t, wb.SetCellStr("Sheet1", "C2", "'+91-9876543210"), "phone")
	mustTestOp(t, wb.SetCellStr("Sheet1", "D2", "2603031050001"), "enrollment")
	mustTestOp(t, wb.SetCellStr("Sheet1", "E2", "ENG"), "college")
	mustTestOp(t, wb.SetCellStr("Sheet1", "F2", ""), "specialization")
	mustTestOp(t, wb.SetCellStr("Sheet1", "G2", "2026"), "batch")
	mustTestOp(t, wb.SetCellStr("Sheet1", "H2", "S1"), "semester")
	dateStyle, stErr := wb.NewStyle(&excelize.Style{NumFmt: 14})
	mustTestOp(t, stErr, "date style")
	mustTestOp(t, wb.SetCellValue("Sheet1", "I2", todayPureDate), "effective_from")
	mustTestOp(t, wb.SetCellStyle("Sheet1", "I2", "I2", dateStyle), "effective_from style")
	mustTestOp(t, wb.SetCellStr("Sheet1", "J2", "INVALID_INPUT"), "error_code")
	mustTestOp(t, wb.SetCellStr("Sheet1", "K2", "prior error"), "error_message")
	wbBuf, bufErr := wb.WriteToBuffer()
	mustTestOp(t, bufErr, "WriteToBuffer")
	mustTestOp(t, wb.Close(), "wb close")

	parsed, err := csvimport.ParseSpreadsheet(bytes.NewReader(wbBuf.Bytes()), "")
	if err != nil {
		t.Fatalf("ParseSpreadsheet: %v", err)
	}

	pre, err := svc.Preflight(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, parsed.CSVText, nil, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Preflight from parsed xlsx: %v", err)
	}
	if pre.ValidRows != 1 || pre.InvalidRows != 0 || len(pre.IgnoredColumns) != 2 {
		t.Fatalf("expected 1 valid row and 2 ignored error columns, got %+v", pre)
	}

	execRes, err := svc.Execute(ctx, auth.RoleManagement, csvimport.OpStudentOnboarding, parsed.CSVText, nil, true, false, csvimport.ImportOptions{})
	if err != nil {
		t.Fatalf("Execute from parsed xlsx: %v", err)
	}
	if execRes.SucceededRows != 1 || execRes.FailedRows != 0 || len(execRes.IgnoredColumns) != 2 {
		t.Fatalf("expected 1 succeeded row and 2 ignored error columns, got %+v", execRes)
	}

	people, err := pSvc.ListPeople(ctx, "riya.roundtrip@inst.edu", "ACTIVE")
	if err != nil || len(people) != 1 {
		t.Fatalf("ListPeople: %+v err=%v", people, err)
	}
	if people[0].Phone == nil || *people[0].Phone != "+91-9876543210" {
		t.Fatalf("expected stored phone '+91-9876543210' after unescaping, got %v", people[0].Phone)
	}
	if people[0].EnrollmentNumber == nil || *people[0].EnrollmentNumber != "2603031050001" {
		t.Fatalf("expected stored 13-digit enrollment_number '2603031050001', got %v", people[0].EnrollmentNumber)
	}
}
