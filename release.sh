#!/bin/bash
#
# go install github.com/tc-hib/go-winres@latest
# sudo apt install jq wixl msitools gh
# go install github.com/mevdschee/simplysign-go/cmd/ssctl@latest
#
# Code signing uses ssctl (github.com/mevdschee/simplysign-go) with the Certum
# certificate of Maussoft B.V., whose key stays in the Certum cloud
# (SimplySign). Run "ssctl login" first, with a token from the SimplySign
# mobile app. ssctl adds the intermediate CA and a Certum timestamp by itself,
# and needs neither SimplySign Desktop nor its PKCS#11 library.
#
# Releases a new version of web4win:
#
#   ./release.sh          # 0.1.0 -> 0.1.1 (build, the default)
#   ./release.sh minor    # 0.1.1 -> 0.2.0
#   ./release.sh major    # 0.2.0 -> 1.0.0
#   ./release.sh msi      # only build the files of the current version
#   ./release.sh linux    # only build the Linux files of the current version
#
# The version is file_version in winres/winres.json, as
# "major.minor.build.revision". Windows Installer only compares the first
# three numbers, so every release raises at least the build. The revision
# goes up on every release as well.
#
# The script builds dist/web4win-<version>-amd64.msi, the portable
# dist/web4win-<version>-amd64.exe (the same exe the MSI installs), the
# portable dist/web4win-<version>-arm64.exe (wixl cannot build an arm64 MSI;
# Windows 11 on ARM runs the amd64 one emulated) and dist/SHA256SUMS, commits
# and pushes the version bump and creates the GitHub release v<version> with
# those files and the Linux ones. With "msi" it stops after building: nothing
# is changed, committed or published, which is for trying the installer.
#
# For Linux it builds, for amd64 and arm64, dist/web4win-<version>-linux-<arch>.tar.gz
# (the binary, web4win.desktop, web4win.png and LICENSE in a folder) and
# dist/web4win_<version>_<arch>.deb (depends on libgtk-4-1). The Linux build
# uses GTK through puregotk, without cgo, so both cross compile. They are not
# signed; SHA256SUMS lists them. "linux" only builds these, without the
# tests, the Windows files or signing, and needs only go, jq and dpkg-deb.
set -e
cd "$(dirname "$0")"

part=${1:-build}
case $part in major | minor | build | msi | linux) ;; *)
	echo "usage: $0 [major|minor|build|msi|linux]" >&2
	exit 1
	;;
esac
dry=
[ $part != msi ] && [ $part != linux ] || dry=1
if [ -z "$dry" ] && [ -n "$(git status --porcelain)" ]; then
	echo "working tree not clean, commit first" >&2
	exit 1
fi

# Code signing, required for a release, optional for "msi".
signing=1
if [ $part = linux ]; then
	signing=
elif ! command -v ssctl >/dev/null || ! ssctl info >/dev/null; then
	[ $part = msi ] || {
		echo "cannot sign: install ssctl and run \"ssctl login\", see the top of $0" >&2
		exit 1
	}
	echo "warning: building unsigned, ssctl not found or not logged in" >&2
	signing=
fi
sign() {
	[ -n "$signing" ] || return 0
	ssctl sign --name web4win --url https://github.com/maussoft/web4win "$1"
}

# Bump the version.
json=winres/winres.json
ver=$(jq -r '.RT_VERSION["#1"]["0000"].fixed.file_version' $json)
IFS=. read -r major minor build revision <<<"$ver"
case $part in
major) major=$((major + 1)) minor=0 build=0 ;;
minor) minor=$((minor + 1)) build=0 ;;
build) build=$((build + 1)) ;;
esac
[ -n "$dry" ] || revision=$((revision + 1))
version=$major.$minor.$build
if [ -z "$dry" ]; then
	jq --arg v "$version" --arg fv "$version.$revision" '
	  .RT_VERSION["#1"]["0000"].fixed.file_version = $fv |
	  .RT_VERSION["#1"]["0000"].fixed.product_version = $fv |
	  .RT_VERSION["#1"]["0000"].info["0409"].FileVersion = $v |
	  .RT_VERSION["#1"]["0000"].info["0409"].ProductVersion = $v
	' $json >$json.tmp && mv $json.tmp $json
	echo "Releasing web4win $version (revision $revision)"
fi

