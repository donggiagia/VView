#!/bin/bash
# Works with VView, installed from its package, on an Xfce desktop of its own.
#   linux.sh FOLDER-WITH-e2e-AND-vview-server FOLDER-FOR-PICTURES
if [ -z "$INSIDE" ]; then
  mkdir -p "$2"
  export B=$(realpath "$1") SHOTS=$(realpath "$2") INSIDE=1 W=$(mktemp -d)
  export HOME=$W/home XDG_RUNTIME_DIR=$W/run DISPLAY=:77 XDG_SESSION_TYPE=x11 XDG_CURRENT_DESKTOP=XFCE LANG=C.UTF-8
  export XDG_CONFIG_DIRS=/etc/xdg XDG_DATA_DIRS=/usr/local/share:/usr/share
  mkdir -p "$HOME/Downloads" "$XDG_RUNTIME_DIR"; chmod 700 "$XDG_RUNTIME_DIR"
  Xvfb :77 -screen 0 1280x800x24 -nolisten tcp >"$W/x.log" 2>&1 & X=$!
  export XSERVER=$X
  sleep 1
  dbus-run-session -- bash "$0"; code=$?
  kill $X 2>/dev/null
  exit $code
fi

fails=0
ok() { echo "ok   $*"; }
bad() { echo "BAD  $*"; fails=$((fails + 1)); }
is() { local n=$1; shift; if "$@"; then ok "$n"; else bad "$n"; fi; }
shot() { import -window root "$SHOTS/$1.png"; }
soon() { for _ in $(seq 40); do "$@" >/dev/null 2>&1 && return 0; sleep .25; done; return 1; }
seen() { xdotool search --onlyvisible --name "$1" >/dev/null 2>&1; }
gone() { ! seen "$1"; }
cores() { pgrep -f -- "vview --role=core" | wc -l; }
D=$HOME/.local/share/VView
S=ws://127.0.0.1:18750/ws
cd "$W"
# What the pointer does, by places in the main window.
at() { xdotool mousemove --window "$1" $2 $3 click 1; }

pulseaudio --start --exit-idle-time=-1 2>/dev/null
pactl load-module module-null-sink sink_name=quiet >/dev/null; pactl set-default-sink quiet
python3 -c "
import math,struct,sys
sys.stdout.buffer.write(b''.join(struct.pack('<hh',*(int(6000*math.sin(i*.06)),)*2) for i in range(48000)))" >tone.raw
(while :; do paplay --raw --rate=48000 --channels=2 --format=s16le tone.raw; done) 2>/dev/null &
xfce4-session >xfce.log 2>&1 &
soon seen "xfdesktop\|Desktop" || true
sleep 6
"$B/vview-server" -listen 127.0.0.1:18750 -turn 127.0.0.1:0 -data ids.json >server.log 2>&1 &
sleep 1
shot 0-desktop

echo "== self-check"
GST_DEBUG=2 vview --check >check.txt 2>&1; echo "exit $?"; cat check.txt
is "the check finds nothing wrong" grep -q "Everything works" check.txt
cp VView-log-*.txt "$SHOTS/" 2>/dev/null

echo "== the app"
vview >app.txt 2>&1 &
is "main window" soon seen "^VView 0"
soon grep -q "online as" "$D/vview.log"; is "online" grep -q "online as" "$D/vview.log"
sleep 2; shot 1-main
"$B/e2e" info "$D" >info1.txt; cat info1.txt | cut -d' ' -f2-
is "data folder is private" test "$(stat -c %a "$D")" = 700
vview; sleep 1
is "a second start does not stay" test "$(cores)" = 1

echo "== the log button and the tray"
vview; soon seen "^VView 0"; sleep 1.5
M=$(xdotool search --onlyvisible --name "^VView 0" | tail -1); xdotool windowactivate --sync "$M"
at "$M" 810 456; sleep 1; at "$M" 290 357; sleep 5; shot 5-about
R=$(ls "$HOME"/Downloads/VView-log-*.txt 2>/dev/null | head -1); is "log saved: $R" test -s "$R"
cp "$R" "$SHOTS/saved-log.txt"
xdotool windowminimize "$M"; sleep 1.5
is "minimizing puts it in the tray" gone "^VView 0"

vview; is "opened again" soon seen "^VView 0"

echo "== being controlled"
xfconf-query -c xfce4-desktop -l | grep image-style | head -4
W0=$(xfconf-query -c xfce4-desktop -lv | grep image-style | sort)
: >typed.txt
xterm -geometry 90x24+350+250 -title typing -fa "Noto Sans Mono" -e "cat >$W/typed.txt" &
sleep 1.5
"$B/e2e" use $S "$D" "$SHOTS/2-seen-by-viewer.png" 6 >use.txt 2>&1 &
U=$!
sleep 4.5; shot 2-controlled
W1=$(xfconf-query -c xfce4-desktop -lv | grep image-style | sort)
got=$(xclip -o -selection clipboard 2>/dev/null); is "text copied there arrives here: $got" test "$got" = "chép từ xa"
echo -n "chép ở đây" | xclip -i -selection clipboard
is "the window went away" gone "^VView 0"
wait $U; cat use.txt
is "text copied here arrives there" grep -q 'clipboard="chép ở đây"' use.txt
is "sound arrives" grep -Eq "sounds=[1-9][0-9]" use.txt
is "pictures arrive whole" grep -Eq "pictures=[1-9][0-9]* .*bad=0" use.txt
echo "typed: $(cat typed.txt)"
is "typing" test "$(cat typed.txt)" = "xY7 tiếng Việt ổn € 漢 cả câu"
if [ -n "$W0" ]; then
  is "background picture taken away" test "$W0" != "$W1"
  sleep 2; is "and back" test "$W0" = "$(xfconf-query -c xfce4-desktop -lv | grep image-style | sort)"
