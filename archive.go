package main

import (
	"archive/tar"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(b []byte) (int, error) {
	if e := c.ctx.Err(); e != nil {
		return 0, e
	}
	return c.r.Read(b)
}
func safeDir(p string) error {
	s, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !s.IsDir() || s.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("not a real directory: %s", p)
	}
	return nil
}
func disjoint(a, b string) error {
	for _, p := range [][2]string{{a, b}, {b, a}} {
		r, e := filepath.Rel(p[0], p[1])
		if e == nil && (r == "." || r != ".." && !strings.HasPrefix(r, ".."+string(filepath.Separator))) {
			return errors.New("saves and backups must not overlap")
		}
	}
	return nil
}
func prepare(o options, name string) (string, error) {
	if e := disjoint(o.saves, o.backups); e != nil {
		return "", e
	}
	if e := os.MkdirAll(o.backups, 0700); e != nil {
		return "", e
	}
	d := filepath.Join(o.backups, name)
	if e := os.MkdirAll(d, 0700); e != nil {
		return "", e
	}
	return d, safeDir(d)
}
func worldLock(p string) (*os.File, error) {
	if e := safeDir(p); e != nil {
		return nil, e
	}
	l := filepath.Join(p, "session.lock")
	if s, e := os.Lstat(l); e == nil && !s.Mode().IsRegular() {
		return nil, errors.New("unsafe session.lock")
	}
	return lock(l)
}
func backup(ctx context.Context, o options, name string) error {
	d, e := prepare(o, name)
	if e != nil {
		return e
	}
	guard, e := lock(filepath.Join(d, ".mcbackup.lock"))
	if e != nil {
		return e
	}
	defer guard.Close()
	src := filepath.Join(o.saves, name)
	session, e := worldLock(src)
	if e != nil {
		return fmt.Errorf("close the world first: %w", e)
	}
	defer session.Close()
	_, e = writeSnapshot(ctx, o, src, d, o.keep)
	if e != nil {
		return e
	}
	if o.retain > 0 {
		ss, e := snapshots(o.backups, name)
		if e != nil {
			return e
		}
		n := 0
		for _, s := range ss {
			if strings.HasSuffix(s.name, "_keep.tar.zst") {
				continue
			}
			n++
			if n > o.retain {
				if e = os.Remove(s.path); e != nil {
					return fmt.Errorf("snapshot saved; rotation failed: %w", e)
				}
			}
		}
	}
	if o.notify {
		notify("Snapshot completed: " + name)
	}
	return nil
}
func writeSnapshot(ctx context.Context, o options, src, d string, keep bool) (string, error) {
	start := time.Now()
	f, e := os.CreateTemp(d, ".partial-*")
	if e != nil {
		return "", e
	}
	defer os.Remove(f.Name())
	defer f.Close()
	z, e := encoder(f, o.fast, o.threads)
	if e != nil {
		return "", e
	}
	tw := tar.NewWriter(z)
	var total int64
	var count int
	say(o, "Snapshotting %s …\n", filepath.Base(src))
	e = filepath.WalkDir(src, func(p string, de os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		}
		if p == src {
			return nil
		}
		rel, e := filepath.Rel(src, p)
		if e != nil {
			return e
		}
		if rel == "session.lock" {
			return nil
		}
		s, e := de.Info()
		if e != nil {
			return e
		}
		if !s.IsDir() && !s.Mode().IsRegular() {
			return fmt.Errorf("unsupported file: %s", p)
		}
		h, e := tar.FileInfoHeader(s, "")
		if e != nil {
			return e
		}
		h.Name = filepath.ToSlash(rel)
		if e = tw.WriteHeader(h); e != nil {
			return e
		}
		if s.IsDir() {
			return nil
		}
		in, e := os.Open(p)
		if e != nil {
			return e
		}
		n, e := io.CopyN(tw, ctxReader{ctx, in}, s.Size())
		in.Close()
		total += n
		count++
		return e
	})
	tErr := tw.Close()
	zErr := z.Close()
	if e = errors.Join(e, tErr, zErr); e != nil {
		return "", e
	}
	if e = f.Sync(); e != nil {
		return "", e
	}
	if e = f.Close(); e != nil {
		return "", e
	}
	if !o.noVerify {
		if e = readArchive(ctx, f.Name(), ""); e != nil {
			return "", e
		}
	}
	if e = ctx.Err(); e != nil {
		return "", e
	}
	name := time.Now().UTC().Format("2006-01-02_150405.000000000Z")
	if keep {
		name += "_keep"
	}
	dest := filepath.Join(d, name+".tar.zst")
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		return "", errors.New("snapshot filename collision")
	}
	if e = os.Rename(f.Name(), dest); e != nil {
		return "", e
	}
	s, e := os.Stat(dest)
	if e != nil {
		return dest, e
	}
	say(o, "✓ %s · %d files · %s → %s · %s\n", filepath.Base(dest), count, human(total), human(s.Size()), time.Since(start).Round(time.Millisecond))
	return dest, nil
}
func archiveName(n string) bool {
	if n == "." || n == "" || path.Clean(n) != n || strings.HasPrefix(n, "/") || strings.ContainsAny(n, "\\:\x00") {
		return false
	}
	for _, s := range strings.Split(n, "/") {
		if !validName(s) || strings.HasSuffix(s, ".") || strings.HasSuffix(s, " ") {
			return false
		}
		base := strings.ToUpper(strings.Split(s, ".")[0])
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" || len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
			return false
		}
	}
	return true
}
func readArchive(ctx context.Context, p, dest string) error {
	f, e := os.Open(p)
	if e != nil {
		return e
	}
	defer f.Close()
	z, e := decoder(ctxReader{ctx, f})
	if e != nil {
		return e
	}
	defer z.Close()
	tr := tar.NewReader(z)
	seen := map[string]bool{}
	level := false
	for {
		if e = ctx.Err(); e != nil {
			return e
		}
		h, e := tr.Next()
		if e == io.EOF {
			break
		}
		if e != nil {
			return e
		}
		if !archiveName(h.Name) || h.Name == "session.lock" {
			return fmt.Errorf("unsafe archive path: %q", h.Name)
		}
		key := strings.ToLower(h.Name)
		if seen[key] {
			return fmt.Errorf("duplicate archive path: %s", h.Name)
		}
		seen[key] = true
		if h.Typeflag != tar.TypeDir && h.Typeflag != tar.TypeReg {
			return fmt.Errorf("unsupported archive entry: %s", h.Name)
		}
		if h.Name == "level.dat" && h.Typeflag == tar.TypeReg && h.Size > 0 {
			level = true
		}
		if dest == "" {
			if _, e = io.Copy(io.Discard, ctxReader{ctx, tr}); e != nil {
				return e
			}
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(h.Name))
		if h.Typeflag == tar.TypeDir {
			if e = os.MkdirAll(target, 0700); e != nil {
				return e
			}
			continue
		}
		if e = os.MkdirAll(filepath.Dir(target), 0700); e != nil {
			return e
		}
		out, e := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		_, e = io.Copy(out, ctxReader{ctx, tr})
		e = errors.Join(e, out.Close())
		if e != nil {
			return e
		}
		if !h.ModTime.IsZero() {
			_ = os.Chtimes(target, h.ModTime, h.ModTime)
		}
	}
	if !level {
		return errors.New("archive lacks level.dat")
	}
	_, e = io.Copy(io.Discard, ctxReader{ctx, z})
	return e
}
func restore(ctx context.Context, o options, name, archive string) error {
	d, e := prepare(o, name)
	if e != nil {
		return e
	}
	guard, e := lock(filepath.Join(d, ".mcbackup.lock"))
	if e != nil {
		return e
	}
	defer guard.Close()
	if e = os.MkdirAll(o.saves, 0700); e != nil {
		return e
	}
	stage, e := os.MkdirTemp(o.saves, ".mcbackup-stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = readArchive(ctx, archive, stage); e != nil {
		return e
	}
	target := filepath.Join(o.saves, name)
	old := ""
	if _, e = os.Lstat(target); e == nil {
		session, e := worldLock(target)
		if e != nil {
			return e
		}
		defer session.Close()
		o.noVerify = false
		if _, e = writeSnapshot(ctx, o, target, d, true); e != nil {
			return e
		}
		if e = ctx.Err(); e != nil {
			return e
		} // Windows cannot rename a directory containing an open lock handle reliably.
		if runtime.GOOS == "windows" {
			if e = session.Close(); e != nil {
				return e
			}
		}
		old, e = os.MkdirTemp(o.saves, ".mcbackup-old-")
		if e != nil {
			return e
		}
		if e = os.Remove(old); e != nil {
			return e
		}
		if e = os.Rename(target, old); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if e = os.Rename(stage, target); e != nil {
		if old != "" {
			if r := os.Rename(old, target); r != nil {
				return errors.Join(e, fmt.Errorf("rollback failed; original at %s: %w", old, r))
			}
		}
		return e
	}
	if old != "" {
		// The original was archived and verified. Keep recovery directory if it is now locked.
		if runtime.GOOS == "windows" {
			check, err := worldLock(old)
			if err != nil {
				return fmt.Errorf("restored; original preserved at %s: %w", old, err)
			}
			check.Close()
		}
		if e = os.RemoveAll(old); e != nil {
			return fmt.Errorf("restored; old directory remains at %s: %w", old, e)
		}
	}
	say(o, "✓ Restored %s\n", name)
	if o.notify {
		notify("Restored: " + name)
	}
	return nil
}
func notify(message string) {
	var c *exec.Cmd
	switch runtime.GOOS {
	case "linux":
		c = exec.Command("notify-send", "MCBackup", message)
	case "darwin":
		c = exec.Command("osascript", "-e", `on run argv`, "-e", `display notification (item 1 of argv) with title "MCBackup"`, "-e", "end run", message)
	case "windows":
		c = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; $n=New-Object Windows.Forms.NotifyIcon; $n.Icon=[Drawing.SystemIcons]::Information; $n.Visible=$true; $n.ShowBalloonTip(3000,'MCBackup',$env:MCBACKUP_MESSAGE,[Windows.Forms.ToolTipIcon]::Info); Start-Sleep -Seconds 4; $n.Dispose()`)
		c.Env = append(os.Environ(), "MCBACKUP_MESSAGE="+message)
	}
	if c != nil {
		_ = c.Run()
	}
}
