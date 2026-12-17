# quire

`quire` is a small command-line tool for making M4B audiobooks. It is a lighter
alternative to [m4b-tool](https://github.com/sandreas/m4b-tool): one static Go
binary that drives `ffmpeg` and `ffprobe`, with no PHP or other runtime.

```console
$ quire merge "~/Rips/Ender's Game" --narrator "Stefan Rudnicki"
Title:    Ender's Game
Author:   Orson Scott Card
Narrator: Stefan Rudnicki
Year:     1985
Cover:    /Users/me/Rips/Ender's Game/cover.jpg
Output:   /Users/me/Rips/Ender's Game.m4b

5 chapters, 0:08:55.000 total (ordered by disc/track tags):
  1  0:00:00.000  Our Story Begins       1-01 Our Story Begins.m4a
  2  0:01:35.000  Third's "Child"        1-02 Third's "Child".m4a
  ...

Encoding with aac_at at 64k mono…
  ██████████████████████████████ 100%  0:08:55 / 0:08:55  374x  ETA --:--

Wrote /Users/me/Rips/Ender's Game.m4b
  size      4.2 MiB
  audio     aac, mono, 64k
  duration  0:08:55.000 (inputs 0:08:55.000)
  chapters  5 of 5
  cover     yes
  took      1s
  verify    OK
```

## Install

### Homebrew (macOS and Linux)

```bash
brew install bryceallison/tap/quire
```

This installs `ffmpeg` too. If Homebrew says the tap isn't trusted, trust just
this formula and install again:

```bash
brew trust --formula bryceallison/tap/quire
```

Homebrew builds quire from source, which needs up-to-date Xcode Command Line
Tools on macOS. If it says they're outdated, update them from Software Update
in System Settings.

### Go

You need `ffmpeg` and `ffprobe` on your `PATH` (`brew install ffmpeg`), then
Go 1.23 or later:

```bash
go install github.com/bryceallison/quire/cmd/quire@latest
```

### From source

```bash
git clone https://github.com/bryceallison/quire && cd quire
make build   # static binary at bin/quire
```

## `quire merge <folder>`

Merges every audio file in a folder (m4a, mp3, flac, wav, aiff, ogg, opus…)
into one AAC `.m4b` with a chapter per track. It was built for CDs ripped with
[XLD](https://tmkk.undo.jp/xld/) to Apple Lossless using the file name format
`%d-%n %t` (`1-01 Our Story Begins.m4a`), but works with any tagged rip.

What it does:

1. Reads each file with `ffprobe`: duration, title, album, artist, date, disc
   and track number.
2. Orders tracks by disc then track number. If any track lacks a track number,
   or two tracks share a disc/track pair, it falls back to a natural file name
   sort (`1-2` before `1-10`).
3. Names each chapter after the track title (or the file name without its
   `1-01 ` prefix) and starts it at the running total of the track durations.
4. Concatenates and encodes once to AAC: `aac_at` (Apple AudioToolbox) on
   macOS, ffmpeg's `aac` elsewhere. Default 64 kbps mono.
5. Tags the book and embeds cover art.
6. Re-reads the output with `ffprobe` and checks the chapter count, titles,
   start times, total duration, channels and cover against the inputs. It exits
   non-zero if anything is off.

### Options

| Flag | Default | |
|---|---|---|
| `-o, --output <path>` | `<Album>.m4b` next to the folder | Output file |
| `--cover <image>` | `cover`, `folder` or `front` `.jpg/.jpeg/.png` in the folder | Cover art |
| `--no-cover` | | Don't embed a cover |
| `--title <text>` | album tag, else folder name | Book title |
| `--author <text>` | artist tag | Author |
| `--narrator <text>` | | Narrator |
| `--year <yyyy>` | year from the date tag | Release year |
| `--bitrate <rate>` | `64k` | AAC bitrate (`64`, `64k`, `96k`…) |
| `--stereo` | mono | Keep two channels |
| `--encoder <name>` | `aac_at` on macOS, else `aac` | ffmpeg AAC encoder |
| `-f, --force` | | Overwrite an existing output file |
| `-n, --dry-run` | | Print chapters, metadata file and ffmpeg command only |
| `-q, --quiet` | | No progress output |

### Tags written

| ffmpeg key | MP4 atom | Value |
|---|---|---|
| `title`, `album` | `©nam`, `©alb` | Book title |
| `artist`, `album_artist` | `©ART`, `aART` | Author |
| `composer` | `©wrt` | Narrator (read as narrator by Audiobookshelf, Plex and BookPlayer) |
| `date` | `©day` | Year |
| `genre` | `©gen` | `Audiobook` |
| `media_type` | `stik` | `2` (Audiobook): Apple Books and Music file it under Audiobooks |

The file brand is set to `M4B `.

### Examples

```bash
# Preview without encoding
quire merge ./book --dry-run

# Narrator and a cover that isn't in the folder
quire merge ./book --narrator "Andy Serkis" --cover ~/Downloads/hobbit.jpg

# Higher quality stereo for a full-cast production
quire merge ./book --bitrate 128k --stereo -o ~/Audiobooks/book.m4b

# Every book in a folder of rips
for d in ~/Rips/*/; do quire merge "$d"; done
```

### The ffmpeg command

`--dry-run` prints the exact command. It looks like this:

```bash
ffmpeg -hide_banner -nostdin -y -v error \
  -f concat -safe 0 -i inputs.ffconcat \
  -f ffmetadata -i chapters.ffmeta \
  -i cover.jpg \
  -map 0:a:0 -map 2:v:0 -map_metadata 1 -map_chapters 1 \
  -c:a aac_at -b:a 64k -ac 1 \
  -c:v copy -disposition:v:0 attached_pic \
  -metadata title=… -metadata artist=… -metadata genre=Audiobook -metadata media_type=2 \
  -movflags +faststart -brand 'M4B ' \
  -progress pipe:1 -nostats \
  -f ipod out.m4b
```

`inputs.ffconcat` lists the tracks in order (quotes in names are escaped), and
`chapters.ffmeta` holds one `[CHAPTER]` block per track in milliseconds. Both
go in a temp folder. ffmpeg writes to `<name>.m4b.quire-partial` next to the
output, which is renamed only on success.

## Coming later

These commands are stubs for now:

- `quire chapters <file.m4b>`: list, then edit, rename and merge chapters
- `quire tag <file.m4b>`: view and edit metadata
- `quire cover <file.m4b> <image>`: replace cover art
- `quire split <file.m4b>`: split into one file per chapter

## Development

```bash
make test   # unit and end-to-end tests; generates sine-tone audio with ffmpeg
make vet
```

Tests skip the ffmpeg-dependent cases when ffmpeg isn't installed. The repo
pins Go with `mise.toml` (`mise install`).

```
cmd/quire/          main package
internal/cli/       Cobra commands
internal/probe/     ffprobe JSON → tracks, chapters, tags
internal/chapters/  ordering, chapter timing, ffmetadata output
internal/ffmpeg/    tool checks, encoder choice, command lines, progress parsing
internal/merge/     the merge pipeline: plan, encode, verify
internal/testaudio/ test helpers that generate tagged audio with ffmpeg
```

## License

MIT
