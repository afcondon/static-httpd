# static-httpd

A single-binary static file server: the dependency-light replacement for
`python3 -m http.server` / `npx serve`. It serves the Atlantis rig's one origin
(`:3023`) and Minard's frontend. It began as the polyglot site's file server, in
`polyglot-deploy/static-httpd`; that site was retired on 2026-12-12 and the tool
moved here, history and all.

**Why it exists.** We're already shipping Go binaries to the target (Bosun, the
backends). Serving static files from a plain Go binary too means the
box needs **no python and no node** to serve them — no version drift, no
PATH surprises, no `npx` fetch. It's deliberately *not* PureScript: a static file
server is pure stdlib `http.FileServer` (content-types, byte ranges, conditional
GET, `index.html`, traversal-safety all handled), so there is no logic worth
typing and nothing to dogfood that Bosun doesn't already prove.

## Build (one line, stdlib only)

```bash
go build -o static-httpd .
```

`go build -o static-httpd main.go` works too, without the `go.mod`. The binary
stays out of git.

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
| `-mount` | — | `/prefix/=dir`: serve a directory under a prefix, prefix stripped. Repeatable |
| `-proxy` | — | `/prefix=http://host:port`: pass matching paths to a server, path kept whole. Repeatable |

`-mount` and `-proxy` put several apps on **one origin**, which is what lets
their pages share `localStorage` and `BroadcastChannel`. The Atlantis rig uses
them on `:3023` (Bosun's `fixtures/atlantis/compose.yml`, `triggerfish-frontend`).
With any `-proxy` there is no write deadline, since a proxied request can be long.

`-spa` is off by default; turn it on for a path-routed SPA that needs deep-link
fallback.

## Caching

Files from `-root` and every `-mount` carry `Cache-Control: no-cache`, so a
browser asks before reusing one (a cheap 304 when nothing changed). With only
`Last-Modified` a browser may reuse a file for a tenth of its age without
asking, and a page can then run a fresh bundle against a stale module beside it.
Proxied responses keep whatever their own server sends.

## Where it's wired

- **Atlantis** (`:3023`, Bosun `fixtures/atlantis/compose.yml`,
  `triggerfish-frontend`): Triggerfish at the root, geode-web mounted at
  `/geode/`, and Quadrat, Pinakes, `/api/*` (the Friends server on `:3029`) and
  Limulus (`:3036`) proxied.
- **Minard** (Bosun `fixtures/minard/compose.yml`, `minard-frontend`).
- **Conspicillum**'s `make serve`.

Each runs `./static-httpd` from this directory, so build the binary first.

## Licence

MIT. See `LICENSE`.
