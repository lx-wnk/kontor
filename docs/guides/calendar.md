# Calendar

The Zentrale's **Calendar** card shows what is left of today and your appointments of tomorrow, each with its time,
length, place and calendar. A **Join** button opens Zoom, Teams, Google Meet, Webex, Whereby and Jitsi links. Kontor only
reads your appointments. It keeps none in its database and gives agents no tool for them.

Connect a calendar in **Settings › Integrations › Calendar**. Both sources can be used at the same time; a calendar that
is in both appears twice, so hide it in one.

## Calendars of this Mac

Only in the [Kontor app for macOS](desktop.md). Turn on **Calendars of this Mac** and allow access when macOS asks. The
card then shows everything the Calendar app shows: iCloud, Google, Exchange and subscribed calendars. Untick a calendar
to leave it out.

- macOS has no permission for reading only. It asks for full access; Kontor uses it to read.
- After a refusal macOS does not ask again. *Open System Settings* opens System Settings › Privacy & Security ›
  Calendars, where you can allow it.
- An app that was built without a Developer ID signature may be asked again after each update.
- **Microsoft 365:** the Calendar app may no longer sync these accounts, because Microsoft is shutting down the interface
  it uses ([Apple's note](https://support.apple.com/en-us/149092)). Add the published link instead.

## Calendar links (iCal)

Works in every installation, also on Linux.

| Calendar | Where the link is |
|---|---|
| Google | The calendar's settings › *Integrate calendar* › *Secret address in iCal format* |
| Outlook, Microsoft 365 | Outlook on the web › Settings › Calendar › Shared calendars › *Publish a calendar*, the ICS link. Your organization can turn this off |
| iCloud | The Calendar app or iCloud.com › share the calendar as a *Public Calendar* |
| Others | Any `https://` or `webcal://` link to an `.ics` calendar |

- Whoever has the link can read the calendar. Kontor stores it encrypted and shows only its host afterwards.
- Kontor fetches a link again when its copy is older than ten minutes and somebody looks at the card. Providers can take
  hours to put a change into the link.
- When a link fails, the last copy stays on the card with the reason below it. The copy is held in memory, so it is gone
  after a restart.
- Links to private or local addresses are refused, a calendar can be 20 MB at most, and 20 links can be saved.
- Repeating events are supported with moved, cancelled and extra dates. Rules that repeat by the hour or shorter show
  only their first date, and a change to "this and all following events" stored as `RANGE=THISANDFUTURE` counts for its
  own date only.

## With a login

When [a login is configured](security.md), the calendar is not available: every user would see the appointments of whoever
runs Kontor.
