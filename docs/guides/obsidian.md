# Obsidian vault

Point the dashboard at a local [Obsidian](https://obsidian.md) vault, via the
[Local REST API](https://github.com/coddingtonbear/obsidian-local-rest-api) community plugin, from
**Settings → Integrations → Obsidian**: base URL, vault root, API key, and TLS mode. All four settings apply as
soon as they are saved, and `baseURL`/`vaultRoot`/`apiKey` are a required trio: set all three, or
none. With only one or two set the vault stays off, and the next start **fails** and names the missing keys, rather than
booting with the vault silently disabled — a vault you configured and that quietly does not run is
worse than a refused start. Clearing all three in the panel (the API key field included) turns the
integration back off.

The panel shows two times: *Full index* is the last run of **Index now**, which never runs by itself;
*Notes and links* is when Kontor last read the list of notes for Know-how and the hub, which it does by
itself while one of them is open, at most once a minute.

Once configured, **Index now** in the same panel (or `POST /api/obsidian/index`) turns vault notes
into searchable memory pointers — but only once the `obsidian.read`, `obsidian.search`, and
`memory.write` capability grants exist. A fresh install denies the run otherwise:

```bash
kontor grants add obsidian.read --pattern '*' --scope global --mode allow
kontor grants add obsidian.search --pattern '*' --scope global --mode allow
kontor grants add memory.write --pattern '*' --scope global --mode allow
```

(or the same three from **Settings → Access → Grants**). Agents can also reach the vault directly — read,
search, write, and delete a note — through four MCP tools gated the same way; see
[MCP endpoint](mcp.md#scopes) for the scopes and
[Security](security.md#obsidians-tls-trust-model) for the TLS trust model.

## Know-how page

This section is about the vault. The page also shows the documents of your projects, which needs no
Obsidian: see [Know-how folders](configuration.md#know-how-folders).

The **Know-how** page lists the vault's notes (the same set the hub draws) by folder. The search
looks at names and, from two characters on, at the text of the notes and shows the passage it found; matches by
name come first. A note
shows its rendered body, the notes it links to or is linked from, and the agents that read or wrote it,
each opening in Fleet; **Edit with Kontor session** attaches the note to the next message in the Kontor
session dock and **Open in Obsidian** opens it there. Three read-only routes feed it, both behind the
`memory.read` grant that also gates the graph:

- `GET /api/obsidian/note?path=<vault-relative path>` returns `{path, body, mtimeMs}` for a note the vault
  graph lists. An empty, absolute or `..` path answers `400`; any other path the graph does not list
  answers `404` without reading the vault.
- `GET /api/obsidian/search?q=<text>` returns `{hits: [{path, snippet}]}` from the vault's own search, only for
  notes the graph lists. An empty text or one over 200 characters answers `400`.
- `GET /api/obsidian/references` returns `{configured, refs: [{path, sessionId, kind, atMs}]}`, `kind`
  being `read` or `wrote`: every vault note the sessions Kontor currently tracks touched, from their
  Read, Edit, Write and MultiEdit calls on files under the vault folder and from Kontor's own
  `obsidian_read` / `obsidian_write` MCP tools. Notes outside the graph are left out.

The page fetches references when it opens, on window focus and when the tab becomes visible again, at
most once a minute; it does not poll. The same on-disk touches feed the hub's agent-to-note edges.
