#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install wine xvfb xdotool imagemagick python3-fonttools jq curl unzip
#
# Makes screenshot.png, the picture in the readme:
#
#   ./screenshot.sh           # writes it next to this script
#   ./screenshot.sh /tmp      # writes it somewhere else
#
# It builds web4win.exe and runs it with --demo in Wine, on an invisible display
# at 200% scaling. The demo opens the start page.
set -e
cd "$(dirname "$0")"
out=$(realpath "${1:-.}")
app=web4win

# ---- the same in all 4win apps, from here ----

# The dark desktop around the window: the same on all four sides, as a
# percentage of the width of the full picture.
margin=1.5
# The fonts and a Wine prefix, shared by the 4win apps. It can be deleted at
# any time.
cache=${XDG_CACHE_HOME:-$HOME/.cache}/4win-screenshot
fonts=$cache/fonts

missing=
for cmd in awk go wine Xvfb xdotool convert import python3 jq curl unzip flock; do
	command -v $cmd >/dev/null || missing="$missing $cmd"
done
python3 -c 'import fontTools' 2>/dev/null || missing="$missing python3-fonttools"
winres=$(command -v go-winres || echo ~/go/bin/go-winres)
[ -x "$winres" ] || missing="$missing go-winres"
if [ -n "$missing" ]; then
	echo "missing:$missing, see the top of $0" >&2
	exit 1
fi

# One at a time: the apps share the Wine prefix.
mkdir -p "$fonts"
exec 9>"$cache/lock"
flock 9

# Wine has no Segoe UI, Consolas and Calibri. Selawik (of Microsoft),
# Inconsolata made as wide as Consolas, and Carlito take their places: their
# letters are as wide, so everything fits as it does on Windows.
fetch() { # url sha256 file
	[ -f "$3" ] && return
	curl -sfL --max-time 60 -o "$3.tmp" "$1"
	echo "$2  $3.tmp" | sha256sum -c --quiet
	mv "$3.tmp" "$3"
}
fetch https://github.com/microsoft/Selawik/releases/download/1.01/Selawik_Release.zip \
	3f62c51e05e3b5a1e6241cf92a371f0be2ea1183aa87b30718bbd40832a8d423 "$cache/selawik.zip"
google=https://raw.githubusercontent.com/google/fonts
fetch "$google/0b58fb370093f9a9f4ff785d94405710b79de67c/ofl/inconsolata/Inconsolata%5Bwdth,wght%5D.ttf" \
	23ded25b447074d00659392bf9b1123d89df55cb07b0ad9bfef3366d199b5fcb "$cache/inconsolata.ttf"
carlito=$google/605c9f29dd5770762bd7ee8ea8ac4ae7664b2b7b/ofl/carlito/Carlito
fetch "$carlito-Regular.ttf" f6418f708baede9789daef5d458c0f53d2a888af9820e8062934e504fedc6595 "$fonts/carlito.ttf"
fetch "$carlito-Bold.ttf" bb5d20f79b82599ec72983597437373a80f2d2085fa91fc144fd74e876a594db "$fonts/carlitob.ttf"
fetch "$carlito-Italic.ttf" 0b019225e58d702bfedcbd35c21696769f8ee115cb6343f84c2f240312450d1c "$fonts/carlitoi.ttf"
unzip -qoj "$cache/selawik.zip" selawk.ttf selawkb.ttf selawksb.ttf -d "$fonts"
# Consolas is 0.55 em wide; at 11 points and 200% its lines are 36 pixels high.
python3 - "$cache/inconsolata.ttf" "$fonts/mono.ttf" <<'PY'
import sys
from fontTools.ttLib import TTFont
from fontTools.varLib.instancer import instantiateVariableFont
f = instantiateVariableFont(TTFont(sys.argv[1]), {"wdth": 110, "wght": 400})
em = f["head"].unitsPerEm
up, down = round(em * 0.96), round(em * 0.262)
f["hhea"].ascent, f["hhea"].descent, f["hhea"].lineGap = up, -down, 0
o = f["OS/2"]
o.usWinAscent, o.usWinDescent = up, down
o.sTypoAscender, o.sTypoDescender, o.sTypoLineGap = up, -down, 0
for i in 16, 17, 21, 22, 25:
    f["name"].removeNames(nameID=i)
