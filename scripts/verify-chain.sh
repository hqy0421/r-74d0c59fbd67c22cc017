#!/usr/bin/env bash
# End-to-end check for the two-hop camera chain and time-sync dispute feature.
# Builds the server, imports examples/chain-flash.json, and asserts the mapped
# chain times, the dispute annotation, both original marker groups, the CSV
# exports, the workshop sheet revision guard, chain updates and persistence.
set -euo pipefail
cd "$(dirname "$0")/.."

scratch=$(mktemp -d)
pid=
cleanup() {
    if [[ -n $pid ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
    fi
    rm -r -- "$scratch"
}
trap cleanup EXIT

go build -o "$scratch/relayclock" ./cmd/relayclock

port=${RELAYCLOCK_CHAIN_PORT:-18143}
base="http://127.0.0.1:$port"
trial="$base/trials/chain-flash"

open_service() {
    "$scratch/relayclock" -listen "127.0.0.1:$port" -data "$scratch/data" >"$scratch/server.log" 2>&1 &
    pid=$!
    for ((i=0; i<60; i++)); do
        if kill -0 "$pid" 2>/dev/null && curl -fsS "$base/" >"$scratch/help.json" 2>/dev/null; then
            return
        fi
        sleep 0.1
    done
    cat "$scratch/server.log" >&2
    return 1
}
submit() {
    local method=$1 url=$2 file=$3 expected=$4 actual
    actual=$(curl -sS -o "$scratch/response.json" -w '%{http_code}' \
        -X "$method" -H 'Content-Type: application/json' --data-binary "@$file" "$url")
    if [[ $actual != "$expected" ]]; then
        cat "$scratch/response.json" >&2
        echo "$method $url returned $actual, expected $expected" >&2
        return 1
    fi
    printf '%s %s %s\n' "$method" "$url" "$actual"
}
assert_grep() {
    local pattern=$1 file=$2
    if ! grep -Fq -- "$pattern" "$file"; then
        echo "missing expected line in $file: $pattern" >&2
        echo "--- $file ---" >&2
        cat "$file" >&2
        return 1
    fi
    echo "grep ok: $pattern"
}
http_code() {
    curl -sS -o /dev/null -w '%{http_code}' "$@"
}

open_service
submit POST "$base/trials" examples/chain-flash.json 201

# Help catalog advertises the new resources.
assert_grep 'GET /trials/{id}/chains' "$scratch/help.json"
assert_grep 'GET /trials/{id}/disputes.csv' "$scratch/help.json"

# Replay JSON carries the chain interval, the direct interval and the dispute.
curl -fsS "$trial/replay" >"$scratch/replay.json"
assert_grep '"time_sync_dispute"' "$scratch/replay.json"
assert_grep '对时争议' "$scratch/replay.json"
assert_grep '"lo_ms":14180,"hi_ms":14220' "$scratch/replay.json"
assert_grep '"lo_ms":21190,"hi_ms":21210' "$scratch/replay.json"
assert_grep '"lo_ms":30180,"hi_ms":30220' "$scratch/replay.json"

# The canonical splits CSV keeps its 12-column contract and the exact numbers.
curl -fsS "$trial/splits.csv" >"$scratch/splits.csv"
assert_grep 'chain-flash,1,L1,1,swim,bounded,14000,14000,observed,horn,observed,l1-touch1' "$scratch/splits.csv"
assert_grep 'chain-flash,1,L1,1,exchange,bounded,180,220,observed,l1-touch1,observed,l1-far-leave' "$scratch/splits.csv"
assert_grep 'chain-flash,1,L1,2,swim,bounded,43780,43820,observed,l1-far-leave,observed,l1-touch2' "$scratch/splits.csv"
assert_grep 'chain-flash,1,L2,1,swim,bounded,30000,30000,observed,horn,observed,l2-touch1' "$scratch/splits.csv"
assert_grep 'chain-flash,1,L2,1,exchange,bounded,180,220,observed,l2-touch1,observed,l2-near-leave' "$scratch/splits.csv"
assert_grep 'chain-flash,1,L2,2,swim,bounded,30780,30820,observed,l2-near-leave,observed,l2-touch2' "$scratch/splits.csv"

# Chain catalog (canonical and alias) exposes both original marker groups.
curl -fsS "$trial/chains" >"$scratch/chains.json"
curl -fsS "$trial/links" >"$scratch/links.json"
for needle in chain-near overlap-1 overlap-2 overlap_flash_pair far_to_near \
               near-flash near-span near_reference_calibration near_to_reference \
               far-direct-a far-direct-b; do
    assert_grep "$needle" "$scratch/chains.json"
    assert_grep "$needle" "$scratch/links.json"
done

# Dispute JSON catalog.
curl -fsS "$trial/disputes" >"$scratch/disputes.json"
assert_grep 'l1-far-leave' "$scratch/disputes.json"
assert_grep 'time_sync_dispute' "$scratch/disputes.json"

# Disputes CSV: one row with both intervals and all three marker ID groups.
curl -fsS "$trial/disputes.csv" >"$scratch/disputes.csv"
assert_grep 'chain_lower_ms,chain_upper_ms,direct_lower_ms,direct_upper_ms' "$scratch/disputes.csv"
assert_grep 'chain-flash,1,L1,1,leave,time_sync_dispute,对时争议,l1-far-leave,chain-near,far,near,14180,14220,21190,21210,overlap-1 overlap-2,near-flash near-span,far-direct-a far-direct-b,the via-near conversion and the far camera direct marks yield disjoint reference intervals' "$scratch/disputes.csv"

# Chains CSV: every original marker of both conversion segments plus direct marks.
curl -fsS "$trial/chains.csv" >"$scratch/chains.csv"
assert_grep 'marker_group,mark_id,raw,paired_raw,reference_lower_ms,reference_upper_ms' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,overlap_flash_pair,overlap-1,500,200,,' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,overlap_flash_pair,overlap-2,2500,1200,,' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,near_reference_calibration,near-flash,0,,0,0' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,near_reference_calibration,near-span,4000,,80000,80000' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,far_direct_calibration,far-direct-a,300,,9000,9000' "$scratch/chains.csv"
assert_grep 'chain-flash,1,chain-near,far,near,far_direct_calibration,far-direct-b,2700,,33000,33000' "$scratch/chains.csv"

# Workshop CSV sheets honor the optimistic revision guard.
[[ $(http_code "$base/trials/chain-flash/workshop/chains.csv?revision=1") == 200 ]]
[[ $(http_code "$base/trials/chain-flash/workshop/disputes.csv?revision=1") == 200 ]]
[[ $(http_code "$base/trials/chain-flash/workshop/chains.csv?revision=99") == 409 ]]
curl -fsS "$base/trials/chain-flash/workshop/disputes.csv?revision=1" >"$scratch/workshop-disputes.csv"
assert_grep '对时争议' "$scratch/workshop-disputes.csv"

# Updating chains at revision 1 succeeds and bumps the revision; stale and
# null-array payloads are rejected.
cat >"$scratch/chains-put.json" <<'JSON'
{
  "revision": 1,
  "chains": [
    {
      "id": "chain-near",
      "far_source": "far",
      "near_source": "near",
      "marks": [
        {"id": "overlap-1", "far_raw": 500, "near_raw": 200},
        {"id": "overlap-2", "far_raw": 2500, "near_raw": 1200}
      ]
    }
  ]
}
JSON
submit PUT "$trial/chains" "$scratch/chains-put.json" 200
submit PUT "$trial/chains" "$scratch/chains-put.json" 409
printf '{"revision":2,"chains":null}' >"$scratch/chains-null.json"
submit PUT "$trial/chains" "$scratch/chains-null.json" 400

# Restart the service against the same data directory: chains persist.
kill "$pid"
wait "$pid" || true
pid=
open_service
curl -fsS "$trial/chains" >"$scratch/chains-reopen.json"
assert_grep 'chain-near' "$scratch/chains-reopen.json"
assert_grep 'overlap-2' "$scratch/chains-reopen.json"
curl -fsS "$trial/disputes.csv" >"$scratch/disputes-reopen.csv"
assert_grep '对时争议' "$scratch/disputes-reopen.csv"

echo "RelayClock chain verify PASS: two-hop coverage gate, dispute annotation, marker traceability, clean L2 replay, CSV exports, revision guard and persistence."
