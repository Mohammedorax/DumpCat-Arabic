package folderpack

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"testing"
	"testing/iotest"
)

func TestCopyStreamBoundaries(t *testing.T) {
	ctx := context.Background()
	for _, size := range []int{0, 1, 32, 65534, 65535, 65536, 65537, 131073} {
		data := bytes.Repeat([]byte{0x73}, size)
		var out bytes.Buffer
		p := &progress{}
		if err := copyStream(ctx, &out, iotest.DataErrReader(bytes.NewReader(data)), int64(size), p); err != nil || !bytes.Equal(out.Bytes(), data) || p.done != int64(size) {
			t.Fatal(size, err, p.done)
		}
		if err := copyStream(ctx, io.Discard, bytes.NewReader(append(data, 0)), int64(size), nil); err == nil {
			t.Fatal("extra byte accepted", size)
		}
		if err := copyStream(ctx, io.Discard, bytes.NewReader(data), int64(size)+1, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal("short read", size, err)
		}
	}
	if err := copyStream(ctx, io.Discard, bytes.NewReader(nil), math.MaxInt64, nil); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if err := copyStream(canceled, io.Discard, bytes.NewReader(nil), 0, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
