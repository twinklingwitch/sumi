<p align="center">
  <img src="docs/screenshots/dashboard.png" alt="Sumi dashboard" width="860">
</p>

<h1 align="center">墨 Sumi</h1>

<p align="center">
  <strong>A fast, offline-capable WaniKani client for the terminal.</strong><br>
  Lessons, reviews, item lookup and progress analytics, without leaving your shell.
</p>

---

Sumi is a full-featured client for [WaniKani](https://www.wanikani.com), built on the official
[API v2](https://docs.api.wanikani.com/20170710/). It keeps a local copy of the curriculum and your
progress, so screens open instantly, searches run locally, and reviews still work offline. Anything
done offline (answers, lessons, notes and synonyms) is queued and delivered on the next sync.

> Sumi is an independent, unofficial client. It is not affiliated with or endorsed by Tofugu LLC or
> WaniKani. You need your own WaniKani account and API token.

## Features

**Study**
- **Reviews** that grade answers the way WaniKani does: typo tolerance for meanings, exact kana for
  readings, and no penalty when you give the wrong kind of answer ("we want the on'yomi").
- **Built-in romaji → kana IME** for reading answers (`kanji` → `かんじ`, `gakkou` → `がっこう`,
  `nn` / `n'` → `ん`).
- **Lessons** in configurable batches, with composition, meaning, reading and context pages,
  followed by a lesson quiz.
- **Wrap-up mode**, an active-queue window, back-to-back meaning/reading, and five review
  orderings.
- **Extra study** (recent mistakes, recent lessons, leeches) that never touches your SRS.
- Per-item **info panel** after each answer, opened automatically when you get one wrong.
- **Pronunciation audio** through `mpv`, `ffplay`, `mpg123`, `afplay` or VLC.
- **Image-only radicals** drawn in the terminal from WaniKani's SVGs.

**Reference**
- **Instant search** across every subject by kanji, kana, romaji or English, with filters:
  `lv:5-10 type:kanji srs:apprentice water`.
- **Item pages** with mnemonics, readings, context sentences, components, "found in", visually
  similar kanji, and your own accuracy and streaks.
- **Synonyms and notes**: add or remove meaning synonyms and edit notes; changes sync to WaniKani,
  also when made offline.
- **Level browser**: every item on a level, coloured by SRS stage.

**Insight**
- **Dashboard** with lesson and review counts, a 24-hour forecast, SRS distribution, level-up
  progress, critical items, a week-ahead view and recent mistakes.
- **Statistics**: SRS breakdown by type, accuracy by type and question, level history with pace,
  a 7-day forecast and leeches.

**Platform**
- Offline-first local store with incremental sync (`updated_after` cursors). Writes that fail
  while offline go to a durable queue.
- Respects API rate limits (`RateLimit-*` headers) and retries transient failures with backoff.
- **Command palette** (`ctrl+k`), contextual key hints, a help overlay, toasts, confirmation dialogs.
- Light and dark themes, a responsive layout from 60×18 up, and full keyboard control.
- Script-friendly CLI: `sumi status --format '{reviews}R {lessons}L'` for status bars and prompts.

## Screenshots

| Review | Lesson |
|---|---|
| ![Review](docs/screenshots/review.png) | ![Lesson](docs/screenshots/lesson.png) |
| **Item detail** | **Statistics** |
| ![Detail](docs/screenshots/detail.png) | ![Statistics](docs/screenshots/stats.png) |
| **Level browser** | **Command palette** |
| ![Levels](docs/screenshots/levels.png) | ![Palette](docs/screenshots/palette.png) |

## Simple mode

Prefer mutt, newsboat and vim to web-style dashboards? Run `sumi --simple`, or set
`"simple": true` in `config.json` (or toggle it under Settings) to make it the default.

| Dashboard | Review |
|---|---|
| ![Simple dashboard](docs/screenshots/simple-dashboard.png) | ![Simple review](docs/screenshots/simple-review.png) |
| **Item page** | **Search** |
| ![Simple item page](docs/screenshots/simple-item.png) | ![Simple search](docs/screenshots/simple-search.png) |

It is the same program with a different face:

- A reverse-video title bar, a key-hint bar and a message line; no sidebar, cards or boxes.
- Your terminal's own 16 colours. `--no-color` or `NO_COLOR` turns colour off entirely.
- Plain-text reports, lists with a reverse-video cursor, and man-page style item pages.
- `j`/`k`, `g`/`G`, `ctrl+d`/`ctrl+u` to move. `q` goes back and quits from the dashboard; `Q` quits anywhere.
- `r` reviews, `l` lessons, `p` practice, `/` search, `v` levels, `s` stats, `,` settings, `?` help.
- Prompts such as `End reviews? [y/n]` appear on the message line.
- A vim-style command line. Commands can be abbreviated, tab completes them, and up/down walks the history:

```text
:reviews  :lessons  :practice [mistakes|recent|leeches]
:search lv:3 type:kanji water    :item mizu    :level 5
:sync  :sync full                :stats  :settings  :help
:set                 open the settings list
:set back_to_back    toggle a boolean     :set noautoplay_audio
:set active_queue_size=5                  :set lesson_batch_size?
:q
```

## Installation

Prebuilt binaries for Linux, FreeBSD, macOS and Windows are on the
[releases page](https://github.com/twinklingwitch/sumi/releases). To build it yourself you need
Go 1.24 or newer:

```sh
go install github.com/twinklingwitch/sumi/cmd/sumi@latest
```

Or from a clone:

```sh
git clone https://github.com/twinklingwitch/sumi && cd sumi
make install          # installs `sumi` into $(go env GOPATH)/bin
```

`make build` writes a binary to `./bin/sumi` instead.

### Try it without an account

```sh
sumi --demo
```

Demo mode runs a local imitation of the WaniKani API with a small, original sample curriculum, so
you can try every feature. Nothing is sent to WaniKani, and the temporary data is deleted when you quit.

## Getting started

1. Create a personal access token at
   <https://www.wanikani.com/settings/personal_access_tokens>. For full functionality, enable
   `reviews:create`, `assignments:start`, `study_materials:create` and `study_materials:update`.
   A read-only token works for browsing; what it isn't allowed to send stays queued until you use one
   that is.
2. Run `sumi` and paste the token, or run `sumi login`.
3. The first sync downloads the curriculum, which takes about a minute. Later syncs are incremental.

## Keyboard

Global shortcuts work on every page that isn't capturing text. Press `?` at any time for the full
list.

| Key | Action | | Key | Action |
|---|---|---|---|---|
| `ctrl+k` / `:` | Command palette | | `d` | Dashboard |
| `?` | Keyboard shortcuts | | `l` / `L` | Lessons page / start lessons |
| `ctrl+r` | Sync now | | `r` / `R` | Reviews page / start reviews |
| `tab` / `shift+tab` | Next / previous page | | `v` | Level browser |
| `esc` | Back | | `/` | Search |
| `q` | Quit | | `s` | Statistics |
| | | | `,` | Settings |

**During a review**

| Key | Action |
|---|---|
| `enter` | Submit, then continue |
| `u` / `backspace` | Undo the answer (for typos), until you move on |
| `i` | Toggle item info (`↑`/`↓` to scroll) |
| `p` | Play pronunciation |
| `a` | Add the answer (or anything else) as a synonym |
| `ctrl+t` | Wrap up: finish the active items, then end |
| `esc` | End the session (completed items are already saved) |

## Command line

```text
sumi                     Open the interactive app
sumi --demo              Explore with a built-in sample account
sumi --simple            Plain, Unix-style interface (see Simple mode)
sumi --no-color          Disable colours (NO_COLOR is honoured too)
sumi login [--token T]   Store a token (reads from the terminal or stdin)
sumi logout              Remove the token and local cache
sumi sync [--full]       Download changes and deliver anything queued
sumi status [--json] [--format F] [--sync]
sumi doctor              Check configuration, connectivity and audio
sumi version
```

`sumi status --format` accepts `{lessons}`, `{reviews}`, `{level}`, `{next}`, `{next24h}`,
`{pending}` and `{user}`. Without `--sync` it reads only the local cache, so it is fast enough to
run in a shell prompt or a tmux status line:

```sh
# tmux
set -g status-right '#(sumi status --format "{reviews}R {lessons}L")'
```

`sumi sync` is safe to run from cron. Only one copy of Sumi changes the data at a time: while the app
is open, which keeps itself in sync, `sumi sync` does nothing and `sumi status --sync` prints what is
stored. `sumi sync --full` downloads everything again and clears out items WaniKani no longer has;
you should rarely need it.

## Configuration

Settings are edited in the app (`,`) and stored as JSON:

| Platform | Config | Cache | Log |
|---|---|---|---|
| Linux, FreeBSD | `~/.config/sumi/` | `~/.cache/sumi/` | `~/.local/state/sumi/sumi.log` |
| macOS | `~/Library/Application Support/sumi/` | `~/Library/Caches/sumi/` | `~/.local/state/sumi/sumi.log` |
| Windows | `%AppData%\sumi\` | `%LocalAppData%\sumi\` | `%UserProfile%\.local\state\sumi\` |

| Environment variable | Purpose |
|---|---|
| `WANIKANI_API_TOKEN` | Use this token instead of the stored credentials |
| `SUMI_HOME` | Keep config, cache and logs under a single directory |
| `SUMI_API_URL` | Override the API endpoint |

<details>
<summary><code>config.json</code> reference</summary>

| Key | Default | Description |
|---|---|---|
| `lesson_batch_size` | `5` | Items per lesson batch (1–20) |
| `lesson_order` | `ascending_level_then_subject` | Also `ascending_level_then_shuffled`, `shuffled` |
| `review_order` | `random` | Also `lower_levels_first`, `lowest_srs_first`, `radicals_first`, `oldest_first` |
| `question_order` | `random` | Also `meaning_first`, `reading_first` |
| `back_to_back` | `false` | Ask meaning and reading consecutively |
| `active_queue_size` | `10` | Items in rotation at once |
| `autoplay_audio` | `false` | Play audio after a correct reading |
| `audio_player` | auto | Command to play audio, e.g. `"mpv --no-video"` |
| `voice_preference` | any | `"male"` or `"female"` |
| `show_srs_indicator` | `true` | Show the SRS stage on review cards |
| `auto_expand_info_on_wrong` | `true` | Open item info after a mistake |
| `render_radical_images` | `true` | Draw image-only radicals |
| `sync_on_startup` | `true` | Sync when the app opens |
| `auto_sync_minutes` | `15` | Background sync interval (0 disables it) |
| `theme` | `auto` | `dark` or `light` to override detection |
| `confirm_quit_in_session` | `true` | Confirm before leaving a session early |
| `allow_undo` | `true` | Allow taking back an answer before moving on |
| `simple` | `false` | Start in simple mode (`--simple` / `--simple=false` override it) |

</details>

## Data and privacy

- Your token is stored in `credentials` with `0600` permissions, or read from
  `WANIKANI_API_TOKEN`. It is only ever sent to the WaniKani API.
- The cache holds the curriculum and your progress as gzip-compressed JSON. `sumi logout` deletes it.
- Sumi does not collect analytics or telemetry.

## How it works

```
cmd/sumi           CLI entry point and subcommands
internal/api       Typed WaniKani v2 client: pagination, rate limiting, retries
internal/store     Offline-first cache, incremental sync, offline write queue, queries
internal/session   Quiz engine: active window, wrap-up, back-to-back, SRS projection
internal/answer    Answer grading (typo tolerance, blacklists, reading-type checks)
internal/kana      Romaji → kana IME and kana utilities
internal/ui        Bubble Tea application: screens, layout, theming
internal/demo      In-process fake API with an original sample curriculum
```

A review is submitted once both halves of an item are answered and you move on to the next question,
which is what makes undo possible. Ending a session early never loses completed work, and if Sumi is
closed first, the answer is queued. A submission that fails with a network or server error is queued
with its original timestamp and replayed on the next sync. If WaniKani rejects it for good (for
example, because the item was already reviewed elsewhere), it is dropped and logged.

Notes and synonyms are queued as changes ("add this synonym"), so delivering one late keeps whatever
you changed on another device in the meantime. During vacation mode nothing is due, and queued
lessons and reviews wait until it ends.

## Development

```sh
make test       # unit and integration tests (the UI tests drive the real app)
make lint       # go vet + gofmt check
make demo       # run against the built-in demo API
make snapshot   # cross-platform release build (requires goreleaser)
```

Integration tests run against `internal/demo`, so they need no network or credentials.

## Acknowledgements

Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Lip Gloss](https://github.com/charmbracelet/lipgloss) and
[Bubbles](https://github.com/charmbracelet/bubbles). WaniKani is a trademark of Tofugu LLC.

## License

Copyright (C) 2026 twinklingwitch. Sumi is free software, released under the
[GNU General Public License v3.0](LICENSE). It comes with no warranty.
