//go:build !externalzstd

package main

import (
	"github.com/klauspost/compress/zstd"
	"io"
)

func encoder(w io.Writer, fast bool, threads int) (io.WriteCloser, error) {
	level := zstd.SpeedDefault
	if fast {
		level = zstd.SpeedFastest
	}
	return zstd.NewWriter(w, zstd.WithEncoderLevel(level), zstd.WithEncoderConcurrency(threads), zstd.WithEncoderCRC(true))
}
func decoder(r io.Reader) (io.ReadCloser, error) {
	d, e := zstd.NewReader(r, zstd.WithDecoderMaxMemory(256<<20))
	if e != nil {
		return nil, e
	}
	return d.IOReadCloser(), nil
}
