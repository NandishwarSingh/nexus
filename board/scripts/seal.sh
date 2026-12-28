#!/bin/bash
# Gives a board its own key: seal.sh top.dcp PORT [--try]
#
# With --try the key goes only into the chip's memory, the flash isn't touched, and the key is
# gone when the board loses power. That checks the whole way without changing anything.
#
# The seed is made here, in memory, goes into the design and from there into the board's flash,
# and is wiped. Afterwards the board has the only copy. What was in the flash before is saved
# next to top.dcp first, so it can be put back:
#   openFPGALoader -c numato --pid 0x100e -f --file-type raw BACKUP
set -euo pipefail
dcp=$(realpath "$1") port=$2 try=${3:-}
here=$(cd "$(dirname "$0")" && pwd)
nexus=${NEXUS:-/opt/nexus/nexus}
load="sudo openFPGALoader -c numato --pid 0x100e"
[ "$(id -u)" != 0 ] || { echo "run it as yourself: Vivado looks for its licence in your home folder"; exit 1; }
command -v vivado >/dev/null || { echo "vivado isn't on the path"; exit 1; }

umask 077
work=$(mktemp -d /dev/shm/nexus-seal.XXXXXX)
wipe() { find "$work" -type f -exec shred -u {} + 2>/dev/null || true; rm -rf "$work"; }
trap wipe EXIT
export TMPDIR=$work
cd "$work"

backup=
if [ "$try" != --try ]; then
  backup=$(dirname "$dcp")/flash-before-$(date +%Y%m%d-%H%M%S).bin
  echo "saving what's in the flash to $backup"
  $load --dump-flash --file-size 16777216 "$backup" >/dev/null
  [ "$(sudo stat -c %s "$backup")" = 16777216 ] || { echo "the backup isn't complete, nothing was changed"; exit 1; }
fi

head -c 64 /dev/urandom > seed
python3 -I - <<'P'
import zlib
b = open("seed", "rb").read()
open("lines", "w").write(b[:32][::-1].hex() + "\n" + b[32:][::-1].hex() + "\n" + "%064x" % zlib.crc32(b) + "\n")
P
want=$("$nexus" board name seed)
echo "putting a new key into the design"
vivado -mode batch -nojournal -log seal.log -source "$here/seal.tcl" -tclargs "$dcp" lines sealed.bit >seal.out 2>&1 || { grep -h ^ERROR seal.out; exit 1; }
echo "writing it to the board"
if [ "$try" = --try ]; then $load sealed.bit >/dev/null; else $load -f sealed.bit >/dev/null; fi
for _ in 1 2 3 4 5 6 7 8 9 10; do
  sleep 1
  got=$("$nexus" board hello "$port" 2>/dev/null || true)
  [ "$got" = "$want" ] && { echo "the board has its key: $got${try:+ (until it loses power)}"; exit 0; }
done
echo "the board doesn't answer with the new key (it says: ${got:-nothing})${backup:+. What was in the flash is in $backup}"
exit 1
