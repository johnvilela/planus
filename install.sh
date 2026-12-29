#!/bin/sh
# Install or update Planus: download the binary of a release, check it,
# set up the database and put the binary in a folder of the PATH. Before
# an update changes the database, the script keeps a copy of it. After an
# update, the new binary writes the skills of the AI agents again.
#
#   curl -fsSL https://raw.githubusercontent.com/johnvilela/planus/master/install.sh | sh
#
# Environment variables:
#   PLANUS_VERSION       Release to install, for example v0.1.0. Default: the newest.
#   PLANUS_INSTALL_DIR   Folder of the binary. Default: ~/.local/bin.
#   PLANUS_DB            Database file. Default: ~/.planus/planus.db.
set -eu

releases="${PLANUS_RELEASES_URL:-https://github.com/johnvilela/planus/releases}"
directory="${PLANUS_INSTALL_DIR:-$HOME/.local/bin}"

fail() {
  echo "planus install: $1" >&2
  exit 1
}

# The release has one binary for each system it supports.
system="${PLANUS_SYSTEM:-$(uname -s) $(uname -m)}"
case "$system" in
  "Linux x86_64" | "Linux amd64") asset="planus-linux-amd64" ;;
  *) fail "no planus release for $system. Build from source: https://github.com/johnvilela/planus" ;;
esac

if [ -n "${PLANUS_VERSION:-}" ]; then
  url="$releases/download/$PLANUS_VERSION"
else
  url="$releases/latest/download"
fi

if command -v curl >/dev/null 2>&1; then
  download() { curl -fsSL "$1" -o "$2"; }
elif command -v wget >/dev/null 2>&1; then
  download() { wget -q "$1" -O "$2"; }
else
  fail "curl or wget is necessary"
fi

if command -v sha256sum >/dev/null 2>&1; then
  checksum() { sha256sum "$1" | cut -d ' ' -f 1; }
elif command -v shasum >/dev/null 2>&1; then
  checksum() { shasum -a 256 "$1" | cut -d ' ' -f 1; }
else
  fail "sha256sum or shasum is necessary"
fi

# Download to a temporary folder, so a bad download changes nothing.
temporary="$(mktemp -d)"
trap 'rm -rf "$temporary"' EXIT

echo "Downloading $asset from $url"
download "$url/$asset" "$temporary/$asset" || fail "cannot download $url/$asset"
download "$url/checksums.txt" "$temporary/checksums.txt" || fail "cannot download $url/checksums.txt"

expected="$(grep " $asset\$" "$temporary/checksums.txt" | cut -d ' ' -f 1)"
actual="$(checksum "$temporary/$asset")"
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  fail "the checksum of $asset is wrong: nothing was installed"
fi

chmod +x "$temporary/$asset"

# Keep a copy of a database that exists, then let the new version create
# the database or apply its migrations. The binary that is installed now
# stays until this works.
database="${PLANUS_DB:-$HOME/.planus/planus.db}"
backup=""
if [ -f "$database" ]; then
  backup="$database.backup-$(date +%Y%m%d-%H%M%S)"
  cp -p "$database" "$backup" || fail "cannot copy the database to $backup: nothing was installed"
fi
if ! "$temporary/$asset" init; then
  if [ -n "$backup" ]; then
    cp -p "$backup" "$database"
    fail "the new version could not update the database. The database is as it was (copy: $backup) and nothing was installed"
  fi
  fail "the new version could not create the database: nothing was installed"
fi

# Move the binary in one step: a planus that runs now keeps its old file.
mkdir -p "$directory"
mv "$temporary/$asset" "$directory/.planus.new"
mv "$directory/.planus.new" "$directory/planus"

echo "✓ $("$directory/planus" version) installed in $directory"

# The new version refreshes what an older one installed: the skills of
# the agents. The install is good also when this fails.
"$directory/planus" update --refresh ||
  echo "planus install: could not refresh the skills. Run 'planus update --refresh'." >&2
if [ -n "$backup" ]; then
  echo "Copy of the database: $backup"
  echo "Delete it when the new version works for you."
fi

case ":$PATH:" in
  *":$directory:"*) ;;
  *)
    echo
    echo "$directory is not in your PATH. Add this line to ~/.bashrc or ~/.zshrc:"
    echo
    echo "  export PATH=\"$directory:\$PATH\""
    echo
    echo "With fish, run this one time:"
    echo
    echo "  fish_add_path $directory"
    ;;
esac
