# Third-party notices

Dukou's own source, branding, documentation and interface artwork are released
under the MIT + NO CLAUDE License (MITNC-1.0) in [LICENSE](LICENSE), the same
license used by `dst-management-platform-desktop`.

## Go modules linked into the desktop app

The following modules are in the runtime dependency graph of both
`windows/amd64` and `darwin/arm64` builds. They can also be checked in a built
binary with `go version -m` (Windows: `Dukou.exe`, macOS:
`Dukou.app/Contents/MacOS/Dukou`).

| Component | Version | License | Project |
|---|---|---|---|
| MyGo (native UI, desktop runtime and packager) | `v1.0.0-beta.15` | MIT | <https://github.com/egoist/mygo> |
| go-qrcode (local QR-code PNG generation) | `v0.0.0-20200617195104-da1b6568686e` | MIT | <https://github.com/skip2/go-qrcode> |
| willscott/go-nfs (NFSv3 and NFSv4.0 server) | `v0.1.1` | Apache-2.0 | <https://github.com/willscott/go-nfs> |
| go-nfs-client (runtime RPC/XDR dependency of go-nfs) | `v0.0.0-20261119163802-435f28074572` | BSD-2-Clause | <https://github.com/willscott/go-nfs-client> |
| go-git/go-billy/v5 (filesystem interface for NFS) | `v5.9.2` | Apache-2.0 | <https://github.com/go-git/go-billy> |
| google/uuid (opaque NFS handles) | `v1.6.0` | BSD-3-Clause | <https://github.com/google/uuid> |
| hashicorp/golang-lru/v2 (NFS handle cache) | `v2.0.7` | MPL-2.0 | <https://github.com/hashicorp/golang-lru> |
| rasky/go-xdr (XDR codec) | `v0.0.0-20170124162913-1a41d1a06c93` | ISC | <https://github.com/rasky/go-xdr> |
| ebitengine/purego (native calls through MyGo) | `v0.11.1` | Apache-2.0 | <https://github.com/ebitengine/purego> |
| go-text/typesetting (text shaping through MyGo) | `v0.3.5` | Unlicense OR BSD-3-Clause | <https://github.com/go-text/typesetting> |
| golang.org/x/net (IPv4 multicast sockets) | `v0.65.0` | BSD-3-Clause | <https://cs.opensource.google/go/x/net> |
| golang.org/x/sys | `v0.51.0` | BSD-3-Clause | <https://cs.opensource.google/go/x/sys> |
| golang.org/x/text | `v0.45.0` | BSD-3-Clause | <https://cs.opensource.google/go/x/text> |

Go-nfs-client is a production, transitive dependency of willscott/go-nfs; it
is not a test-only module. The complete selected versions and checksums are
recorded in [go.mod](go.mod) and [go.sum](go.sum). The Go standard library is
distributed under its BSD-style license.

`go.mod` also contains modules used only to build with the MyGo tool (for
example ProtonMail/go-crypto, cloudflare/circl, klauspost/compress,
ulikunitz/xz, go.digitalxero.dev/rpm, golang.org/x/crypto and
golang.org/x/image). Those modules are not linked into the desktop
application. Their own license texts are available from their upstream
projects and module distributions.

## Development-only tools and assets

- **FFmpeg 8.1.1** was used during development to generate the synthetic demo
  media in [demo/海风放映室](demo/海风放映室). FFmpeg is not bundled with
  Dukou. The generated video loop and audio tones contain no third-party
  footage, music, fonts, photographs or other copyrighted works.
- **Google Chrome** and Microsoft Edge were used only for end-to-end browser
  checks through [scripts/browser-check.mjs](scripts/browser-check.mjs). They
  are not bundled with Dukou.
- **NSIS** is downloaded by the MyGo CLI on Windows to create the installer;
  it is not part of the app runtime.
- **html/template** and the other Go standard-library packages used by the
  file server ship as part of the compiled application under Go's BSD license.

## Fonts

Dukou's native UI uses fonts already installed by the operating system
(through MyGo) and ships no font files. The browser directory page uses a CSS
font stack of common system fonts and ships no web fonts.

## Demo media

Everything under [demo/海风放映室](demo/海风放映室) was generated for this project
with FFmpeg and image-generation tooling: animated colour gradients, synthetic
sine-wave tones, and stills taken from the generated video. The Dukou
wordmark, icon, UI illustrations and screenshots in this repository are
original project artwork. The demo `.env` file is a harmless test fixture for
the hidden-file behaviour; it contains no credential.
