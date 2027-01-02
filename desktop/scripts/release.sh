#!/bin/bash
# Builds what is given to other people: a universal app and its disk image,
# signed with a Developer ID, notarized and stapled, and checks the result.
#
#   scripts/release.sh                        # needs the two things below
#   scripts/release.sh --unsigned             # the same without them, to try it
#
# Once on a Mac that releases:
#   - a "Developer ID Application" certificate with its private key in the
#     keychain. SIGN_IDENTITY names it if there are several.
#   - xcrun notarytool store-credentials butter-notary
#
# NOTARY_KEYCHAIN is the keychain file with that profile, if it is not the
# login keychain. CI uses it.
set -euo pipefail
cd "$(dirname "$0")/.."

unsigned=
[ "${1:-}" = --unsigned ] && unsigned=1
fail() { echo "release: $*" >&2; exit 1; }
read_json() { /usr/bin/plutil -extract "$1" raw -o - mygo.json; }

version=$(read_json version)
out=build/darwin-universal
app="$out/Butter Desktop.app"
dmg="$out/butter-desktop-$version.dmg"

# The version in the app says which source it was built from.
[ -z "$(git status --porcelain -- . ../pkg ../go.mod ../go.sum)" ] || fail "there are changes that are not committed"

args=(-platform darwin/universal)
if [ -n "$unsigned" ]; then
  args+=(-skip-notarize)
else
  identities=$(security find-identity -v -p codesigning | sed -n 's/.*"\(Developer ID Application: .*\)"/\1/p' | sort -u)
  if [ -z "${SIGN_IDENTITY:-}" ]; then
    [ -n "$identities" ] || fail "no Developer ID Application certificate in the keychain"
    [ "$(wc -l <<<"$identities")" -eq 1 ] || fail "several certificates, set SIGN_IDENTITY to one of:"$'\n'"$identities"
    SIGN_IDENTITY=$identities
  fi
  profile=$(read_json macos.notarize.keychainProfile)
  xcrun notarytool history --keychain-profile "$profile" ${NOTARY_KEYCHAIN:+--keychain "$NOTARY_KEYCHAIN"} >/dev/null ||
    fail "the notary does not take the credentials: xcrun notarytool store-credentials $profile"
  args+=(-sign "$SIGN_IDENTITY")
  if [ -n "${NOTARY_KEYCHAIN:-}" ]; then
    # mygo.json cannot read the environment. It is put back as it was, and
    # git does not hear of it, or the app would say it was built from
    # changed files.
    cp mygo.json "${TMPDIR:-/tmp}/mygo.json.$$"
    trap 'mv "${TMPDIR:-/tmp}/mygo.json.$$" mygo.json; git update-index --no-assume-unchanged mygo.json' EXIT
    git update-index --assume-unchanged mygo.json
    /usr/bin/plutil -insert macos.notarize.keychain -string "$NOTARY_KEYCHAIN" -r -o mygo.json mygo.json
  fi
fi

rm -rf "$out"
go tool mygo build "${args[@]}"

echo "--- checking"
bin="$app/Contents/MacOS/Butter Desktop"
[ -f "$dmg" ] || fail "there is no $dmg"
[ "$(lipo -archs "$bin" | tr ' ' '\n' | sort | xargs)" = "arm64 x86_64" ] || fail "not universal: $(lipo -archs "$bin")"
[ "$(/usr/bin/plutil -extract LSMinimumSystemVersion raw -o - "$app/Contents/Info.plist")" = 13.0 ] || fail "another minimum system version"
for f in LICENSE.txt THIRD_PARTY_LICENSES.txt; do [ -s "$app/Contents/Resources/$f" ] || fail "$f is missing"; done
# Into variables and files: grep -q ends early, and pipefail takes the
# broken pipe for a failure.
build=$(go version -m "$bin")
grep -q 'vcs.modified=false' <<<"$build" || fail "built from changed files"
bad=$(strings -a "$bin" | grep -cE 'mygo/plugins/automation|/Users/' || true)
[ "$bad" = 0 ] || fail "the binary has the automation plugin, or paths of this machine"
codesign --verify --deep --strict "$app"
if [ -z "$unsigned" ]; then
  signature=$(codesign -d --entitlements - --xml -v "$app" 2>&1)
  grep -q get-task-allow <<<"$signature" && fail "debuggers may attach"
  grep -q 'flags=.*runtime' <<<"$signature" || fail "no hardened runtime"
  spctl -a -vv "$app"
  spctl -a -vv -t open --context context:primary-signature "$dmg"
  xcrun stapler validate "$app"
  xcrun stapler validate "$dmg"
fi
(cd "$out" && shasum -a 256 "$(basename "$dmg")" >SHA256SUMS && cat SHA256SUMS)
echo "release: $dmg is ready${unsigned:+, unsigned: it opens on this Mac only}"
