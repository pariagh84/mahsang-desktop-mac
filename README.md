<div align="center">

<img src="docs/images/icon.png" width="128" alt="MahsaNG Desktop for Mac icon">

# MahsaNG for Mac

**Press one button. It finds free VPN servers, tests them, and connects your Mac to the fastest one.**

[![Latest release](https://img.shields.io/github/v/release/pariagh84/mahsang-desktop-mac?label=release&color=f97910)](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest)
![macOS 13 or later, Apple silicon](https://img.shields.io/badge/macOS-13%2B%20Apple%20silicon-2b2b2b)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-2b2b2b)](LICENSE)

### [Download for Mac](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest)

[Website](https://pariagh84.github.io/mahsang-desktop-mac/) · [راهنمای فارسی](README.fa.md)

<img src="docs/images/screenshot.png" width="720" alt="MahsaNG for Mac connected to a server, in light and dark mode, with a list of servers sorted by speed">

<sub>Shown with example servers.</sub>

</div>

MahsaNG is a well-known Android app for getting past internet censorship. This is an **unofficial** version for Macs with Apple silicon (M1 or later). It is free and open source, and it needs no account and no Terminal commands.

It is not made by the MahsaNG team, and it does not include Mahsa's own servers. It uses free servers from public lists instead.

## What it does

- **Connects in one press.** The **M** button finds servers, tests them, and connects to the fastest.
- **Skips dead servers.** After connecting, it checks that pages really load. If the server it picked is dead, it tries the next one.
- **Shows what works.** Working servers come first, fastest at the top, with the country when it is known.
- **Takes your own servers.** Copy a `vless://`, `vmess://`, `trojan://` or `ss://` link, or a whole subscription, and press **+**.
- **Covers the whole Mac.** Every app goes through the connection, including games and Terminal. If the connection drops, traffic waits instead of leaking out.
- **Cleans up after itself.** Your network settings are put back when you disconnect or quit, and after a crash.

## Install

1. Download the `.dmg` file from the [latest release](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest).
2. Open it and drag **MahsaNG Desktop** into **Applications**.
3. Open the app. macOS will block it the first time, because it is not notarized by Apple.
4. Go to **System Settings > Privacy & Security**, scroll down, and click **Open Anyway**. You only do this once.

Each release lists a SHA-256 checksum, so you can check that your download is intact.

## Use

Turn off any other VPN, then press **M**. It turns orange when you are connected. Press it again to disconnect.

| To do this | Do this |
|---|---|
| Use a specific server | Click it, then press **Connect** or **Switch** |
| Get new servers | Press **Find servers** |
| Add your own server | Copy its link, then press **+** or Cmd+V |
| Stop a search | Press **M** or **Stop** |
| Run a speed test, or delete servers | Open the **⋮** menu |

## Before you rely on it

- **The servers belong to strangers.** Whoever runs one can see which sites you visit, though not what you do on sites that use HTTPS. Avoid anything sensitive.
- **macOS asks for your password.** Covering every app needs administrator rights, so macOS asks once each time you open the app. To do without it, turn off **Cover every app on this Mac** in the **⋮** menu. Then only browsers and other apps that follow the Mac's proxy settings are covered.
- **Free servers come and go.** If nothing connects, press **Find servers** or try again in a few minutes.

The app has no ads, accounts or analytics. It contacts GitHub for server lists and routing data, the servers themselves, YouTube to test whether a server works, and Cloudflare or CacheFly when you run a speed test. Your server list stays on your Mac.

## Questions

<details>
<summary><b>Is there an official MahsaNG for Mac?</b></summary>

The official app is for Android: [GFW-knocker/MahsaNG](https://github.com/GFW-knocker/MahsaNG). This project is an independent Mac version built on [MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop).
</details>

<details>
<summary><b>macOS says the app can't be opened. Is something wrong?</b></summary>

No. macOS shows this for any app that is not notarized by Apple, which needs a paid developer account. Follow steps 3 and 4 under [Install](#install).
</details>

<details>
<summary><b>It says "Connected", but a page does not load.</b></summary>

Look at the line under "Connected". If it says the server isn't answering, pick another one and press **Switch**. Also check that no other VPN is running.
</details>

<details>
<summary><b>What does "Direct, without a server" mean?</b></summary>

These entries come from the [Serverless-for-Iran](https://github.com/patterniha/Serverless-for-Iran) project. They open some blocked sites by disguising the connection, without any server. They do not hide your IP address.
</details>

<details>
<summary><b>Does it work on Intel Macs, Windows or Linux?</b></summary>

The download here is only for Apple silicon Macs. For Windows and Linux, see [MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop).
</details>

<details>
<summary><b>How do I remove it?</b></summary>

Disconnect, quit, and move the app to the Trash. To delete its saved servers too, remove `~/Library/Application Support/mahsang`.
</details>

## Build from source

You need [Go](https://go.dev/dl/) and the Xcode command line tools.

```bash
git clone https://github.com/pariagh84/mahsang-desktop-mac.git
cd mahsang-desktop-mac
mkdir -p /tmp/build
bash packaging/package.sh "$PWD" /tmp/build "$PWD/MahsaNG-Desktop.dmg"
```

Run the tests with `go test ./...`. There is also a command-line version in `cmd/mahsang-cli`.

| Folder | What it does |
|---|---|
| `internal/provider`, `internal/parser` | Downloads the public lists and reads share links |
| `internal/tester` | Tests many servers at once and stops when enough work |
| `internal/core` | Runs [Xray-core](https://github.com/XTLS/Xray-core), which carries the traffic |
| `internal/fulltunnel` | Sends the traffic of every app through the connection |
| `internal/sysproxy` | Changes the macOS proxy settings and puts them back |
| `internal/ui` | The window, built with [Fyne](https://fyne.io) |

Found a bug? [Open an issue](https://github.com/pariagh84/mahsang-desktop-mac/issues). Leave out server links and anything else private.

## Credits and license

- [bhdrnmatin/MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop) by MATOK ([@mat_bh](https://t.me/mat_bh)): the desktop app this is built on. MIT license.
- [GFW-knocker/MahsaNG](https://github.com/GFW-knocker/MahsaNG): the original Android app, and the source of the artwork and icon. GPL-3.0.
- The people who keep the public server lists in [`builtin.go`](internal/provider/builtin.go) up to date.

This project is licensed under [GPL-3.0](LICENSE). The MIT notice for MahsaNG_Desktop is in [LICENSE-MahsaNG_Desktop.txt](LICENSE-MahsaNG_Desktop.txt).
