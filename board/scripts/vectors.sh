#!/bin/bash
# Fetches the official ML-KEM test vectors into a folder and checks that they are the ones we know.
set -euo pipefail
mkdir -p "$1" && cd "$1"
from=https://raw.githubusercontent.com/usnistgov/ACVP-Server/v1.1.0.40/gen-val/json-files
for t in ML-KEM-keyGen-FIPS203 ML-KEM-encapDecap-FIPS203; do
  for f in prompt expectedResults; do curl -fsSL --retry 3 -o "$t-$f.json" "$from/$t/$f.json"; done
done
sha256sum -c - <<'S'
a19eb5654b402b6eeac93b7f9311b688cd156b7443d8e4752d4a2d23d864907d  ML-KEM-encapDecap-FIPS203-expectedResults.json
1f2424abc10894b7d5cadc1c5d18e591730b2f6464ab0abcceb8d69cf6c45df6  ML-KEM-encapDecap-FIPS203-prompt.json
a0022a17a73065bc90a97a6ab35925e0f21aa7d96c35d5b18cabbfeb53883367  ML-KEM-keyGen-FIPS203-expectedResults.json
6595dc36f6afa1af45b1582a193955867f08521a479c050ecd96844f120a113d  ML-KEM-keyGen-FIPS203-prompt.json
S
