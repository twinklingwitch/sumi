# Changelog

## Unreleased

- Simple mode (`--simple`, or `"simple": true`): a plain, Unix-style interface with
  mutt/newsboat-like layout and keys, the terminal's ANSI colours, man-page style item pages,
  `[y/n]` prompts on the message line, and a vim-style `:` command line with abbreviations,
  tab completion, history and `:set`.
- `--no-color`, and the `NO_COLOR` environment variable, disable colour.
- Undo in reviews, lesson quizzes and practice: `u` (or `backspace`) takes back the last answer
  and puts it back in the field for editing. Completed items are now sent to WaniKani when you
  move to the next question rather than immediately, so even an item's final answer can be undone.
  Answers held this way are queued for the next sync if Sumi exits. Turn it off with `allow_undo`.
- Review and recent-mistake lists keep a stable order instead of reshuffling on every redraw.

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