fi
D1=$(compare -metric RMSE "$SHOTS/2-seen-by-viewer.png" "$SHOTS/2-controlled.png" null: 2>&1); echo "difference between seen and real: $D1"
pkill -f "title typing"

echo "== chat and a file"
"$B/e2e" talk $S "$D" "$W/peer" >talk.txt 2>&1 & T=$!
mkdir -p "$W/peer"
sleep 4; shot 3-chat-and-question
xdotool search --onlyvisible --name "" getwindowname %@ 2>/dev/null | sort | uniq -c | head -20
xdotool search --onlyvisible --name "^VView$" | while read -r q; do xdotool getwindowgeometry "$q"; done
Q=$(xdotool search --onlyvisible --name "^VView$" | tail -1)
[ -n "$Q" ] && xdotool windowactivate --sync "$Q" && at "$Q" 120 166
sleep 2; shot 4-where-to
xdotool key Return
sleep 2; shot 5-file-here
F=$(find "$HOME" -name "báo cáo*" | head -1); is "file saved: $F" test "$(cat "$F" 2>/dev/null)" = "hello world"
C=$(xdotool search --onlyvisible --name "VView – Chat" | tail -1)
xdotool windowactivate --sync "$C"; at "$C" 302 39; sleep 1.5; shot 5-tucked
eval "$(xdotool getwindowgeometry --shell "$C")"; is "chat put away at the edge: $WIDTH x $HEIGHT at $X,$Y" test "$WIDTH" -le 40 -a "$X" -ge 1230
at "$C" 14 40; sleep 1.5; shot 5-back
eval "$(xdotool getwindowgeometry --shell "$C")"; is "and back: $WIDTH x $HEIGHT at $X,$Y" test "$WIDTH" -ge 300 -a "$((X + WIDTH))" -le 1280
kill $T 2>/dev/null; sleep 1

echo "== staying alive"
kill -9 "$(pgrep -f -- 'vview --role=core' | head -1)"
sleep 5
is "core comes back" test "$(cores)" = 1
"$B/e2e" info "$D" >info2.txt; is "with the same ID and password" cmp -s info1.txt info2.txt
P=$(pgrep -x vview | while read -r p; do tr '\0' ' ' <"/proc/$p/cmdline" | grep -q -- --role || echo "$p"; done | head -1)
kill -9 "$P"; sleep 3
is "so does the supervisor" pgrep -f -- "vview --role=supervisor"
is "and only one core runs" test "$(cores)" = 1

echo "== controlling"
"$B/e2e" host $S testpass99 >host.txt 2>&1 &
soon test -s host.txt
mkdir -p v; ln -sf /usr/bin/vview v/vview
GST_DEBUG=2 "$B/e2e" viewer $S "$(head -1 host.txt)" testpass99 "$W/v/vview" >viewer.txt 2>&1 &
soon seen "^VView [0-9][0-9][0-9] "
sleep 4; shot 6-viewer-question
V=$(xdotool search --onlyvisible --name "^VView [0-9][0-9][0-9] " | tail -1)
xdotool windowactivate --sync "$V"; xdotool key Return
sleep 2; shot 7-viewer
at "$V" 590 300; sleep .5
xdotool key a; xdotool key shift+b; xdotool key F5; xdotool click 4; sleep 1.5
cat host.txt | grep -v "T:m " | tail -20
is "keys reach the other machine" grep -q "input.*Code:KeyA Down:true" host.txt
is "clicks too" grep -q "input {T:b" host.txt
is "the wheel too" grep -q "input {T:w" host.txt
shot 8-viewer-after
at "$V" 720 20; sleep 3; shot 8-sound; pactl list short sink-inputs; pactl list sink-inputs | grep -i "application.name\|corked"
is "sound is played" grep -qi "webkit\|vview" <(pactl list sink-inputs)
grep -i "warn\|error" "$W/viewer.txt" | head -20
L=$W/v/V/vview.log
N=$(grep -c "viewing" "$L"); pkill -f WebKitNetworkPro # cuts the page off, as sleep does on Windows
is "the page returns" soon grep -q "the page is back" "$L"
for _ in $(seq 40); do [ "$(grep -c viewing "$L")" -gt "$N" ] && break; sleep .25; done; sleep 2; shot 8-back
at "$V" 590 300; sleep .5; xdotool key z; sleep 1
is "and the session with it" grep -q "input.*Code:KeyZ Down:true" host.txt
at "$V" 1170 -14; sleep 1.5; shot 9-leaving
is "closing asks first" xdotool getwindowname "$V"

echo "== the end"
cp "$D/vview.log" "$SHOTS/"
[ -f "$W/v/V/vview.log" ] && cp "$W/v/V/vview.log" "$SHOTS/viewer.log"
kill $XSERVER; sleep 5
is "gone with the desktop" test "$(pgrep -x vview | wc -l)" = 0
pgrep -af vview; grep -v "^==" "$W/xfce.log" | grep -i "vview" | head
tail -5 "$D/vview.log"
echo "== log"; cat "$SHOTS/vview.log"
echo "$fails failed"
exit $((fails > 0))
