---
name: kandu
description: Work with Kandu, a kanban tracker, through the `kandu` CLI - find and read cards, boards and pages, create and move cards, comment, triage a board, turn notes into cards, summarise someone's week or what shipped. Use whenever a task mentions Kandu, a card key such as BREW-42, a Kandu board or page.
---

# Kandu CLI

`kandu` prints JSON when its output is not a terminal, so you get JSON without asking. Errors go to stderr with a non-zero exit code: 2 bad usage, 3 not found, 4 not signed in or not allowed, 5 rejected input. Read the error: it says what to do next.

- Check sign-in with `kandu auth status`. If it fails, ask the person to run `kandu auth login`, or to set `KANDU_TOKEN` and `KANDU_URL`. Never ask for a token in chat.
- `kandu <command> --help` shows flags and examples. `kandu commands --json` lists every command.
- Name a card by its number, `#42`, its key `BREW-42` or its URL. Name boards, columns and people by name; `me` is you. Name a page by its code or URL.
- Cut output with `--fields key,title,column` and `--limit`.
- Pass long text with `--description-file -` or `--body-file -` and pipe it in, so quotes and newlines survive.
- Your actions show to the team under the person's name, marked "via" the token. Ask before creating, moving, closing or commenting in bulk. `delete` needs `--yes`; prefer `close`.

## Common commands

```sh
kandu card list --assignee me                      # open cards assigned to you
kandu card list --board Roadmap --state triage     # waiting in triage
kandu card list --board Roadmap --closed lastweek  # what shipped
kandu card show BREW-42 --comments
kandu card create --board Roadmap --title "Fix the sign-in redirect" --assignee me --tag bug
kandu card move 42 --column "In progress"
kandu card close 42                                # also: reopen, postpone, resume
kandu comment add 42 "Fixed in the latest deploy."
kandu step add 42 "Write the migration"; kandu step check 42 1
kandu search sign-in redirect                      # --pages for pages
kandu page show p9xy1p4qtx                         # page as Markdown
kandu api /{workspace}/tags                        # anything else in the API
```

## Triage a board

1. `kandu board show <board>` for its columns, then `kandu card list --board <board> --state triage --limit 0`.
2. Choose per card: a column when it is clear enough to work on (the first working column, never one named "Done"); `postpone` for real but not-now work; `close` only for duplicates, done or unneeded work, naming the duplicate; leave it when you can't tell and say what's missing.
3. Show one table of key, title, choice and reason, unsure ones last. Ask before changing anything.
4. After a yes: `kandu card move <card> --column <column>`, `kandu card postpone <card>` or `kandu card close <card>`. Report what moved where.

## What's on my plate

1. `kandu card list --assignee me --limit 0`, then the same with `--state stalled` and `--state postponing-soon`. For standup notes, add `--closed yesterday` (or `lastweek`).
2. Reply with **Due soon** (next 7 days, overdue first), **Needs attention** (stalled, about to be set aside), **In progress** by board, then **Done** if fetched. End with what to pick up first.
3. Only read.

## Turn notes or a page into cards

1. Get the text: from the person, or `kandu page show <page>` for a page.
2. One card per action; skip decisions, background and done items. Search first with `kandu search <words>` and skip tasks that already have a card.
3. Title: short, starts with a verb, says the outcome. Owner and due date only when the notes name them.
4. Show a table of the proposed cards and ask before creating.
5. After a yes, `kandu card create` once per card. Each call makes a new card, so never repeat one that succeeded. Reply with the new keys.

## Write a changelog

1. `kandu card list --board <board> --closed <period> --limit 0`; periods are today, yesterday, thisweek, lastweek, thismonth, lastmonth, thisyear, lastyear.
2. Leave out duplicates and not-needed cards (`kandu card show <card> --comments` when unsure). Group under headings such as New, Improved, Fixed; one reader-facing line each, ending with the key in brackets.
3. Only read. Offer to save it as a page with `kandu page create --board <board> --title ... --body-file -`.
