<div align="center">

# MCBackup

**Leave the world. Take a snapshot. Keep playing.**

Fast, zero-configuration Minecraft Java Edition world snapshots.

![Go](https://img.shields.io/badge/Go-1.23%2B-00ADD8?logo=go&logoColor=white)
![Archive](https://img.shields.io/badge/archive-TAR.ZST-347f6d)
![Platforms](https://img.shields.io/badge/platform-Windows%20%7C%20Linux%20%7C%20macOS-555)
![License](https://img.shields.io/badge/license-MIT-347f6d)

</div>

```console
$ mcbackup
Snapshotting Survival …
✓ 2026-12-08_201530.123456789Z.tar.zst · 2481 files · 1.2 GiB → 948.0 MiB · 5.2s
```

MCBackup is a small native command-line utility for taking complete, independently restorable world snapshots. It uses standard TAR archives and concurrent Zstandard compression, embedded directly in the executable. No launcher integration, database, daemon, or proprietary backup format.

## Quick start

Simply download the latest release.

To manually build the small tool, install Go 1.23 or newer. From the repository directory:

```sh
go mod download
go test ./...
go build -trimpath .
```

Move the resulting `mcbackup` (Windows: `mcbackup.exe`) to a directory on PATH. The first build requires internet access to obtain the pinned compression module; normal execution does not.

Close the world in Minecraft, then run:

```sh
mcbackup
mcbackup survival
mcbackup list
mcbackup restore survival --latest
```

The restore command always asks for confirmation. A numbered menu is provided when multiple worlds or snapshots are available.

### One-click Windows workflow

1. Place `extras/snapshot.vbs` beside `mcbackup.exe`.
2. Create a desktop shortcut to the VBS file. In its Properties, optionally assign a shortcut key such as Ctrl+Alt+M.
3. Exit the currently played world and invoke the shortcut. No console window is displayed. A best-effort Windows notification indicates success; failures display a dialog.

Alternatively, use Win+R → `mcbackup` (if on PATH), or call `mcbackup --quiet` from a launcher, macro or Stream Deck. The Windows notification uses the installed Windows PowerShell and Forms; Linux uses `notify-send`, macOS uses `osascript`. These are optional OS integrations, not archiving dependencies. Notification delivery depends on desktop settings; it is not guaranteed.

## Commands

| Command | Purpose |
|---|---|
| `mcbackup` | Snapshot the last played world |
| `mcbackup <world>` | Snapshot a named world |
| `mcbackup backup <world>` | Explicit backup, useful for reserved command names |
| `mcbackup worlds` | Show detected worlds and last played times |
| `mcbackup list [world]` | List snapshots |
| `mcbackup restore [world]` | Select and restore a snapshot |
| `mcbackup restore <world> --latest` | Select latest snapshot and confirm |
| `mcbackup verify [world]` | Decode and validate snapshots |
| `mcbackup --keep` | Permanent snapshot, exempt from rotation |
| `mcbackup --fast` | Favor throughput over ratio |
| `mcbackup --help` | Full CLI reference |

Exact folder names are preferred, followed by unique case-insensitive partial matches; an exact in-game label is also accepted for backup if folder matching fails. Quote names containing spaces. Last played is read from compressed NBT `level.dat`, with its filesystem modification time as fallback.

## Defaults and overrides

| Platform | Minecraft root |
|---|---|
| Windows | `%APPDATA%\.minecraft` |
| Linux | `~/.minecraft` |
| macOS | `~/Library/Application Support/minecraft` |

Snapshots are written to `saves_backup/<world>/` beside `saves/`. Three ordinary snapshots per world are retained by default; `--keep` snapshots are unlimited. UTC nanosecond timestamps prevent normal naming collisions. No automatic migration or deletion of old `.7z` files.

For Prism, Modrinth, or separate backup storage:

```powershell
mcbackup --saves 'D:\Minecraft\saves' --backups 'E:\WorldBackups' --retain 5
$env:MCBACKUP_SAVES = 'D:\Minecraft\saves'
$env:MCBACKUP_BACKUPS = 'E:\WorldBackups'
$env:MCBACKUP_RETAIN = '5'
```

The equivalent environment variables work on Unix. `--retain 0` disables rotation; `--threads 0` automatically selects up to eight workers; `--no-verify` skips full post-write verification (not recommended). `--quiet` suppresses routine backup/restore messages but not errors, listings or confirmation prompts. No configuration file is required or supported in this version.

## Data safety

- Exit the world before backup. **Do not launch or enter any world while restoration is in progress.** 
- Native byte-range locks cooperate with Java session locking and serialize MCBackup operations per world. On Windows, the world lock is released immediately before directory replacement because open handles can prevent renames; there is a small race window if Minecraft is launched concurrently.
- Archives are written to a temporary file, synced, fully decoded and checked before publication. Rotation only follows successful publication. `--no-verify` opts out of full decoding.
- Restoration extracts into a fresh staging directory, rejects traversal, links, duplicate paths and unsupported types, and requires a nonempty `level.dat`. Before replacing an existing world, MCBackup makes a permanent, fully verified snapshot of its current contents. It does not merge directories.
- If the final rename fails, MCBackup attempts to put the original directory back. An interrupted or failed replacement can leave `.mcbackup-old-*` recovery folders in `saves/`; keep these until recovery is complete. These folders are excluded from world discovery.
- Archives omit `session.lock`; Minecraft recreates it. File modification times are restored best-effort. No preservation of ACLs, ownership or extended attributes is promised.
- Verification checks archive structure and Zstandard integrity, not the semantic correctness of every Minecraft chunk. Use trusted archives only. Backup to a separate physical disk for protection against disk failure.

### Manual recovery

Open any `.tar.zst` snapshot in e.g. PeaZip or extract it using compatible TAR/Zstandard tools. Archives contain the contents of the world, not a wrapping directory. Extract into a **new empty world directory** under `saves`, never on top of existing files. Old 7z snapshots remain manually restorable using your original archiver.

## Building and contributing

```sh
go test -race ./...
go vet ./...
go build -trimpath -ldflags='-s -w' .
```

All six Windows/Linux/macOS amd64/arm64 targets can be built with `bash build.sh` on Linux (with `sha256sum`) or `powershell -File build.ps1` on Windows. The GitHub Actions workflows test the default embedded backend on all three OS families and prepare cross-platform binaries on demand without publishing a release.

The source is intentionally small: `main.go` handles CLI and discovery, `archive.go` handles snapshot/restore, `nbt.go` parses world metadata, `codec.go` embeds Zstandard, and `lock_*.go` implement platform locks. `codec_external.go` is a reference interoperability/testing backend selected only with `-tags externalzstd`; it requires the `zstd` CLI and is not the normal distribution build.

## License

MIT. The embedded compression dependency is separately licensed; its notices should accompany binary distributions. Minecraft is a trademark of its respective owner. This is an independent utility, not affiliated with Mojang or Microsoft.
