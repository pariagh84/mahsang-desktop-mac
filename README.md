<div align="center">

<img src="docs/images/icon.png" width="128" alt="MahsaNG Desktop for Mac icon">

# MahsaNG for Windows, Mac and Linux

**Press one button. It finds free VPN servers, tests them, and connects your computer to the fastest one.**

[![Latest release](https://img.shields.io/github/v/release/pariagh84/mahsang-desktop-mac?label=release&color=f97910)](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest)
![Windows, macOS and Linux](https://img.shields.io/badge/Windows%20%C2%B7%20macOS%20%C2%B7%20Linux-2b2b2b)
[![License: GPL-3.0](https://img.shields.io/badge/license-GPL--3.0-2b2b2b)](LICENSE)

### [Download for Windows, Mac or Linux](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest)

[Website](https://pariagh84.github.io/mahsang-desktop-mac/) · [راهنمای فارسی](README.fa.md)

<img src="docs/images/screenshot.png" width="720" alt="MahsaNG for Mac connected to a server, in light and dark mode, with a list of servers sorted by speed">

<sub>Shown with example servers.</sub>

</div>

MahsaNG is a well-known Android app for getting past internet censorship. This is an **unofficial** version for computers. It is free and open source, and it needs no account and no Terminal commands.

It is not made by the MahsaNG team, and it does not include Mahsa's own servers. It uses free servers from public lists instead.

## What it does

- **Connects in one press.** The **M** button finds servers, tests them, and connects to the fastest.
- **Skips dead servers.** After connecting, it checks that pages really load. If the server it picked is dead, it tries the next one.
- **Shows what works.** Working servers come first, fastest at the top, with the country when it is known.
- **Hides the server's name from the filter.** It reads the settings that PattNG puts into links (Decoy222, split greeting, IPv6), and its sources include [Free-Configs](https://github.com/patterniha/Free-Configs), a short list made for Iran and tested often.
- **Takes your own servers.** Copy a `vless://`, `vmess://`, `trojan://` or `ss://` link, or a whole subscription, and press **+**.
- **Covers the whole computer.** Every app goes through the connection, including games and the terminal. If the connection drops, traffic waits instead of leaking out.
- **Cleans up after itself.** Your network settings are put back when you disconnect or quit, and after a crash.

## Install

| System | Download from the [latest release](https://github.com/pariagh84/mahsang-desktop-mac/releases/latest) | Then |
|---|---|---|
| **Windows** 10 or later | the file that ends in `windows-amd64-setup.exe` | Open it. If SmartScreen appears, choose **More info > Run anyway** |
| **Mac** with Apple silicon, macOS 13 or later | the `.dmg` file | Drag **MahsaNG Desktop** into **Applications** and open it. Then allow it in **System Settings > Privacy & Security > Open Anyway** |
| **Linux** (Ubuntu 22.04, Debian 12 or later) | the `.deb` file, `amd64` for most computers | `sudo apt install ./` and the file's name |

The warnings appear because the app is not registered with Microsoft or Apple, which costs money every year. You only see them once. There is also a portable `.zip` for Windows and a `.tar.gz` for other Linux systems. Each release lists SHA-256 checksums, so you can check that your download is intact.

## Use

Turn off any other VPN, then press **M**. It turns orange when you are connected. Press it again to disconnect.

| To do this | Do this |
|---|---|
| Use a specific server | Click it, then press **Connect** or **Switch** |
| Get new servers | Press **Find servers** |
| Add your own server | Copy its link, then press **+** |
| Stop a search | Press **M** or **Stop** |
| Run a speed test, or delete servers | Open the **⋮** menu |

## Before you rely on it

- **The servers belong to strangers.** Whoever runs one can see which sites you visit, though not what you do on sites that use HTTPS. Avoid anything sensitive.
- **Your computer asks for permission.** Covering every app needs administrator rights. macOS asks for your password once each time you open the app, and Windows and Linux ask when you connect. On a Mac you can do without it: turn off **Cover every app on this Mac** in the **⋮** menu. Then only browsers and other apps that follow the Mac's proxy settings are covered.
- **What has been tested.** The Windows and Linux versions were tested on GitHub's machines, and the Mac version on a real Mac. If something does not work, please open an issue.
- **Free servers come and go.** If nothing connects, press **Find servers** or try again in a few minutes.

The app has no ads, accounts or analytics. It contacts GitHub for server lists and routing data, the servers themselves, YouTube to test whether a server works, and Cloudflare or CacheFly when you run a speed test. Your server list stays on your computer.

## Questions

<details>
<summary><b>Is there an official MahsaNG for computers?</b></summary>

The official app is for Android: [GFW-knocker/MahsaNG](https://github.com/GFW-knocker/MahsaNG). This project is an independent version built on [MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop).
</details>

<details>
<summary><b>Windows or macOS warns about the app. Is something wrong?</b></summary>

No. Both show this for any app whose maker is not registered with them, which costs money every year. The table under [Install](#install) says what to press.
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
<summary><b>Does it work on Intel Macs or Android?</b></summary>

The Mac download is only for Apple silicon (M1 or later). On Android, use the official app, [MahsaNG](https://github.com/GFW-knocker/MahsaNG).
</details>

<details>
<summary><b>How do I remove it?</b></summary>

Disconnect, quit, and uninstall the app in Windows Settings, move it to the Trash on a Mac, or run `sudo apt remove mahsang-desktop` on Linux.
</details>

## Build from source

Every push builds the Windows and Linux versions on GitHub, in [`build.yml`](.github/workflows/build.yml). For the Mac version you need [Go](https://go.dev/dl/) and the Xcode command line tools.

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
| `internal/core` | Runs [Xray-core](https://github.com/patterniha/Xray-core), which carries the traffic |
| `internal/fulltunnel` | Sends the traffic of every app through the connection |
| `internal/sysproxy` | Changes the system's proxy settings and puts them back |
| `internal/ui` | The window, built with [Fyne](https://fyne.io) |

Found a bug? [Open an issue](https://github.com/pariagh84/mahsang-desktop-mac/issues). Leave out server links and anything else private.

## Credits and license

- [WireGuard for Windows](https://git.zx2c4.com/wireguard-windows): the code that stops names from being looked up outside the tunnel. MIT license. The Windows version also contains [Wintun](https://www.wintun.net), unmodified.
- [bhdrnmatin/MahsaNG_Desktop](https://github.com/bhdrnmatin/MahsaNG_Desktop) by MATOK ([@mat_bh](https://t.me/mat_bh)): the desktop app this is built on. MIT license.
- [GFW-knocker/MahsaNG](https://github.com/GFW-knocker/MahsaNG): the original Android app, and the source of the artwork and icon. GPL-3.0.
- [patterniha/Xray-core](https://github.com/patterniha/Xray-core): the version of Xray-core that carries the traffic, with Decoy222. MPL-2.0, unmodified.
- The people who keep the public server lists in [`builtin.go`](internal/provider/builtin.go) up to date.

This project is licensed under [GPL-3.0](LICENSE). The MIT notice for MahsaNG_Desktop is in [LICENSE-MahsaNG_Desktop.txt](LICENSE-MahsaNG_Desktop.txt).
