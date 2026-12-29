# orch-provider-v1
set -euo pipefail
export LC_ALL=C
case "$1" in
    delegate.uppercase) tr 'a-z' 'A-Z' <input ;;
    direct.sha256)
        result=$(sha256sum <input)
        printf 'sha256:%s' "${result%% *}"
        ;;
    *) exit 2 ;;
esac
