#!/usr/bin/env bash
# Builds the dnf/yum repository site for one release.
#
# Usage: build-rpm-repo.sh <dir with .rpm files> <package base URL> <output dir>
# Needs createrepo_c and gpg, and RPM_SIGNING_KEY_FILE pointing at the signing key.
#
# Only the index is published. Packages are downloaded from the release itself, so
# a cached older index keeps working and no binaries are committed to gh-pages.
set -euo pipefail

rpms=$1 base_url=$2 out=$3
here=$(cd "$(dirname "$0")" && pwd)

mkdir -p "$out"
rm -rf "$out/rpm"
mkdir "$out/rpm"
cp "$rpms"/*.rpm "$out/rpm/"
# gzip rather than zstd, which yum on older systems cannot read
createrepo_c --general-compress-type gz --baseurl "$base_url" "$out/rpm"
rm "$out"/rpm/*.rpm

cp "$here/pgterm.repo" "$out/"
touch "$out/.nojekyll"

GNUPGHOME=$(mktemp -d)
export GNUPGHOME
trap 'gpgconf --kill all; rm -rf "$GNUPGHOME"' EXIT
gpg --batch --quiet --import "$RPM_SIGNING_KEY_FILE"
gpg --batch --yes --armor --output "$out/RPM-GPG-KEY-pgterm" --export