rm -rf dist && mkdir dist
files=
if [ $part != linux ]; then
	# Build the exe: icon, manifest and version info (cmd/web4win/rsrc_windows_amd64.syso,
	# not committed) and the version, which the About window shows.
	~/go/bin/go-winres make --arch amd64,arm64 --out cmd/web4win/rsrc
	go test ./...
	GOOS=windows go vet ./...
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags="-H windowsgui -s -w -X main.version=$version" -o dist/web4win.exe ./cmd/web4win
	arm=dist/web4win-$version-arm64.exe
	GOOS=windows GOARCH=arm64 go build -trimpath -ldflags="-H windowsgui -s -w -X main.version=$version" -o $arm ./cmd/web4win
	# Sign the exes before the MSI is built, so the MSI installs the signed exe.
	sign dist/web4win.exe
	sign $arm

	# Build the MSI.
	msi=dist/web4win-$version-amd64.msi
	go run ./tools/mkico dist/web4win.ico winres/icon.png winres/icon48.png winres/icon32.png winres/icon16.png
	wixl -a x64 -D Version="$version" -D FileVersion="$version.$revision" \
		-D ExePath=dist/web4win.exe -D IconPath=dist/web4win.ico \
		-o $msi installer/web4win.wxs

	# wixl removes the old version right after InstallValidate, outside the
	# installation transaction: if the new install then fails, nothing is left.
	# Move RemoveExistingProducts after InstallInitialize, so a failed upgrade
	# rolls back to the old version (WiX: Schedule="afterInstallInitialize").
	msiinfo export $msi InstallExecuteSequence >dist/seq.idt
	sed -i 's/^RemoveExistingProducts\t\t1401\r\?$/RemoveExistingProducts\t\t1501\r/' dist/seq.idt
	grep -q $'^RemoveExistingProducts\t\t1501\r$' dist/seq.idt
	msibuild $msi -i dist/seq.idt
	rm dist/seq.idt
	# The exe must be versioned in the File table, see installer/web4win.wxs.
	msiinfo export $msi File | grep -q $'\t'"$version.$revision"$'\t'
	# Sign the MSI last, any change to it after this breaks the signature.
	sign $msi

	# The portable amd64 exe and the checksums.
	exe=dist/web4win-$version-amd64.exe
	cp dist/web4win.exe $exe
	files="$msi $exe $arm"
fi

# The Linux files: a tar.gz to run from anywhere and a .deb, for each arch.
GOOS=linux go vet ./...
for arch in amd64 arm64; do
	bin=dist/linux-$arch/web4win
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -ldflags="-s -w -X main.version=$version" -o $bin ./cmd/web4win

	name=web4win-$version-linux-$arch
	mkdir dist/$name
	cp $bin dist/$name/web4win
	cp installer/web4win.desktop dist/$name/
	cp winres/icon.png dist/$name/web4win.png
	cp LICENSE dist/$name/
	tgz=dist/$name.tar.gz
	tar -C dist --owner=0 --group=0 --numeric-owner --mode=go-w -czf $tgz $name
	rm -r dist/$name

	root=dist/deb-$arch
	install -Dm755 $bin $root/usr/bin/web4win
	install -Dm644 installer/web4win.desktop $root/usr/share/applications/web4win.desktop
	install -Dm644 winres/icon.png $root/usr/share/icons/hicolor/256x256/apps/web4win.png
	for s in 48 32 16; do
		install -Dm644 winres/icon$s.png $root/usr/share/icons/hicolor/${s}x$s/apps/web4win.png
	done
	install -Dm644 LICENSE $root/usr/share/doc/web4win/copyright
	mkdir $root/DEBIAN
	cat >$root/DEBIAN/control <<-EOF
		Package: web4win
		Version: $version
		Architecture: $arch
		Maintainer: Maurits van der Schee <maurits@vdschee.nl>
		Depends: libgtk-4-1 (>= 4.12)
		Section: web
		Priority: optional
		Installed-Size: $(du -sk --exclude=DEBIAN $root | cut -f1)
		Homepage: https://github.com/maussoft/web4win
		Description: small web browser
		 web4win is a small web browser with its own HTML and CSS engine.
	EOF
	deb=dist/web4win_${version}_$arch.deb
	dpkg-deb --root-owner-group -Zxz --build $root $deb >/dev/null
	rm -r $root dist/linux-$arch
	files="$files $tgz $deb"
done

(cd dist && for f in $files; do sha256sum "$(basename $f)"; done >SHA256SUMS)
ls -l $files
cat dist/SHA256SUMS
[ -z "$dry" ] || exit 0

# Commit, push and publish.
git commit -q -m "Release v$version" $json
git push
gh release create v$version --title v$version $files dist/SHA256SUMS
