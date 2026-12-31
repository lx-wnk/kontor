# Notifications

Kontor can tell you that something waits for you, that a task failed or that one finished, without an open Kontor tab.
Everything is off by default. Switch it on under Settings › General › Notifications: pick at least one event and one place.

## Tell me when

| Event | Sent for |
| --- | --- |
| Something needs you | a permission request, a question, a plan to review, a task on hold or one that cannot start, an open prompt in a terminal |
| A task failed | a pipeline task whose stage failed, also when a budget or time limit stopped it |
| A task finished | a pipeline task that is done, also one a schedule started |

Each item is sent once, and a session's prompt counts as one item whether you can answer it in Kontor, in the terminal or in both. A form with several questions counts as one item too, except with a Claude Code older than 2.1.162. Kontor waits 15 seconds first, so what you answer at once sends nothing. More than three items at
the same time become one summary. A refinement is sent when its assistant has answered, not while it works.
What was already there when Kontor started, or when you switched the event on, is not sent.

While *Something needs you* is on and no browser is open, Kontor looks for agents every ten seconds instead of not at all.

## Where

- **On this computer** appears on the computer Kontor runs on. It is not available in Docker or without a desktop session.
  - The macOS app shows it under its own name and icon, and a click opens Kontor at what it is about. macOS asks for permission
    when the first notification is sent, so press *Send a test* once. macOS does not ask again after a refusal: *Open System
    Settings* next to the failed test opens System Settings › Notifications › Kontor, where you can allow it.
  - `kontor serve` uses `osascript` on macOS and `notify-send` (package `libnotify-bin` on Debian and Ubuntu) on Linux. A
    click does not open Kontor: Linux closes the notification, macOS may open Script Editor.
- **In this browser** uses Web Push and is set per browser. The browser must be running; a click opens what the
  notification is about. The desktop app cannot receive it, use *On this computer* there.
- **Webhook** posts JSON to a URL of yours.

*Send a test* works before you switch a place on, except in the browser. The result of the last delivery is shown next to
it until Kontor restarts.

## Webhook format

```json
{
  "event": "needs_you",
  "title": "Permission needed",
  "message": "Add login page: Bash",
  "text": "Permission needed\nAdd login page: Bash",
  "url": "http://127.0.0.1:13120/?open=task%3A3f2a…"
}
```

`event` is `needs_you`, `task_failed`, `task_finished`, `summary` or `test`. `text` is title and message with `&`, `<` and
`>` escaped, as Slack incoming webhooks expect. `url` opens the session, refinement chat or task the message is about
(the start page for a summary and a test) and works only on the computer Kontor runs on.

The URL must be reachable at a public address. Private, local and reserved addresses are refused on every delivery, and redirects are
not followed. Kontor waits ten seconds for an answer and tries once more after a network error, HTTP 429 or 5xx. After a
timeout the first request may have arrived too, so expect an occasional duplicate.

With a signing secret, each request carries `X-Kontor-Signature: sha256=<hex>`, the HMAC-SHA256 of the raw body. To check it:

```python
expected = "sha256=" + hmac.new(secret.encode(), body, hashlib.sha256).hexdigest()
valid = hmac.compare_digest(expected, request.headers["X-Kontor-Signature"])
```

See [PRIVACY.md](../../PRIVACY.md) for what leaves your machine.
