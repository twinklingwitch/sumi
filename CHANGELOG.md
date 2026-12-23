# Changelog

## 1.1.0

- Simple mode (`--simple`, or `"simple": true`): a plain, Unix-style interface with
  mutt/newsboat-like layout and keys, the terminal's ANSI colours, man-page style item pages,
  `[y/n]` prompts on the message line, and a vim-style `:` command line with abbreviations,
  tab completion, history and `:set`.
- `--no-color`, and the `NO_COLOR` environment variable, disable colour.
- Undo in reviews, lesson quizzes and practice: `u` (or `backspace`) takes back the last answer
  and puts it back in the field for editing. Completed items are now sent to WaniKani when you
  move to the next question rather than immediately, so even an item's final answer can be undone.
  Answers held this way are queued for the next sync if Sumi exits. Turn it off with `allow_undo`.
- Notes and synonyms can be edited offline. They are queued like answers, and merged with changes made
  on another device.
- Vacation mode is respected: nothing is shown as due, and queued answers wait until it ends.
- Only one copy of Sumi changes the data at a time. A second one says so, and `sumi sync` from cron
  leaves the work to a running app.
- Resetting your level on WaniKani is picked up by the next sync, and `sumi sync --full` removes items
  WaniKani no longer has.
- Released under the GNU GPL v3.0.
- Prebuilt binaries for Linux, FreeBSD, macOS and Windows.
- Review and recent-mistake lists keep a stable order instead of reshuffling on every redraw.

Fixes:

- Answers are no longer lost when you leave a session through the palette, when the terminal is
  closed, when they are queued during a sync, or when the API token lacks write permission.
- A review that reached WaniKani just before the connection dropped is no longer sent twice.
- A damaged cache file is set aside and downloaded again instead of stopping Sumi or hiding items,
  and an unreadable `config.json` is kept as `config.json.bak` instead of being overwritten.
- Signing out during a sync, or signing in with a different account, no longer mixes their data.
- Starting a second session while one is open is refused.
- While offline, background syncs wait for the usual interval instead of retrying every 30 seconds.
- Settings scroll on small terminals, and theme changes from `:set` or the editor apply at once.
- Editing the middle of a reading no longer moves the cursor to the end.
- Typing the reading in romaji when the meaning is asked for gives another try, and typo tolerance
  is judged against each meaning separately.
- Search understands romaji such as `onna`, keeps the selection during a sync, and names unknown
  filter values.
- Keys that arrive together, as over a slow SSH connection, are no longer ignored.
- Radical images that failed to load are retried.
- Simple mode: `Q` in a lesson goes to the quiz, `p` on an item plays its audio, and completing
  after a space no longer crashes.
- The status spinner only animates while syncing. The log is rotated at 1 MiB. `--version` works, and bad flags are
  reported once.

## 1.0.0

First release.

- Reviews with WaniKani-accurate grading, a romaji → kana IME, wrap-up mode, an active queue,
  back-to-back questions and five review orderings.
- Lessons with presentation pages and a lesson quiz.
- Extra study (recent mistakes, recent lessons, leeches) with no SRS effect.
- Dashboard, statistics, level browser, search with filters, and item pages.
- Synonym and note editing, synced to WaniKani.
- Offline-first cache with incremental sync and a durable offline write queue.
- Command palette, help overlay, light and dark themes, and a responsive layout.
- CLI: `login`, `logout`, `sync`, `status`, `doctor`, `version`; `--demo` mode.
