#!/usr/bin/env bash
# test-get-payments.sh
set -euo pipefail

usage() {
  printf 'Usage: bash %s [LIMIT [OFFSET]]\n' "${0##*/}"
}

if [[ $# -eq 1 && ( $1 == --help || $1 == -h ) ]]; then
  usage
  exit 0
fi

limit=${1-10}
offset=${2-0}
if [[ $# -gt 2 || ! $limit =~ ^([1-9][0-9]?|100)$ || ! $offset =~ ^[0-9]+$ ]]; then
  usage >&2
  exit 2
fi

curl -q --silent --show-error --fail --connect-timeout 5 --max-time 60 \
  "http://127.0.0.1:17041/v1/receipts?limit=$limit&offset=$offset" |
  jq -e .
