#!/bin/bash
set -euo pipefail
shopt -s nullglob
die() { printf '%s\n' "$*" >&2; exit 1; }
usage() { echo 'Usage: bash manage-macos.sh list [AE Plug-ins ...] | install|uninstall <AE Plug-ins> [...]' >&2; exit 2; }
[[ $# -gt 0 ]] || usage
action=$1
shift
case "$action" in
    list) if [[ $# -eq 0 ]]; then set -- /Applications/Adobe\ After\ Effects\ */Plug-ins; fi ;;
    install|uninstall) [[ $# -gt 0 ]] || usage ;;
    *) usage ;;
esac
src=$(cd "$(dirname "$0")" && pwd -P)
server=${AE_MCP_SERVER_DIR:-/Applications/Yueli/YueliAEMCP}
payload="$src/YueliAEMCP.plugin"
valid_plugin() {
    [[ -d "$1" && ! -L "$1" && ! -L "$1/Contents" && ! -L "$1/Contents/Info.plist" ]] &&
        [[ $(/usr/libexec/PlistBuddy -c 'Print :CFBundleIdentifier' "$1/Contents/Info.plist") == io.github.yueli-fx.ae-mcp ]]
}

if [[ "$action" == install ]]; then
    [[ "$server" == /* && ! -L "$server" ]] || die 'Select a real, absolute server directory.'
    valid_plugin "$payload" || die "Invalid plugin: $payload"
    codesign --verify --strict "$payload"
    codesign --verify --strict "$src/ae-mcp"
    for name in ae-mcp LICENSE THIRD_PARTY_NOTICES.txt; do
        dest="$server/$name"
        if [[ -e "$dest" || -L "$dest" ]]; then
            [[ -f "$dest" && ! -L "$dest" ]] && cmp -s "$src/$name" "$dest" ||
                die "Quit MCP clients and move the previous server file aside first: $dest"
        fi
    done
fi

for arg in "$@"; do
    [[ -d "$arg" && ! -L "$arg" ]] || die "Select an AE Plug-ins directory: $arg"
    plugins=$(cd "$arg" && pwd -P)
    host=$(dirname "$plugins")
    apps=("$host"/Adobe\ After\ Effects*.app)
    [[ ${plugins##*/} == Plug-ins && ${#apps[@]} -gt 0 ]] || die "No After Effects app beside $plugins"
    target="$plugins/YueliAEMCP.plugin"
    state=missing
    if [[ -e "$target" || -L "$target" ]]; then
        valid_plugin "$target" || die "Unrecognized bundle, left untouched: $target"
        state=update
        if diff -qr "$payload" "$target" >/dev/null; then state=current; fi
    fi
    if [[ "$action" == list ]]; then printf '%s  %s\n' "$state" "$plugins"; continue; fi
    if [[ "$action" == uninstall && "$state" == missing ]]; then printf 'Absent  %s\n' "$plugins"; continue; fi
    if [[ "$action" == install ]]; then
        mkdir -p "$server"
        for name in ae-mcp LICENSE THIRD_PARTY_NOTICES.txt; do
            if [[ ! -e "$server/$name" ]]; then cp -p "$src/$name" "$server/$name"; fi
        done
        if [[ "$state" == current ]]; then printf 'Current  %s\n' "$plugins"; continue; fi
    fi
    processes=$(ps -axww -o command=)
    for app in "${apps[@]}"; do
        if [[ "$processes" == *"$app/Contents/MacOS/"* ]]; then die "Save your project and quit $app first."; fi
    done
    # Stage and back up beside Plug-ins, outside AE's scan path.
    backups="$host/Yueli-AE-MCP-Backups"
    [[ ! -L "$backups" ]] || die "Unexpected directory link: $backups"
    mkdir -p "$backups"
    work=$(mktemp -d "$backups/manage.XXXXXXXX")
    if [[ "$action" == install ]]; then
        ditto "$payload" "$work/new.plugin"
        codesign --verify --strict "$work/new.plugin"
    fi
    if [[ "$state" != missing ]]; then
        mv "$target" "$work/YueliAEMCP.plugin"
        printf 'Backup  %s\n' "$work/YueliAEMCP.plugin"
    fi
    if [[ "$action" == install ]]; then
        if ! mv "$work/new.plugin" "$target"; then
            if [[ "$state" != missing && ! -e "$target" ]]; then mv "$work/YueliAEMCP.plugin" "$target"; fi
            die "Could not install $target. Check permissions and $work."
        fi
        if [[ "$state" == missing ]]; then rmdir "$work"; fi
        printf 'Installed  %s\n' "$target"
    else
        printf 'Uninstalled  %s\n' "$target"
    fi
done
