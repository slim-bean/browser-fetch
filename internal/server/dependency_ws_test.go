package server

import (
	"bytes"
	"errors"
	"io"
	"testing"

	"github.com/gobwas/ws/wsflate"
)

// GO-2026-7150: compressed wire size is not an inflated message size bound.
// This exercises the pinned dependency's explicit opt-in bound, not a claim
// that browser-fetch negotiates compression or that the default is bounded.
func TestWebSocketInflationLimitAndReset(t *testing.T) {
	helper := wsflate.DefaultHelper
	const limit = 1024
	helper.MaxInflatedSize = limit
	payload := bytes.Repeat([]byte("a"), 1<<20)
	compressed, err := helper.Compress(payload)
	if err != nil {
		t.Fatal(err)
	}
	if len(compressed) >= len(payload)/100 {
		t.Fatal("fixture is not highly compressed")
	}
	var output bytes.Buffer
	if err := helper.DecompressTo(&output, compressed); !errors.Is(err, wsflate.ErrInflatedTooLarge) {
		t.Fatalf("oversized message: got %v, want ErrInflatedTooLarge", err)
	}
	if output.Len() > limit+1 {
		t.Fatalf("inflated %d bytes past bounded probe", output.Len())
	}
	reader := wsflate.NewReader(bytes.NewReader(compressed), helper.Decompressor)
	reader.SetMaxInflatedSize(limit)
	if _, err := io.Copy(io.Discard, reader); !errors.Is(err, wsflate.ErrInflatedTooLarge) {
		t.Fatalf("reader limit: %v", err)
	}
	small := bytes.Repeat([]byte("b"), limit)
	encoded, err := helper.Compress(small)
	if err != nil {
		t.Fatal(err)
	}
	reader.Reset(bytes.NewReader(encoded))
	got, err := io.ReadAll(reader)
	if err != nil || !bytes.Equal(got, small) {
		t.Fatalf("exact-limit reset: len=%d err=%v", len(got), err)
	}
	if err := reader.Close(); err != nil {
		t.Fatalf("close after EOF: %v", err)
	}
	reader.Reset(bytes.NewReader(compressed))
	if _, err := io.Copy(io.Discard, reader); !errors.Is(err, wsflate.ErrInflatedTooLarge) {
		t.Fatalf("reset lost inflation bound: %v", err)
	}
}
