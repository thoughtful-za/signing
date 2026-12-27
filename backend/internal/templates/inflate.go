package templates

import (
	"bytes"
	"compress/zlib"
	"io"
)

func inflate(b []byte) ([]byte, error) {
	r, err := zlib.NewReader(bytes.NewReader(bytes.TrimSpace(b)))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(io.LimitReader(r, maxUncompressed+1))
}
