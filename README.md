# MahsaNG Desktop for Mac

This is a modified copy of
[bhdrnmatin/MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop)
(v0.2.1, MIT license), packaged as a normal Mac app. All credit for the original goes
to its author. It is unofficial and not connected to the MahsaNG team.

Changes from the original:

- **It looks like the MahsaNG Android app.** The icon artwork, colours and layout come
  from [GFW-knocker/MahsaNG](https://github.com/GFW-knocker/MahsaNG) (GPL-3.0).
- **Connect works without `sudo` on macOS.** It sets the system proxy instead of
  creating a TUN device. Your earlier proxy settings are put back on disconnect, on
  quit, or at the next launch after a crash. Apps that ignore the system proxy are not
  covered.
- It picks free local ports, so it no longer fails when another proxy app is running.
- `packaging/package.sh` builds an Apple silicon `.app` and DMG:

      bash packaging/package.sh . /tmp/build MahsaNG-Desktop.dmg

  Needs Go and the Xcode command line tools. `/tmp/build` can be any existing folder.

## License

GPL-3.0 (see `LICENSE`), because of the MahsaNG artwork and design. The MahsaNG_Desktop
code it is built on is MIT (see `LICENSE-MahsaNG_Desktop.txt`).

The original README follows, adjusted for these changes.

---

A cross-platform desktop VPN client in Go — an independent desktop port of the
MahsaNG Android app. It fetches free
v2ray/xray configs from public sources, latency-tests them concurrently, and
routes your whole system through the server you pick.

Built with [Fyne](https://fyne.io) for the UI and
[xray-core](https://github.com/XTLS/Xray-core) embedded as a library (no
external binaries), with system-wide routing via
[tun2socks](https://github.com/xjasonlyu/tun2socks).

## Features

- **GET CONFIG** — pulls fresh configs from several public aggregators at once,
  de-duplicates, keeps a weighted spread across sources, and skips configs that
  failed a test in the last 24h (so you don't re-test known-bad servers)
- **TEST** — real-latency HTTPS probe through each server with 16 concurrent
  workers, stopping early once enough live servers are found. The probe pulls a
  real payload (not just a tiny response), so servers that connect but get
  throttled are caught. Failures are classified by cause —
  *reset / timeout / throttled / blocked / bad cfg* — so you can see *why* a
  server didn't work. **SORT** orders fastest-first.
- **Speed test** (**⋮** menu) — download throughput check for a single server
- **Prune** (**⋮** menu) — **Delete invalid configs** drops tested-failed servers;
  **Delete all configs** clears the whole list (with a confirm)
- **Filter** — the button beside **SORT** shows one config source at a time
- **Connect** — one click starts a local SOCKS5/HTTP proxy *and* a TUN device
  that routes all OS traffic through the server (apps that ignore proxy
  settings included)
- **Clipboard import** — paste a share link, a list, or a whole base64
  subscription blob
- Supported links: `vmess://`, `vless://`, `trojan://`, `ss://`
  (transports: tcp, ws, grpc, http/h2 — security: none, tls, reality)

## Download

Grab the latest binary for your OS from the
[original project's Releases page](https://github.com/bhdrnmatin/MahsaNG_Desktop/releases) — no install, no dependencies:

| OS | Asset | Notes |
|---|---|---|
| Linux | `mahsang-linux-amd64.tar.gz` | run the binary |
| Windows | `mahsang-windows-amd64.zip` | keep `wintun.dll` next to the exe |
| macOS | `mahsang-macos-arm64.tar.gz` | Apple Silicon; first launch: right-click → Open (unsigned) |

Everything works unprivileged **except Connect**, which creates a TUN device
and edits the routing table:

- Linux: `sudo ./mahsang`
- macOS: not needed in this version, which uses the system proxy. Running it with
  `sudo` still uses a TUN device, as in the original.
- Windows: right-click → *Run as administrator*

## Usage

1. **GET CONFIG** (or paste your own subscription/links via the **+** button)
2. **TEST**, then **SORT** — failed servers are labelled by reason
   (reset / timeout / throttled / blocked); the status line shows a breakdown
3. *(optional)* use the **⋮** menu to delete dead servers or clear the list
4. Select a server and press the round **M** button. It turns orange while
   connected. Press it again to restore normal routing.

## Build from source

Requires Go (see `go.mod` for the version) and a C compiler (Fyne uses cgo).

```bash
# Linux build deps for Fyne
sudo apt install gcc libgl1-mesa-dev xorg-dev

go build ./cmd/mahsang     # GUI
go build ./cmd/mahsang-cli # headless CLI
```

On Windows use a MinGW-w64 gcc (e.g. MSYS2); on macOS install the Xcode
command-line tools.

### CLI

`mahsang-cli` exercises the same engine without a GUI:

```
mahsang-cli get               # fetch from built-in providers, list configs
mahsang-cli test <subURL|->   # fetch a subscription URL, ping all, sorted
mahsang-cli ping <share-link> # measure one link
mahsang-cli connect <link>    # local SOCKS tunnel + egress IP check
mahsang-cli speed <link>      # download throughput through one link
```

## How it works

```
provider  →  parser  →  tester  →  core (xray-core)  →  tun (tun2socks)
fetch links  link →      16-worker   SOCKS/HTTP proxy +   TUN device +
from sources  outbound    ping pool   latency/speed probe   route override
              JSON
```

- Config sources implement a small `Provider` interface, so adding a new feed
  is one constructor call (see `internal/provider/builtin.go`)
- Connect excludes the VPN server's own IP from the TUN routes to avoid a
  routing loop, and restores the routing table on disconnect/exit

> **Note on the original Mahsa feed:** mahsaserver.com delivers configs over a
> closed, authenticated protocol that is deliberately unpublished, so this
> port ships public aggregators instead. If that protocol ever becomes
> legitimately available, it slots in as just another `Provider`.

## Known limitations

- On Linux and Windows, Connect requires the whole app to run elevated (privilege
  separation is planned)
- DNS requests to a LAN resolver (e.g. your router) bypass the tunnel —
  use a public DNS while connected
- Windows and macOS TUN routing is new and less battle-tested than Linux —
  issue reports welcome
- Free public configs come and go; expect to re-run GET CONFIG / TEST

## Credits

Powered by **MATOK** — Telegram [@mat_bh](https://t.me/mat_bh)