for i, s in {1: "Shot Mono", 2: "Regular", 4: "Shot Mono", 6: "ShotMono-Regular"}.items():
    f["name"].setName(s, i, 3, 1, 0x409)
f.save(sys.argv[2])
PY

# Start the invisible display.
tmp=$(mktemp -d)
export WINEPREFIX=$cache/prefix WINEDEBUG=-all LC_ALL=C.UTF-8
export WINEDLLOVERRIDES="winemenubuilder.exe=d;mscoree=;mshtml="
xvfb=
cleanup() {
	[ -z "$xvfb" ] || { wineserver -k || true; kill "$xvfb" || true; }
	rm -rf "$tmp"
}
trap cleanup EXIT
Xvfb -displayfd 3 -screen 0 2400x1600x24 3>"$tmp/display" >/dev/null 2>&1 9>&- &
xvfb=$!
for _ in {1..50}; do [ -s "$tmp/display" ] && break; sleep 0.1; done
DISPLAY=:$(cat "$tmp/display")
export DISPLAY
unset WAYLAND_DISPLAY

# Set up Wine: the fonts, the message font and colours of Windows 11, 200%
# scaling and a caret that does not blink.
[ -f "$WINEPREFIX/system.reg" ] || timeout 90 wineboot -i >/dev/null 2>&1 9>&-
cp "$fonts"/*.ttf "$WINEPREFIX/drive_c/windows/Fonts/"
python3 - >"$tmp/setup.reg" <<'PY'
import struct
font = struct.pack("<5i8B", 9, 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 0, 0) + "Segoe UI".encode("utf-16le").ljust(64, b"\0")
font = "hex:" + ",".join("%02x" % b for b in font)
# Selawik has no Greek, such as the sum sign.
link = ",".join("%02x" % b for b in b"carlito.ttf,Carlito\0\0")
print(r'''REGEDIT4

[HKEY_CURRENT_USER\Software\Wine\Fonts\Replacements]
"Segoe UI"="Selawik"
"Segoe UI Semibold"="Selawik Semibold"
"Consolas"="Shot Mono"
"Calibri"="Carlito"

[HKEY_LOCAL_MACHINE\Software\Microsoft\Windows NT\CurrentVersion\FontLink\SystemLink]
"Selawik"=hex(7):LINK
"Selawik Bold"=hex(7):LINK

[HKEY_CURRENT_USER\Control Panel\Desktop]
"LogPixels"=dword:000000c0
"FontSmoothing"="2"
"FontSmoothingType"=dword:00000001
"CursorBlinkRate"="-1"

[HKEY_CURRENT_USER\Control Panel\Colors]
"Hilight"="0 120 215"

[HKEY_CURRENT_USER\Control Panel\Desktop\WindowMetrics]'''.replace("LINK", link))
for name in "CaptionFont", "SmCaptionFont", "MenuFont", "StatusFont", "MessageFont", "IconFont":
    print('"%s"=%s' % (name, font))
PY
timeout 60 wine regedit /S "$(winepath -w "$tmp/setup.reg" 2>/dev/null 9>&-)" 9>&-

# open_app starts the app with --demo, in light colours, and waits for its
# window, which gets the given size in pixels (twice that of 100% scaling).
open_app() { # width height arguments...
	local w=$1 h=$2
	shift 2
	env "${app^^}_THEME=light" wine "$app.exe" --demo "$@" >/dev/null 2>&1 9>&- &
	for _ in {1..80}; do
		id=$(xdotool search --onlyvisible --name "$app" 2>/dev/null | head -1) || true
		[ -z "$id" ] || break
		sleep 0.25
	done
	[ -n "$id" ] || { echo "$app did not open a window" >&2; exit 1; }
	xdotool windowsize "$id" "$w" "$h" windowfocus "$id" mousemove 2390 1590
	sleep 2
}

# click clicks at a place in the window and moves the mouse away.
click() { # x y
	xdotool mousemove --window "$id" "$1" "$2" click 1 mousemove 2390 1590
	sleep 1
}

grab() { import -window "$id" "$1"; } # out.png

# bar draws a scroll bar as the thin line of Windows 11, where Wine has the
# thumb between two arrow buttons of 34 pixels. x and y are of its top left. A
# horizontal one includes the corner next to the vertical one.
bar() { # picture.png v|h x y length
	local x=$3 y=$4 len=$5 box n pos area thumb corners
	# Is it there? The arrow buttons have a grey line around them.
	if [ "$2" = v ]; then
		corners="%[fx:max(p{$((x + 17)),$y}.r,p{$((x + 17)),$((y + len - 1))}.r)<0.9]"
		area=1x$((len - 68))+$((x + 17))+$((y + 34))
	else
		corners="%[fx:max(p{$x,$((y + 17))}.r,p{$((x + len - 1)),$((y + 17))}.r)<0.9]"
		area=$((len - 68))x1+$((x + 34))+$((y + 17))
	fi
	[ "$(convert "$1" -format "$corners" info:)" = 1 ] || {
		echo "there is no scroll bar at $x,$y of $5 pixels: did the window of $app change?" >&2
		exit 1
	}
	# The thumb is the white part between the buttons, if there is any.
	box=$(convert "$1" -crop "$area" +repage -colorspace gray -threshold 99% \
		-bordercolor black -border 1 -format '%@' info: 2>/dev/null)
	thumb=()
	if [ "$2" = v ]; then
		IFS=x+ read -r _ n _ pos <<<"$box"
		pos=$((y + 33 + pos))
		[ "$n" -lt 4 ] || [ "$n" -ge $((len - 68)) ] || thumb=(-fill '#858585' -draw "rectangle $((x + 16)),$pos $((x + 19)),$((pos + n - 1))")
		convert "$1" -fill '#f0f0f0' -draw "rectangle $x,$y $((x + 33)),$((y + len - 1))" "${thumb[@]}" "$1"
	else
		IFS=x+ read -r n _ pos _ <<<"$box"
		pos=$((x + 33 + pos))
		[ "$n" -lt 4 ] || [ "$n" -ge $((len - 68)) ] || thumb=(-fill '#858585' -draw "rectangle $pos,$((y + 16)) $((pos + n - 1)),$((y + 19))")
		convert "$1" -fill '#f0f0f0' -draw "rectangle $x,$y $((x + len + 33)),$((y + 33))" "${thumb[@]}" "$1"
	fi
}

# frame adds the title bar of Windows 11, which Wine does not draw here, and
# the desktop around the window.
frame() { # in.png out.png title
	local w h m
	read -r w h < <(identify -format '%w %h\n' "$1")
	m=$(awk -v w="$w" -v p="$margin" 'BEGIN { printf "%.0f", w * p / (100 - 2 * p) }')
	convert -size "${w}x$((h + 60))" xc:'#f3f3f3' \
		"$1" -geometry +0+60 -composite \
		\( winres/icon.png -resize 32x32 \) -geometry +16+12 -composite \
		-font "$fonts/selawk.ttf" -pointsize 24 -fill '#1a1a1a' -annotate +60+38 "$3" \
		-fill none -stroke '#1a1a1a' -strokewidth 2 \
		-draw "line $((w - 56)),18 $((w - 36)),38 line $((w - 36)),18 $((w - 56)),38" \
		-draw "roundrectangle $((w - 148)),18 $((w - 128)),38 2,2" \
		-draw "line $((w - 240)),28 $((w - 220)),28" "$tmp/window.png"
	convert -size "$((w + 2 * m))x$((h + 60 + 2 * m))" gradient:'#4a4846'-'#3f3e3c' \
		"$tmp/window.png" -geometry "+$m+$m" -composite \
		-depth 8 -strip "$2"
	ls -l "$2"
}

# Build the exe with icon, manifest and version info.
version=$(jq -r '.RT_VERSION["#1"]["0000"].fixed.file_version' winres/winres.json)
"$winres" make --in winres/winres.json --arch amd64 --out "cmd/$app/rsrc"
GOOS=windows GOARCH=amd64 go build -ldflags="-H windowsgui -X main.version=${version%.*}" -o "$app.exe" "./cmd/$app"

# ---- the same in all 4win apps, up to here ----

open_app 2200 1520
grab "$tmp/shot.png"
bar "$tmp/shot.png" v 2166 148 1320
frame "$tmp/shot.png" "$out/screenshot.png" "$(xdotool getwindowname "$id")"
