# Shared by setup-app.sh and setup-load.sh.

GO_VERSION=1.27.5
NODE_VERSION=22.23.5
COMPOSER_VERSION=2.11.4
RR_VERSION=3.4.0

case "$(uname -m)" in
  x86_64)
    ARCH=amd64 NODE_ARCH=x64
    GO_SHA=174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91
    NODE_SHA=cdeb8670a0c81f51b4dc4ac61919f9b1ad917b304bf8221eb939570663d240f8
    RR_SHA=87284c7819ecc089ad2b32441b592d36a4497ce54bb804845d4bb01f87ca4202 ;;
  aarch64)
    ARCH=arm64 NODE_ARCH=arm64
    GO_SHA=6646f0fca41f88090aef3ebbfc2b93a80b33c329f16f8a140302809eea0ebbdb
    NODE_SHA=2babb9eb5264860d540849f4b064a6fbdebcdc323657d9d382ce23d313fd5e09
    RR_SHA=7483cfa8d980f9b8aca1baa7b5ef8d3f9a9afc3976a06f9372cc321a95fe3564 ;;
  *) echo "unsupported processor: $(uname -m)" >&2; exit 1 ;;
esac
COMPOSER_SHA=564e8ef1c09f08d3e3244b652e61379ee5153a8ea014debce0490ac9f81ec8de

say()  { printf '\n\033[1m== %s\033[0m\n' "$*"; }
fail() { printf '\nERROR: %s\n' "$*" >&2; exit 1; }

# fetch URL SHA256 FILE: download, and keep the file only when the checksum is right.
fetch() {
  curl -fsSL --retry 3 -o "$3.part" "$1" || fail "could not download $1"
  echo "$2  $3.part" | sha256sum -c --quiet - || { rm -f "$3.part"; fail "wrong checksum: $1"; }
  mv "$3.part" "$3"
}

# ask NAME "question" [default] [secret]: keeps a value that is already set (environment or the saved answers).
ask() {
  local name=$1 question=$2 default=${3:-} answer=
  [ -n "${!name:-}" ] && return
  [ -t 0 ] || fail "$name is not set"
  if [ "${4:-}" = secret ]; then read -rsp "$question: " answer; echo
  else read -rp "$question${default:+ [$default]}: " answer; fi
  answer=${answer:-$default}
  [ -n "$answer" ] || fail "$name cannot be empty"
  printf -v "$name" '%s' "$answer"
}

install_go() {
  [ "$(/opt/go/bin/go env GOVERSION 2>/dev/null)" = "go$GO_VERSION" ] && return
  fetch "https://go.dev/dl/go$GO_VERSION.linux-$ARCH.tar.gz" "$GO_SHA" /tmp/go.tar.gz
  rm -rf /opt/go && tar -xzf /tmp/go.tar.gz -C /opt && rm /tmp/go.tar.gz
}

check_system() {
  [ "$(id -u)" = 0 ] || fail "run this with sudo"
  . /etc/os-release
  [ "$ID $VERSION_ID" = "ubuntu 24.04" ] || fail "this needs Ubuntu 24.04, not $PRETTY_NAME"
}
