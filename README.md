# static-httpd

A single-binary static file server for the polyglot site — the dependency-light
replacement for `python3 -m http.server` / `npx serve`.

**Why it exists.** We're already shipping Go binaries to the target (Bosun, the
backends). Serving the site's static files from a plain Go binary too means the
box needs **no python and no node** to serve the site — no version drift, no
PATH surprises, no `npx` fetch. It's deliberately *not* PureScript: a static file
server is pure stdlib `http.FileServer` (content-types, byte ranges, conditional
GET, `index.html`, traversal-safety all handled), so there is no logic worth
typing and nothing to dogfood that Bosun doesn't already prove.

## Build (one line, stdlib only — no go.mod needed)

```bash
go build -o static-httpd main.go
```

Produces a ~7.5 MB self-contained binary with no runtime dependency.

## Run

```bash
./static-httpd -port 3040 -root /abs/path/to/site/public
```

Flags (env `PORT` / `ROOT` also honoured; flags win):

| flag    | default | meaning                                                       |
|---------|---------|---------------------------------------------------------------|
| `-port` | `8080`  | TCP port to listen on                                         |
| `-root` | `.`     | directory to serve                                            |
| `-spa`  | `false` | serve `index.html` for paths that don't resolve to a file     |

The polyglot site uses hash routing, so `-spa` is off by default; turn it on for
a path-routed SPA that needs deep-link fallback.

## Where it's wired

Bosun's `fixtures/polyglot-up` deployment launches the `website` role with this
binary instead of `npx serve` (see that fixture's `startCommand`). Build the
binary first; the launch line runs `./static-httpd` from this directory.
