#!/bin/bash
# check.sh <tunnel|window> <linux|windows>: for GitHub's runners, which are
# thrown away afterwards: covers the whole computer for a moment, and opens the
# installed app like a user would.
set -uo pipefail
ID=mahsang-desktop NAME="MahsaNG Desktop" FILE=
bad=0; no() { echo "FAIL: $*"; bad=1; }
W="$(mktemp -d)/wintun"; mkdir -p pictures "$W"
[ "$2" = windows ] && (cd "$W/.." && unset CDPATH && 7z x -y -bso0 "$OLDPWD"/build/*portable.zip && cp */wintun.dll wintun/)
if [ "$1" = tunnel ]; then
  if [ "$2" = windows ]; then
    go test -c -o "$W/t.exe" ./internal/fulltunnel && (cd internal/fulltunnel && REAL=all "$W/t.exe" -test.run TestReal -test.v) || bad=1
    true
  else
    go test -c -o "$W/t" ./internal/fulltunnel && (cd internal/fulltunnel && sudo REAL=all "$W/t" -test.run TestReal -test.v) || bad=1
    true
  fi
  exit $bad
fi
if [ "$2" = linux ]; then
  export DISPLAY=:77 LANG=C.UTF-8 LIBGL_ALWAYS_SOFTWARE=1
  Xvfb :77 -screen 0 1280x900x24 >/dev/null 2>&1 & sleep 2
  sudo apt-get install -qy ./build/*.deb >/dev/null || { echo "FAIL: does not install"; exit 1; }
  desktop-file-validate "/usr/share/applications/$ID.desktop" || bad=1
  sudo -E env HOME=/root "$ID" $FILE > pictures/log.txt 2>&1 & sleep 8
  import -window root pictures/start.png
  pgrep -x "${ID:0:15}" >/dev/null || { no "ended by itself"; cat pictures/log.txt; }
  sudo -E env HOME=/root timeout 6 "$ID" $FILE || no "runs twice"
  own=$(curl -s -m 20 https://api.ipify.org)
  win=$(xdotool search --name MahsaNG | tail -1); eval "$(xdotool getwindowgeometry --shell "$win")"
  xdotool mousemove $((X + WIDTH/2)) $((Y + 90)) click 1; sleep 6; import -window root pictures/busy.png
  ip=""; for _ in $(seq 40); do sleep 4; ip route get 1.1.1.1 | grep -q vpnapp && ip=$(curl -s -m 15 https://api.ipify.org) && [ -n "$ip" ] && [ "$ip" != "$own" ] && break; done
  import -window root pictures/on.png
  [ -n "$ip" ] && [ "$ip" != "$own" ] && echo "ok: every program has another address (${ip##*.})" || { no "did not connect"; tail -30 pictures/log.txt; }
  sudo pkill -TERM -x "${ID:0:15}"; sleep 3; pgrep -x "${ID:0:15}" >/dev/null && no "does not close"
  ip route get 1.1.1.1 | grep -q vpnapp && no "the tunnel stays"
else
  # The runner has no graphics card, so Mesa draws instead. Users do not need it.
  curl -fsSL --retry 4 -o "$W/m.7z" https://github.com/pal1000/mesa-dist-win/releases/download/26.3.3/mesa3d-26.3.3-release-msvc.7z && echo "13e1eac06eae95235d9fc539479e76249aae620073db2a9f3724c25a4d92f48c  $W/m.7z" | sha256sum -c --quiet - && (cd "$W" && 7z x -y -bso0 m.7z) || no "no Mesa"
  MESA="$(cygpath -w "$W/x64")" powershell -NoProfile -File packaging/check.ps1 -Name "$NAME" -Id "$ID" -Setup "$(cygpath -w "$PWD"/build/*setup.exe)" -File "$FILE" || bad=1
fi
exit $bad
