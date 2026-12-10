package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const version = "1.0.0"

type options struct {
	saves, backups                              string
	retain, threads                             int
	fast, keep, quiet, latest, noVerify, notify bool
}
type world struct {
	name, label string
	played      time.Time
}
type snapshot struct {
	name, path string
	size       int64
}

func defaults() (options, error) {
	h, e := os.UserHomeDir()
	if e != nil {
		return options{}, e
	}
	var root string
	switch runtime.GOOS {
	case "windows":
		root = filepath.Join(os.Getenv("APPDATA"), ".minecraft")
	case "darwin":
		root = filepath.Join(h, "Library", "Application Support", "minecraft")
	default:
		root = filepath.Join(h, ".minecraft")
	}
	o := options{saves: filepath.Join(root, "saves"), backups: filepath.Join(root, "saves_backup"), retain: 3, threads: min(runtime.GOMAXPROCS(0), 8)}
	if p := os.Getenv("MCBACKUP_SAVES"); p != "" {
		o.saves = p
	}
	if p := os.Getenv("MCBACKUP_BACKUPS"); p != "" {
		o.backups = p
	}
	if p := os.Getenv("MCBACKUP_RETAIN"); p != "" {
		o.retain, e = strconv.Atoi(p)
	}
	return o, e
}
func usage() {
	fmt.Print(`mcbackup — fast Minecraft Java world snapshots

Usage: mcbackup [backup|restore|list|worlds|verify] [world] [options]
       mcbackup [world] [options]

  --saves PATH       Minecraft saves directory
  --backups PATH     Snapshot directory
  --retain N         Ordinary snapshots per world (default 3; 0 unlimited)
  --threads N        Compression workers (0 automatic, default up to 8)
  --fast             Fastest compression
  --keep             Exempt snapshot from rotation
  --latest           Restore latest snapshot (still confirms)
  --quiet            Suppress normal backup output
  --no-verify        Skip full post-write verification
  --notify           Desktop notification on completion (best effort)
  --version          Print version
  --help             Show this help

Run with no arguments to snapshot the last played world.
Exit the world before backup or restore. Never restore over a running world.
`)
}
func parse(args []string) (options, string, string, error) {
	o, e := defaults()
	if e != nil {
		return o, "", "", e
	}
	f := flag.NewFlagSet("mcbackup", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.saves, "saves", o.saves, "")
	f.StringVar(&o.backups, "backups", o.backups, "")
	f.IntVar(&o.retain, "retain", o.retain, "")
	f.IntVar(&o.threads, "threads", o.threads, "")
	f.BoolVar(&o.fast, "fast", false, "")
	f.BoolVar(&o.keep, "keep", false, "")
	f.BoolVar(&o.quiet, "quiet", false, "")
	f.BoolVar(&o.latest, "latest", false, "")
	f.BoolVar(&o.noVerify, "no-verify", false, "")
	f.BoolVar(&o.notify, "notify", false, "")
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			switch a {
			case "--saves", "--backups", "--retain", "--threads", "-saves", "-backups", "-retain", "-threads":
				i++
				if i == len(args) {
					return o, "", "", fmt.Errorf("missing value for %s", a)
				}
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	if e = f.Parse(flags); e != nil {
		return o, "", "", e
	}
	cmd := "backup"
	if len(pos) > 0 {
		switch pos[0] {
		case "backup", "restore", "list", "worlds", "verify":
			cmd = pos[0]
			pos = pos[1:]
		}
	}
	if len(pos) > 1 {
		return o, "", "", errors.New("quote world names containing spaces")
	}
	name := ""
	if len(pos) > 0 {
		name = pos[0]
	}
	if o.retain < 0 || o.threads < 0 || o.threads > 64 {
		return o, "", "", errors.New("invalid retention or thread count")
	}
	if o.threads == 0 {
		o.threads = min(runtime.GOMAXPROCS(0), 8)
	}
	o.saves, e = filepath.Abs(o.saves)
	if e == nil {
		o.backups, e = filepath.Abs(o.backups)
	}
	return o, cmd, name, e
}
func worlds(root string) ([]world, error) {
	entries, e := os.ReadDir(root)
	if e != nil {
		return nil, e
	}
	var out []world
	for _, d := range entries {
		if !d.IsDir() || !validName(d.Name()) || strings.HasPrefix(d.Name(), ".mcbackup-") {
			continue
		}
		p := filepath.Join(root, d.Name(), "level.dat")
		s, e := os.Lstat(p)
		if e != nil || !s.Mode().IsRegular() {
			continue
		}
		w := world{d.Name(), d.Name(), s.ModTime()}
		if label, played, e := metadata(p); e == nil {
			if label != "" {
				w.label = label
			}
			if played > 0 {
				w.played = time.UnixMilli(played)
			}
		}
		out = append(out, w)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].played.After(out[j].played) })
	return out, nil
}
func selectName(names []string, q string) (string, error) {
	if len(names) == 0 {
		return "", errors.New("no worlds found")
	}
	if q == "" {
		return names[0], nil
	}
	for _, n := range names {
		if strings.EqualFold(n, q) {
			return n, nil
		}
	}
	var matches []string
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), strings.ToLower(q)) {
			matches = append(matches, n)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", fmt.Errorf("world %q: %d matches (%s)", q, len(matches), strings.Join(matches, ", "))
}
func validName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, "/\\:\x00") && filepath.Base(s) == s
}
func snapshots(root, name string) ([]snapshot, error) {
	entries, e := os.ReadDir(filepath.Join(root, name))
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var out []snapshot
	for _, d := range entries {
		if !d.Type().IsRegular() || !strings.HasSuffix(d.Name(), ".tar.zst") {
			continue
		}
		base := strings.TrimSuffix(strings.TrimSuffix(d.Name(), ".tar.zst"), "_keep")
		if _, e := time.Parse("2006-01-02_150405.000000000Z", base); e != nil {
			continue
		}
		s, e := d.Info()
		if e != nil {
			return nil, e
		}
		out = append(out, snapshot{d.Name(), filepath.Join(root, name, d.Name()), s.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name > out[j].name })
	return out, nil
}
func backupNames(root string) ([]string, error) {
	ds, e := os.ReadDir(root)
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var names []string
	for _, d := range ds {
		if d.IsDir() && validName(d.Name()) {
			ss, e := snapshots(root, d.Name())
			if e != nil {
				return nil, e
			}
			if len(ss) > 0 {
				names = append(names, d.Name())
			}
		}
	}
	return names, nil
}
func say(o options, f string, a ...any) {
	if !o.quiet {
		fmt.Printf(f, a...)
	}
}
func human(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v := float64(n)
	for _, u := range []string{"KiB", "MiB", "GiB", "TiB"} {
		v /= 1024
		if v < 1024 || u == "TiB" {
			return fmt.Sprintf("%.1f %s", v, u)
		}
	}
	return ""
}
func choose(r *bufio.Reader, prompt string, n int) (int, error) {
	fmt.Print(prompt)
	s, e := r.ReadString('\n')
	if e != nil && len(s) == 0 {
		return 0, e
	}
	i, e := strconv.Atoi(strings.TrimSpace(s))
	if e != nil || i < 1 || i > n {
		return 0, errors.New("selection cancelled or invalid")
	}
	return i - 1, nil
}
func run(ctx context.Context, args []string) error {
	for _, a := range args {
		if a == "--help" || a == "-h" {
			usage()
			return nil
		}
		if a == "--version" {
			fmt.Println(version)
			return nil
		}
	}
	o, cmd, q, e := parse(args)
	if e != nil {
		return e
	}
	if cmd == "backup" || cmd == "worlds" {
		ws, e := worlds(o.saves)
		if e != nil {
			return e
		}
		var names []string
		for _, w := range ws {
			names = append(names, w.name)
			if cmd == "worlds" {
				fmt.Printf("%-30s %s  %s\n", w.name, w.played.Local().Format("2006-01-02 15:04"), w.label)
			}
		}
		if cmd == "worlds" {
			return nil
		}
		name, e := selectName(names, q)
		if e != nil && q != "" {
			var matches []string
			for _, w := range ws {
				if strings.EqualFold(w.label, q) {
					matches = append(matches, w.name)
				}
			}
			if len(matches) == 1 {
				name = matches[0]
				e = nil
			}
		}
		if e != nil {
			return e
		}
		return backup(ctx, o, name)
	}
	names, e := backupNames(o.backups)
	if e != nil {
		return e
	}
	if q != "" {
		n, e := selectName(names, q)
		if e != nil {
			return e
		}
		names = []string{n}
	}
	if cmd == "restore" {
		if len(names) == 0 {
			return errors.New("no snapshots found")
		}
		r := bufio.NewReader(os.Stdin)
		if len(names) > 1 {
			for i, n := range names {
				fmt.Printf("%d  %s\n", i+1, n)
			}
			i, e := choose(r, "World: ", len(names))
			if e != nil {
				return e
			}
			names = []string{names[i]}
		}
		ss, e := snapshots(o.backups, names[0])
		if e != nil {
			return e
		}
		if len(ss) == 0 {
			return errors.New("no snapshots")
		}
		i := 0
		if !o.latest {
			for j, s := range ss {
				fmt.Printf("%d  %s  %s\n", j+1, s.name, human(s.size))
			}
			i, e = choose(r, "Snapshot: ", len(ss))
			if e != nil {
				return e
			}
		}
		fmt.Printf("Restore %s from %s? [y/N] ", names[0], ss[i].name)
		s, _ := r.ReadString('\n')
		if !strings.EqualFold(strings.TrimSpace(s), "y") {
			return errors.New("restore cancelled")
		}
		return restore(ctx, o, names[0], ss[i].path)
	}
	for _, n := range names {
		ss, e := snapshots(o.backups, n)
		if e != nil {
			return e
		}
		fmt.Println(n)
		for _, s := range ss {
			if cmd == "verify" {
				if e = readArchive(ctx, s.path, ""); e != nil {
					return fmt.Errorf("%s: %w", s.path, e)
				}
				fmt.Printf("  OK  %s\n", s.name)
			} else {
				fmt.Printf("  %s  %s\n", s.name, human(s.size))
			}
		}
	}
	return nil
}
func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if e := run(ctx, os.Args[1:]); e != nil {
		fmt.Fprintln(os.Stderr, "mcbackup:", e)
		os.Exit(1)
	}
}
