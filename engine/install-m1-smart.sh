#!/bin/sh
# Install Splash for M1/M2 Macs with interactive version selection.
# On an M3 or newer Mac, use official Splash instead
# (https://github.com/incoai/splash) — SplashManager installs it
# automatically on those chips.
#
# Usage:
#   ./install-m1-smart.sh
#
# Interactive installer that:
#   - Checks for latest version on GitHub (5s timeout)
#   - Scans local directory for available archives
#   - Shows combined list for user to choose
#
# Environment variables:
#   SPLASH_M1_HOME     install directory (default: ~/Library/Application Support/Splash-M1)
#   SPLASH_BIN_DIR     where to put `splash-m1` (default: Homebrew bin or ~/.local/bin)
set -eu

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
APP=${SPLASH_M1_HOME:-"$HOME/Library/Application Support/Splash-M1"}
GITHUB_API="https://api.github.com/repos/paperniuk/splash/releases/latest"

fail() { echo "splash-m1 install: $*" >&2; exit 1; }

[ "$(uname -s)" = Darwin ] && [ "$(uname -m)" = arm64 ] || fail "needs an Apple Silicon Mac."
os=$(sw_vers -productVersion)
major=${os%%.*}
minor=${os#"$major"}
minor=${minor#.}
minor=${minor%%.*}
[ -n "$minor" ] || minor=0
[ "$major" -gt 26 ] 2>/dev/null || { [ "$major" -eq 26 ] && [ "$minor" -ge 4 ]; } \
    || fail "needs macOS 26.4 or newer; this Mac runs $os."

get_local_version() {
    if [ -L "$APP/current" ] && [ -d "$APP/current" ]; then
        basename "$(readlink "$APP/current")"
    fi
}

get_latest_version() {
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --connect-timeout 5 --max-time 5 "$GITHUB_API" 2>/dev/null | grep '"tag_name"' | sed -E 's/.*"tag_name": *"([^"]+)".*/\1/' || echo ""
    else
        echo ""
    fi
}

finish_install() {
    version=$1
    bin=""
    if [ -n "${SPLASH_BIN_DIR:-}" ]; then
        bin=$SPLASH_BIN_DIR
    elif [ -d /opt/homebrew/bin ] && [ -w /opt/homebrew/bin ]; then
        bin=/opt/homebrew/bin
    else
        bin="$HOME/.local/bin"
    fi
    mkdir -p "$bin"
    cat > "$bin/splash-m1" <<EOF
#!/bin/sh
export PYTHONDONTWRITEBYTECODE=1
exec "$APP/current/python/bin/python3" -u "$APP/current/install/launcher.py" "\$@"
EOF
    chmod 0755 "$bin/splash-m1"
    "$bin/splash-m1" --version
    echo
    echo "Installed. Start a model (the first run downloads it into the Hugging Face cache):"
    echo "  splash-m1 serve --model mlx-community/Qwen3.8-27B-4bit            # dense 27B, ~15 GB"
    echo "  splash-m1 serve --model mlx-community/Qwen3.6-35B-A3B-4bit        # MoE 35B, ~20 GB"
    echo "  splash-m1 serve --model unsloth/Qwen3.8-27B-GGUF:UD-Q4_K_M        # GGUF, ~17 GB"
    echo "  splash-m1 serve --model prism-ml/Ternary-Bonsai-2-27B-gguf:PQ2_0  # ~7 GB"
    echo "  splash-m1 serve --model ISTA-DASLab/Qwen3.8-Flash-Next-GSQ-RCO-GGUF:Q2_0  # Flash-Next, ~66 GB, 64 GB Mac"
    case ":$PATH:" in
        *":$bin:"*) ;;
        *) echo; echo "Note: $bin is not on your PATH. Add it, or run $bin/splash-m1 directly." ;;
    esac
}

install_from_archive() {
    archive=$1
    version=$2
    echo "Installing version $version from: $archive"
    mkdir -p "$APP"
    rm -rf "$APP/$version.partial"
    mkdir "$APP/$version.partial"
    tar -xzf "$archive" -C "$APP/$version.partial" --strip-components 1
    xattr -dr com.apple.quarantine "$APP/$version.partial" 2>/dev/null || true
    rm -rf "$APP/$version"
    mv "$APP/$version.partial" "$APP/$version"
    ln -sfn "$version" "$APP/current"
    finish_install "$version"
}

download_and_install() {
    version=$1
    name="splash-$version-arm64-macos26"
    url="https://github.com/paperniuk/splash/releases/download/$version/$name.tar.gz"
    echo "Downloading version $version ..."
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT INT TERM
    curl -fL --progress-bar "$url" -o "$tmp/$name.tar.gz" || fail "download failed: $url"
    curl -fsSL "$url.sha256" -o "$tmp/sha256" || fail "checksum download failed"
    want=$(tr -d '[:space:]' < "$tmp/sha256")
    got=$(shasum -a 256 "$tmp/$name.tar.gz" | awk '{print $1}')
    [ "$want" = "$got" ] || fail "checksum mismatch (expected $want, got $got)"
    mkdir -p "$APP"
    rm -rf "$APP/$version.partial"
    mkdir "$APP/$version.partial"
    tar -xzf "$tmp/$name.tar.gz" -C "$APP/$version.partial" --strip-components 1
    xattr -dr com.apple.quarantine "$APP/$version.partial" 2>/dev/null || true
    rm -rf "$APP/$version"
    mv "$APP/$version.partial" "$APP/$version"
    ln -sfn "$version" "$APP/current"
    finish_install "$version"
}

echo "Checking for latest version on GitHub (timeout 5s)..."
latest_version=$(get_latest_version)
if [ -n "$latest_version" ]; then
    echo "✓ Latest version: $latest_version"
else
    echo "✗ Could not check latest version (offline or timeout)"
fi
echo

echo "Scanning for local archives..."
option_num=1
web_option=""

tmpfile=$(mktemp)
trap 'rm -f "$tmpfile"' EXIT

if [ -n "$latest_version" ]; then
    echo "  [1] Download from web: $latest_version (latest)"
    web_option=1
    option_num=2
fi

for archive in "$SCRIPT_DIR"/splash-*.tar.gz; do
    [ -f "$archive" ] || continue
    filename=$(basename "$archive")
    version=$(echo "$filename" | sed -E 's/splash-(.+)-arm64-macos26\.tar\.gz/\1/')
    size=$(du -h "$archive" | cut -f1)
    echo "$option_num|$archive|$version" >> "$tmpfile"
    current_marker=""
    current_version=$(get_local_version)
    if [ "$version" = "$current_version" ]; then
        current_marker=" [currently installed]"
    fi
    echo "  [$option_num] Local: $version ($size)$current_marker"
    option_num=$((option_num + 1))
done

echo "  [$option_num] Exit"
exit_option=$option_num
echo

printf "Select version to install: "
read -r choice

if [ "$choice" = "$exit_option" ]; then
    exit 0
fi

if [ -n "$web_option" ] && [ "$choice" = "$web_option" ]; then
    download_and_install "$latest_version"
    exit 0
fi

found=0
while IFS='|' read -r num archive version; do
    if [ "$choice" = "$num" ]; then
        install_from_archive "$archive" "$version"
        found=1
        break
    fi
done < "$tmpfile"

[ "$found" = "1" ] || fail "Invalid option selected"
