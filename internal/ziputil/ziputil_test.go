package ziputil_test

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/boobachad/elearning/internal/ziputil"
)

func buildTestZip(t *testing.T, name, content string) *zip.File {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatalf("create zip entry: %v", err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		t.Fatalf("write zip entry: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("open zip reader: %v", err)
	}
	return zr.File[0]
}

func TestReadEntryBounded(t *testing.T) {
	entry := buildTestZip(t, "hello.txt", "hello world")

	got, err := ziputil.ReadEntryBounded(entry, 11)
	if err != nil {
		t.Fatalf("expected success at exact limit, got %v", err)
	}
	if string(got) != "hello world" {
		t.Fatalf("unexpected content: %q", string(got))
	}

	if _, err := ziputil.ReadEntryBounded(entry, 5); err == nil {
		t.Fatal("expected error when entry exceeds maxBytes")
	}
}
