# Hubwagen

Hubwagen hauls Headlamp plugins from [Artifact Hub](https://artifacthub.io)
into your own Nexus repository — like a pallet truck for plugin artifacts.

It is a small GUI tool (Windows and Linux) that:

1. **Browses Artifact Hub** for Headlamp plugins (search, details).
2. **Downloads** the plugin archives into a local repository
   (`~/Hubwagen`), verifying every download against its sha256 checksum.
3. **Generates an `index.json`** from the downloaded files — the static
   catalog format consumed by Headlamp's in-cluster plugin manager.
4. **Uploads** archives and index into a Nexus OSS **raw hosted**
   repository via HTTP PUT.

The resulting catalog URL
(`https://<nexus>/repository/<repo>/index.json`) can be added directly in
Headlamp under *Plugin Manager → Catalog Settings → Static index*.

## Usage

Start `hubwagen` (Linux) or `hubwagen.exe` (Windows) — no installation
required.

- **Browse Artifact Hub**: search, select a plugin, press *Download*.
- **Local Repository**: shows downloaded archives and a live preview of the
  generated `index.json`.
- **Upload to Nexus**: enter the Nexus base URL (e.g. `http://nexus:8081`),
  the raw hosted repository name, username and password, then
  *Test connection* and *Upload plugins + index.json*.

Settings are persisted between runs (including the password, stored in the
Fyne preferences file of your user profile — treat accordingly).

### Nexus prerequisites

- A **raw (hosted)** repository with deployment policy **Allow redeploy**.
- The uploading user needs write permission on that repository.
- Headlamp fetches index and archives anonymously, so anonymous read access
  must be enabled.

## Building

Linux (needs gcc plus X11/GL headers for Fyne):

```
go build -o hubwagen ./cmd/hubwagen
```

Windows binary, cross-compiled on Linux via MinGW (see `build/build-windows.sh`
for a containerized variant):

```
CGO_ENABLED=1 CC=x86_64-w64-mingw32-gcc GOOS=windows GOARCH=amd64 \
  go build -ldflags "-s -w -H=windowsgui" -o hubwagen.exe ./cmd/hubwagen
```

## Tests

```
go test ./internal/...
```

End-to-end test against a live Nexus (uploads a real plugin from Artifact
Hub and fetches it back anonymously):

```
go test -tags e2e ./internal/e2e -v \
  -nexus-url=http://nexus:8081 -nexus-repo=headlamp-plugins \
  -nexus-user=<user> -nexus-pass=<password>
```
