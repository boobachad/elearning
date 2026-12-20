package ziputil

import (
	"archive/zip"
	"fmt"
	"io"
)

// ReadEntryBounded reads up to maxBytes from a zip entry, returning an error if
// the decompressed entry exceeds maxBytes or fails to close cleanly.
func ReadEntryBounded(entry *zip.File, maxBytes int64) (data []byte, retErr error) {
	rc, err := entry.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := rc.Close(); closeErr != nil && retErr == nil {
			retErr = fmt.Errorf("close zip entry %q: %w", entry.Name, closeErr)
		}
	}()
	data, err = io.ReadAll(io.LimitReader(rc, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("zip entry %q exceeds %d bytes", entry.Name, maxBytes)
	}
	return data, nil
}
