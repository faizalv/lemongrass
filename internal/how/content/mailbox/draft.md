# Drafting an outgoing letter

Outgoing mail drafts are only for solo tabs and workgroup leaders, never thinkers. A thinker reports its findings to the leader in the group thread, and the leader drafts the letter if the work calls for one.

Only the human sends a letter, from the Mailbox view in the lemongrass app. Your job is to write the draft folder under `biblio/mailbox/out/<draft-id>/` and tell the human it is ready for review. A change after a letter is sent must be written as a new draft folder.

## Draft folder layout

Pick a short, descriptive `<draft-id>` (lowercase letters, digits and hyphens) and create `biblio/mailbox/out/<draft-id>/` with:

- `manifest.json` describing the letter and its parts.
- Every part file listed in `parts`, stored as regular files inside the draft folder (no symlinks).

```json
{
  "v": 1,
  "type": "handover",
  "to": "Recipient name",
  "title": "Short single-line subject",
  "intent": "Why this letter is sent and what is asked of the recipient.",
  "in_reply_to": "<mail-id>",
  "parts": [
    { "name": "handover.md", "summary": "One-line summary of this part" }
  ],
  "entities": [
    { "kind": "book", "name": "<book-name>" }
  ]
}
```

## Field and type rules

- `v`: required, must be `1`.
- `type`: one of `"handover"`, `"question"` (also used for feedback), or `""` for an untyped knowledge letter.
  - A `"handover"` letter must include a text part named `handover.md`.
  - A `"question"` letter must include a text part named `question.md`.
  - An untyped letter (`""`) has no required root filename.
- `to`: optional display name of the intended reader or contact. Never put a token, key or secret anywhere in a draft.
- `title`: required, single line (no line breaks), at most 200 bytes.
- `intent`: required, at most 1000 bytes. State why the letter is sent and what the recipient should do with it.
- `in_reply_to`: optional 16-character `<mail-id>` when replying to an incoming letter or reader message; omit otherwise.
- `parts`: ordered list of 1 to 100 files in the draft folder. Each `name` is a relative `/`-separated path with no leading `/`, no `..`, no hidden segments starting with `.` and never `manifest.json`. Each `summary` is a single line of at most 200 bytes.
- `entities`: optional list of project `biblio/` items whose files are copied into the packed letter on send. Allowed `kind` values are `"book"`, `"task"`, `"law"` and `"handover"`. Never point to `laws/summary.md` or `handover/whiteboard.md`.

## Content limits

- Text parts must be valid UTF-8 with no NUL bytes.
- Image parts must be PNG, JPEG, GIF or WebP and at most 5 MiB each. Other binary files are rejected.
- Total uncompressed parts must stay within 50 MiB and the packed archive within 25 MiB.
- Keep each part focused with a clear one-line summary so the recipient's model can read the receipt first and fetch only the parts it needs.
