package main

import (
	"compress/gzip"
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// Read only Data.LevelName and Data.LastPlayed; bounded traversal of Java NBT.
func metadata(p string) (string, int64, error) {
	f, e := os.Open(p)
	if e != nil {
		return "", 0, e
	}
	defer f.Close()
	z, e := gzip.NewReader(f)
	if e != nil {
		return "", 0, e
	}
	defer z.Close()
	r := io.LimitReader(z, 64<<20)
	var label string
	var played int64
	var walk func(byte, int, bool) error
	u8 := func() (byte, error) { var b [1]byte; _, e := io.ReadFull(r, b[:]); return b[0], e }
	str := func() (string, error) {
		var n uint16
		if e := binary.Read(r, binary.BigEndian, &n); e != nil {
			return "", e
		}
		b := make([]byte, n)
		_, e := io.ReadFull(r, b)
		return string(b), e
	}
	skip := func(n int64) error {
		if n < 0 || n > 64<<20 {
			return errors.New("invalid NBT length")
		}
		_, e := io.CopyN(io.Discard, r, n)
		return e
	}
	walk = func(t byte, depth int, data bool) error {
		if depth > 64 {
			return errors.New("NBT depth limit")
		}
		switch t {
		case 1:
			return skip(1)
		case 2:
			return skip(2)
		case 3, 5:
			return skip(4)
		case 4, 6:
			return skip(8)
		case 7, 11, 12:
			var n int32
			if e := binary.Read(r, binary.BigEndian, &n); e != nil {
				return e
			}
			size := int64(1)
			if t == 11 {
				size = 4
			}
			if t == 12 {
				size = 8
			}
			return skip(int64(n) * size)
		case 8:
			_, e := str()
			return e
		case 9:
			k, e := u8()
			if e != nil {
				return e
			}
			var n int32
			if e = binary.Read(r, binary.BigEndian, &n); e != nil {
				return e
			}
			if n < 0 || n > 1<<20 {
				return errors.New("invalid NBT list")
			}
			for i := int32(0); i < n; i++ {
				if e = walk(k, depth+1, false); e != nil {
					return e
				}
			}
			return nil
		case 10:
			for {
				k, e := u8()
				if e != nil {
					return e
				}
				if k == 0 {
					return nil
				}
				name, e := str()
				if e != nil {
					return e
				}
				if data && name == "LevelName" && k == 8 {
					label, e = str()
				} else if data && name == "LastPlayed" && k == 4 {
					e = binary.Read(r, binary.BigEndian, &played)
				} else {
					e = walk(k, depth+1, depth == 0 && name == "Data")
				}
				if e != nil {
					return e
				}
			}
		default:
			return errors.New("invalid NBT tag")
		}
	}
	t, e := u8()
	if e != nil || t != 10 {
		return "", 0, errors.New("invalid NBT root")
	}
	if _, e = str(); e != nil {
		return "", 0, e
	}
	e = walk(t, 0, false)
	return label, played, e
}
