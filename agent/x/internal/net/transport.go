package net

import (
	"errors"
	"io"
	"sync/atomic"
	"time"

	"github.com/go-gost/core/common/bufpool"
)

const (
	bufferSize = 64 * 1024
)

// halfCloseIdle is how long a connection may be silent that one side has
// finished sending on. It is a variable for the tests.
var halfCloseIdle = time.Minute

// Transport passes data between two connections until both sides have finished
// or one fails. A side that has nothing more to send may still wait for the
// answer: the end is passed on where the connection can do that, and the other
// direction goes on.
func Transport(rw1, rw2 io.ReadWriter) error {
	type end struct {
		dst io.ReadWriter
		err error
	}
	ends := make(chan end, 2)
	var passed atomic.Int64
	pass := func(dst, src io.ReadWriter) {
		ends <- end{dst, CopyBuffer(dst, countingReader{src, &passed}, bufferSize)}
	}
	go pass(rw1, rw2)
	go pass(rw2, rw1)

	first := <-ends
	if first.err != nil && first.err != io.EOF {
		return first.err
	}
	if CloseWrite(first.dst) != nil {
		return nil
	}
	ticker := time.NewTicker(halfCloseIdle)
	defer ticker.Stop()
	for before := passed.Load(); ; {
		select {
		case last := <-ends:
			if last.err != nil && last.err != io.EOF {
				return last.err
			}
			return nil
		case <-ticker.C:
			now := passed.Load()
			if now == before {
				return nil
			}
			before = now
		}
	}
}

type countingReader struct {
	io.Reader
	n *atomic.Int64
}

func (r countingReader) Read(b []byte) (int, error) {
	n, err := r.Reader.Read(b)
	r.n.Add(int64(n))
	return n, err
}

// CloseWrite tells the other end of a connection that nothing more will come,
// while it can still be read from. Not every kind of connection can do that.
func CloseWrite(c any) error {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return errors.ErrUnsupported
}

func CopyBuffer(dst io.Writer, src io.Reader, bufSize int) error {
	buf := bufpool.Get(bufSize)
	defer bufpool.Put(buf)

	_, err := io.CopyBuffer(dst, src, buf)
	return err
}
