//go:build externalzstd

package main

// Optional reference backend for interoperability testing; not used in release builds.
import (
	"fmt"
	"io"
	"os/exec"
)

type pipeWriter struct {
	io.WriteCloser
	cmd *exec.Cmd
}

func (p pipeWriter) Close() error {
	e := p.WriteCloser.Close()
	w := p.cmd.Wait()
	if e != nil {
		return e
	}
	return w
}
func encoder(w io.Writer, fast bool, threads int) (io.WriteCloser, error) {
	level := "-3"
	if fast {
		level = "-1"
	}
	c := exec.Command("zstd", "-q", level, fmt.Sprintf("-T%d", threads), "-c")
	c.Stdout = w
	p, e := c.StdinPipe()
	if e != nil {
		return nil, e
	}
	if e = c.Start(); e != nil {
		p.Close()
		return nil, e
	}
	return pipeWriter{p, c}, nil
}

type pipeReader struct {
	io.ReadCloser
	cmd  *exec.Cmd
	done bool
}

func (p *pipeReader) Read(b []byte) (int, error) {
	n, e := p.ReadCloser.Read(b)
	if e == io.EOF && !p.done {
		p.done = true
		if x := p.cmd.Wait(); x != nil {
			return n, x
		}
	}
	return n, e
}
func (p *pipeReader) Close() error {
	p.ReadCloser.Close()
	if !p.done {
		p.cmd.Process.Kill()
		p.cmd.Wait()
		p.done = true
	}
	return nil
}
func decoder(r io.Reader) (io.ReadCloser, error) {
	c := exec.Command("zstd", "-q", "-d", "-c")
	c.Stdin = r
	p, e := c.StdoutPipe()
	if e != nil {
		return nil, e
	}
	if e = c.Start(); e != nil {
		p.Close()
		return nil, e
	}
	return &pipeReader{ReadCloser: p, cmd: c}, nil
}
