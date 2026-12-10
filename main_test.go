package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T, root, name string, played int64) string {
	t.Helper()
	p := filepath.Join(root, name)
	if e := os.MkdirAll(filepath.Join(p, "region"), 0700); e != nil {
		t.Fatal(e)
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	str := func(s string) { binary.Write(z, binary.BigEndian, uint16(len(s))); z.Write([]byte(s)) }
	z.Write([]byte{10})
	str("")
	z.Write([]byte{10})
	str("Data")
	z.Write([]byte{8})
	str("LevelName")
	str(name)
	z.Write([]byte{4})
	str("LastPlayed")
	binary.Write(z, binary.BigEndian, played)
	z.Write([]byte{0, 0})
	z.Close()
	if e := os.WriteFile(filepath.Join(p, "level.dat"), b.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(filepath.Join(p, "region", "r.0.0.mca"), []byte("original"), 0600); e != nil {
		t.Fatal(e)
	}
	return p
}
func testOptions(t *testing.T) options {
	r := t.TempDir()
	return options{saves: filepath.Join(r, "saves"), backups: filepath.Join(r, "backups"), retain: 3, threads: 2, quiet: true}
}
func TestWorldSelection(t *testing.T) {
	o := testOptions(t)
	fixture(t, o.saves, "Older", 1000)
	fixture(t, o.saves, "Newer", 2000)
	ws, e := worlds(o.saves)
	if e != nil || len(ws) != 2 || ws[0].name != "Newer" || ws[0].played.UnixMilli() != 2000 {
		t.Fatalf("%+v %v", ws, e)
	}
	if n, e := selectName([]string{"Older", "Newer"}, "new"); n != "Newer" || e != nil {
		t.Fatal(n, e)
	}
	if _, e := selectName([]string{"one", "one2"}, "on"); e == nil {
		t.Fatal("ambiguous selection")
	}
}
func TestRoundTripAndRetention(t *testing.T) {
	o := testOptions(t)
	p := fixture(t, o.saves, "World", 1000)
	ctx := context.Background()
	o.keep = true
	if e := backup(ctx, o, "World"); e != nil {
		t.Fatal(e)
	}
	o.keep = false
	for i := 0; i < 4; i++ {
		if e := backup(ctx, o, "World"); e != nil {
			t.Fatal(e)
		}
	}
	ss, e := snapshots(o.backups, "World")
	if e != nil || len(ss) != 4 {
		t.Fatal(ss, e)
	}
	f := filepath.Join(p, "region", "r.0.0.mca")
	os.WriteFile(f, []byte("changed"), 0600)
	os.WriteFile(filepath.Join(p, "obsolete"), []byte("x"), 0600)
	if e = restore(ctx, o, "World", ss[0].path); e != nil {
		t.Fatal(e)
	}
	b, e := os.ReadFile(f)
	if e != nil || string(b) != "original" {
		t.Fatal(string(b), e)
	}
	if _, e = os.Stat(filepath.Join(p, "obsolete")); !os.IsNotExist(e) {
		t.Fatal("obsolete file survived")
	}
	ss, e = snapshots(o.backups, "World")
	if e != nil || len(ss) != 5 {
		t.Fatal(ss, e)
	}
}
func TestUnsafeArchive(t *testing.T) {
	for _, name := range []string{"../escape", "/absolute", "C:/drive", "x\\y", "CON", "x/../y"} {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "bad.tar.zst")
			f, _ := os.Create(p)
			z, e := encoder(f, false, 1)
			if e != nil {
				t.Fatal(e)
			}
			w := tar.NewWriter(z)
			if e = w.WriteHeader(&tar.Header{Name: name, Mode: 0600, Size: 1}); e != nil {
				t.Fatal(e)
			}
			w.Write([]byte("x"))
			w.Close()
			z.Close()
			f.Close()
			if e = readArchive(context.Background(), p, ""); e == nil {
				t.Fatal("accepted unsafe archive")
			}
		})
	}
}
func TestCorruptAndCancelled(t *testing.T) {
	o := testOptions(t)
	fixture(t, o.saves, "World", 1000)
	ctx := context.Background()
	if e := backup(ctx, o, "World"); e != nil {
		t.Fatal(e)
	}
	ss, _ := snapshots(o.backups, "World")
	b, _ := os.ReadFile(ss[0].path)
	os.WriteFile(ss[0].path, b[:len(b)/2], 0600)
	if e := readArchive(ctx, ss[0].path, ""); e == nil {
		t.Fatal("accepted truncated archive")
	}
	c, cancel := context.WithCancel(ctx)
	cancel()
	if e := backup(c, o, "World"); e == nil {
		t.Fatal("accepted cancelled backup")
	}
	ss, _ = snapshots(o.backups, "World")
	if len(ss) != 1 {
		t.Fatal(ss)
	}
}
func TestLockHelper(t *testing.T) {
	if os.Getenv("MCBACKUP_LOCK_HELPER") == "" {
		return
	}
	f, e := lock(os.Getenv("MCBACKUP_LOCK_HELPER"))
	if e != nil {
		os.Exit(2)
	}
	f.Close()
	os.Exit(0)
}
func TestLockContention(t *testing.T) {
	p := filepath.Join(t.TempDir(), "lock")
	f, e := lock(p)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	c := exec.Command(os.Args[0], "-test.run=^TestLockHelper$")
	c.Env = append(os.Environ(), "MCBACKUP_LOCK_HELPER="+p)
	if e = c.Run(); e == nil {
		t.Fatal("second process acquired lock")
	}
	f.Close()
	c = exec.Command(os.Args[0], "-test.run=^TestLockHelper$")
	c.Env = append(os.Environ(), "MCBACKUP_LOCK_HELPER="+p)
	if e = c.Run(); e != nil {
		t.Fatal(e)
	}
}
func TestParse(t *testing.T) {
	o, c, n, e := parse([]string{"My World", "--keep", "--retain", "5", "--threads=2"})
	if e != nil || c != "backup" || n != "My World" || !o.keep || o.retain != 5 || o.threads != 2 {
		t.Fatal(o, c, n, e)
	}
}
func TestTimestamp(t *testing.T) {
	s := time.Now().UTC().Format("2006-01-02_150405.000000000Z")
	if !strings.HasSuffix(s, "Z") {
		t.Fatal(s)
	}
}
