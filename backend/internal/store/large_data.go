package store

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"strings"
)

// DynamoDB items are limited to 400 KB. Template JSON escapes <, > and & as
// \u003c and similar, so a long template can pass that limit. Large template
// records are stored gzip-compressed, inline when the compressed form fits and
// in blob storage (S3) when it does not. Records written before this change are
// plain JSON and stay readable, and small templates are still written as plain
// JSON so an older version of the code can read them after a rollback.
const (
	// largeDataInlineLimit is the largest Data string kept as plain JSON.
	largeDataInlineLimit = 300_000
	// largeDataStoredLimit is the largest Data string written to DynamoDB.
	largeDataStoredLimit = 380_000
	gzPrefix             = "gz1:"
	s3gzPrefix           = "s3gz1:"
	maxInflatedData      = 64 << 20
)

// ErrLargeDataUnavailable is returned when a compressed record kept in blob
// storage cannot be read.
var ErrLargeDataUnavailable = errors.New("stored document could not be loaded")

func gzCompress(b []byte) ([]byte, error) {
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(b); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func gzDecompress(b []byte) ([]byte, error) {
	zr, err := gzip.NewReader(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	return io.ReadAll(io.LimitReader(zr, maxInflatedData))
}

func templateBlobKey(businessID, id string) string {
	return "template-data/" + businessID + "/" + id + ".json.gz"
}

// packLargeData returns the Data string to store for a template record.
func (d *Dynamo) packLargeData(ctx context.Context, businessID, id, data string) (string, error) {
	if len(data) <= largeDataInlineLimit {
		return data, nil
	}
	gz, err := gzCompress([]byte(data))
	if err != nil {
		return "", err
	}
	inline := gzPrefix + base64.StdEncoding.EncodeToString(gz)
	if len(inline) <= largeDataStoredLimit {
		return inline, nil
	}
	key := templateBlobKey(businessID, id)
	if err := d.PutBlob(ctx, Blob{Key: key, ContentType: "application/gzip", Bytes: gz}); err != nil {
		return "", err
	}
	return s3gzPrefix + key, nil
}

// unpackLargeData returns the plain JSON for a stored Data string.
func (d *Dynamo) unpackLargeData(ctx context.Context, data string) (string, error) {
	switch {
	case strings.HasPrefix(data, gzPrefix):
		gz, err := base64.StdEncoding.DecodeString(data[len(gzPrefix):])
		if err != nil {
			return "", err
		}
		raw, err := gzDecompress(gz)
		return string(raw), err
	case strings.HasPrefix(data, s3gzPrefix):
		b, err := d.GetBlob(ctx, data[len(s3gzPrefix):])
		if err != nil {
			if errors.Is(err, ErrNotFound) {
				return "", ErrLargeDataUnavailable
			}
			return "", err
		}
		raw, err := gzDecompress(b.Bytes)
		return string(raw), err
	}
	return data, nil
}

func isPackedLargeData(data string) bool {
	return strings.HasPrefix(data, gzPrefix) || strings.HasPrefix(data, s3gzPrefix)
}
