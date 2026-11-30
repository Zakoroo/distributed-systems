#!/usr/bin/env bash
# Source this script so the configuration is exported in the calling shell.
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    printf 'Run: source %q coordinator|worker\n' "$0" >&2
    exit 2
fi

case ${1:-} in
    coordinator)
        source "$(dirname -- "${BASH_SOURCE[0]}")/coordinator.env"
        ;;
    worker)
        source "$(dirname -- "${BASH_SOURCE[0]}")/worker.env"
        ;;
    *)
        printf 'Usage: source %q coordinator|worker\n' "${BASH_SOURCE[0]}" >&2
        return 2
        ;;
esac
