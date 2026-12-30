#!/usr/bin/env bash
# Compares the TLA+ that go2tla generates for an example with a spec
# of the same code written by hand. For each workload it:
#
#   1. runs a Go test with a stand-in for everystate that keeps the generated
#      modules and config, which are what Verify checks;
#   2. checks the generated spec against Hand!Spec through a refinement
#      mapping, with a control that must fail it;
#   3. prints both specs' reachable states projected onto the variables they
#      share, and lists every state in one set but not the other;
#   4. checks that one generated state maps onto each hand state, and one
#      more onto the hand's initial state: Setup's end;
#   5. times both specs as Verify runs the checker, and the checker's startup.
#
# Usage: experiments/equivalence/run.sh [OUTDIR]
# RUNS sets how many timed runs each median is taken from (default 11).
set -euo pipefail

root=$(git -C "$(dirname "$0")" rev-parse --show-toplevel)
here=$root/experiments/equivalence
es=$(cd "$root" && mise which everystate)
out=${1:-$(mktemp -d "${TMPDIR:-/tmp}/equivalence-XXXXXX")}
runs=${RUNS:-11}
mkdir -p "$out"
# The checker's stand-in runs in the test's package directory, so the
# capture directory must not be relative.
out=$(cd "$out" && pwd)
results=$out/results.md

fail() { echo "run.sh: $*" >&2; exit 1; }

# json FIELD: reads a field of everystate's one-line JSON verdict on stdin.
# Extended regular expressions keep the alternation portable to BSD sed.
json() { sed 's/,"trace":.*//' | sed -nE 's/.*"'"$1"'":("[^"]*"|[0-9]+).*/\1/p' | tr -d '"'; }

# check DIR CFG MODULE: runs everystate as Verify does and prints its verdict.
# The exit status says the same as the verdict, so a violation is not an error.
check() { (cd "$1" && { "$es" -json -config "$2" "$3" || true; } | tail -n 1); }

# median_ms DIR CFG MODULE [FLAGS...]: the median wall time of $runs runs of
# everystate -json FLAGS, in ms.
# now_ns prints the time in nanoseconds. date +%N is GNU-only, so use perl,
# which macOS and Linux both ship.
now_ns() { perl -MTime::HiRes=time -e 'printf "%d\n", time() * 1e9'; }

# edit runs a sed script in place. GNU and BSD sed disagree on -i, so write
# a copy and move it back.
edit() { sed "$1" "$2" > "$2.edit" && mv "$2.edit" "$2"; }

median_ms() {
  local dir=$1 cfg=$2 module=$3 i start end
  shift 3
  for ((i = 0; i < runs; i++)); do
    start=$(now_ns)
    (cd "$dir" && "$es" -json "$@" -config "$cfg" "$module" > /dev/null)
    end=$(now_ns)
    echo $(((end - start) / 1000))
  done | sort -n | awk '{a[NR] = $1} END {printf "%.1f", a[int((NR + 1) / 2)] / 1000}'
}

# printed DIR CFG MODULE: the lines the spec's PrintT printed, sorted. An
# invariant is evaluated once in each distinct state, so a line repeats when
# two states print the same value.
printed() {
  local text
  text=$(cd "$1" && "$es" -config "$2" "$3") || fail "$1/$3: $(tail -n 3 <<< "$text")"
  grep '^<<' <<< "$text" | sort
}

# Copies of Go packages, for workloads whose test is not in the repository.
# A directory whose name starts with _ is outside ./..., so no other go
# command builds it while it exists.
scratch=$(mktemp -d "$root/_equivalence-XXXXXX")
trap 'rm -rf "$scratch"' EXIT

# workload NAME FILES PKG TEST HAND REFINES ORDER CONTROL [SCALE]
#   NAME     the directory of its results under OUTDIR
#   FILES    the directory under experiments/equivalence with the hand spec,
#            the mapping and sites.txt
#   PKG      the Go package, relative to the repository
#   TEST     the test whose model is compared
#   HAND     the hand-written module; REFINES the mapping module
#   ORDER    the actors in the order Proj prints them
#   CONTROL  a sed script that breaks the hand spec; refinement must then fail
#   SCALE    a sed script that sizes the hand spec like the test, if needed
workload() {
  local name=$1 files=$2 pkg=$3 test=$4 hand=$5 refines=$6 order=$7 control=$8 scale=${9:-}
  local dir=$out/$name gen=$out/$name/gen
  rm -rf "$dir" && mkdir -p "$gen"

  # 1. The generated model, as Verify checks it.
  (cd "$root" && CAPTURE_DIR=$gen REAL_EVERYSTATE=$es \
    EVERYSTATE_BIN=$here/capture-everystate.sh CI=true \
    go test -count=1 -run "^${test}\$" "./$pkg" > "$dir/go-test.log") ||
    fail "$name: go test failed; see $dir/go-test.log"
  [[ -f $gen/GoFlow.tla ]] || fail "$name: the test did not run the checker"
  cp "$here/$files"/*.tla "$here/$files"/*.cfg "$gen/"
  if [[ -n $scale ]]; then
    edit "$scale" "$gen/$hand.tla"
    cmp -s "$here/$files/$hand.tla" "$gen/$hand.tla" && fail "$name: the scale's sed changed nothing"
  fi

  # The Sites module: the generated pc of each mutex call, found by the step
  # comment GoFlow writes above its action.
  local sites=${refines%Refines}Sites
  {
    echo "---- MODULE $sites ----"
    grep -v '^#' "$here/$files/sites.txt" | while read -r site pos text; do
      local pcs
      pcs=$(awk -v want="  $pos  $text" '
        found { if (match($0, /At[0-9]+ ==/)) print substr($0, RSTART + 2, RLENGTH - 5); found = 0 }
        index($0, "\\* ") == 1 && substr($0, length($0) - length(want) + 1) == want { found = 1 }
      ' "$gen/GoFlow.tla" | sort -u)
      [[ $(wc -w <<< "$pcs") -eq 1 ]] || fail "$name: want one pc for $pos $text in GoFlow.tla, got '$pcs'"
      echo "$site == $pcs"
    done
    echo "===="
  } > "$gen/$sites.tla"

  printf 'INIT GoInit\nNEXT GoNext\nPROPERTY HandSpec\n' > "$gen/Refines.cfg"
  printf -- '---- MODULE GenDump ----\nEXTENDS %s, TLC\nProjPrinted == PrintT(Hand!Proj(%s))\n====\n' \
    "$refines" "$order" > "$gen/GenDump.tla"
  printf 'INIT GoInit\nNEXT GoNext\nINVARIANT ProjPrinted\n' > "$gen/GenDump.cfg"
  printf 'INIT GoInit\nNEXT GoNext\nINVARIANT MappedPrinted\n' > "$gen/GenMapped.cfg"
  printf -- '---- MODULE HandDump ----\nEXTENDS %s, TLC\nProjPrinted == PrintT(Proj(%s))\n====\n' \
    "$hand" "$order" > "$gen/HandDump.tla"
  printf 'INIT Init\nNEXT Next\nINVARIANT ProjPrinted\n' > "$gen/HandDump.cfg"

  # Both specs must pass their own rules.
  local gv hv
  gv=$(check "$gen" GoFlow.cfg GoFlow.tla)
  hv=$(check "$gen" "$hand.cfg" "$hand.tla")
  [[ $(json status <<< "$gv") == ok ]] || fail "$name: generated spec: $(json status <<< "$gv") $(json name <<< "$gv") $(json message <<< "$gv")"
  [[ $(json status <<< "$hv") == ok ]] || fail "$name: hand spec: $(json status <<< "$hv") $(json name <<< "$hv") $(json message <<< "$hv")"

  # 2. Refinement, and its control.
  local rv cv
  rv=$(check "$gen" Refines.cfg "$refines.tla")
  [[ $(json status <<< "$rv") == ok ]] || fail "$name: generated does not refine $hand: $(json status <<< "$rv") $(json name <<< "$rv") $(json message <<< "$rv")"
  mkdir -p "$dir/control" && cp "$gen"/*.tla "$gen"/*.cfg "$dir/control/"
  edit "$control" "$dir/control/$hand.tla"
  cmp -s "$gen/$hand.tla" "$dir/control/$hand.tla" && fail "$name: the control's sed changed nothing"
  cv=$(check "$dir/control" Refines.cfg "$refines.tla")
  [[ $(json status <<< "$cv") == action-property && $(json name <<< "$cv") == 'Hand!Spec' ]] ||
    fail "$name: want the control to break Hand!Spec, got: $(json status <<< "$cv") $(json name <<< "$cv") $(json message <<< "$cv")"

  # 3. Reachable states on the projection.
  printed "$gen" GenDump.cfg GenDump.tla | uniq > "$dir/generated.proj"
  printed "$gen" HandDump.cfg HandDump.tla | uniq > "$dir/hand.proj"
  [[ -s $dir/generated.proj && -s $dir/hand.proj ]] || fail "$name: a projection printed no states"
  comm -23 "$dir/generated.proj" "$dir/hand.proj" > "$dir/only-generated.proj"
  comm -13 "$dir/generated.proj" "$dir/hand.proj" > "$dir/only-hand.proj"

  # 4. Each generated state mapped onto all of the hand spec's variables,
  # with whether it is the state Setup ends in. Each hand state should have
  # one generated state, and the hand's initial state one more: Setup's end,
  # before GoStarts runs every caller to its first mutex call.
  printed "$gen" GenMapped.cfg "$refines.tla" > "$dir/mapped.txt"
  local mapped off setup
  mapped=$(sed -E 's/, (TRUE|FALSE)>>$//' "$dir/mapped.txt" | sort -u | wc -l)
  off=$(sort "$dir/mapped.txt" | uniq -d | wc -l)
  setup=$(grep -c ', TRUE>>$' "$dir/mapped.txt" || true)

  # 5. Time.
  local gms hms gstart hstart
  gms=$(median_ms "$gen" GoFlow.cfg GoFlow.tla)
  hms=$(median_ms "$gen" "$hand.cfg" "$hand.tla")
  gstart=$(median_ms "$gen" GoFlow.cfg GoFlow.tla -simulate num=1 -depth 1)
  hstart=$(median_ms "$gen" "$hand.cfg" "$hand.tla" -simulate num=1 -depth 1)

  {
    echo "## $name ($test)"
    echo
    echo "- Refinement, generated => $hand!Spec: $(json status <<< "$rv") ($(json distinct <<< "$rv") generated states)."
    echo "- Control, $hand with \`$control\`: $(json status <<< "$cv") $(json name <<< "$cv")."
    echo "- Projected states: generated $(wc -l < "$dir/generated.proj"), hand $(wc -l < "$dir/hand.proj"), only generated $(wc -l < "$dir/only-generated.proj"), only hand $(wc -l < "$dir/only-hand.proj")."
    sed 's/^/  - only generated: /' "$dir/only-generated.proj"
    sed 's/^/  - only hand: /' "$dir/only-hand.proj"
    echo "- Generated states mapped onto all of $hand's variables: $(wc -l < "$dir/mapped.txt") generated states, $mapped distinct hand states; generated states that map onto one hand state with another: $off; states before GoStarts: $setup."
    echo
    echo "| spec | distinct states | generated states | depth | wall time (ms) | startup (ms) | states/s after startup |"
    echo "|---|---:|---:|---:|---:|---:|---:|"
    for row in "generated|$gv|$gms|$gstart" "hand|$hv|$hms|$hstart"; do
      IFS='|' read -r who v ms start <<< "$row"
      echo "| $who | $(json distinct <<< "$v") | $(json generated <<< "$v") | $(json depth <<< "$v") | $ms | $start | $(awk -v d="$(json distinct <<< "$v")" -v t="$ms" -v s="$start" 'BEGIN { if (t - s < 1) print "within startup"; else printf "%.0f", d / ((t - s) / 1000) }') |"
    done
    echo
  } >> "$results"

  # The results are written first, so a failure below can be read in them.
  [[ ! -s $dir/only-generated.proj && ! -s $dir/only-hand.proj ]] ||
    fail "$name: the projected states differ; see $results"
  [[ $mapped -eq $(json distinct <<< "$hv") ]] ||
    fail "$name: the generated states map onto $mapped hand states, of $(json distinct <<< "$hv")"
  [[ $off -eq 0 ]] || fail "$name: $off generated states map onto one hand state with another"
  [[ $setup -eq 1 ]] || fail "$name: want one state before GoStarts, got $setup"
  [[ $(wc -l < "$dir/mapped.txt") -eq $(($(json distinct <<< "$hv") + 1)) ]] ||
    fail "$name: want one generated state more than the hand spec's $(json distinct <<< "$hv"), got $(wc -l < "$dir/mapped.txt")"
}

{
  echo "everystate: $("$es" -help | head -n 1)"
  echo
  echo "Times are medians of $runs runs. Startup is a run of the same spec with \`-simulate num=1 -depth 1\`: parsing, the initial states and one step."
  echo
} > "$results"

workload leaderelection leaderelection examples/leaderelection TestNoSplitBrain \
  LeaderHand LeaderRefines '<<"a", "b", "c">>' 's/IF term = seen\[c\]\.term/IF TRUE/'

workload transactions transactions examples/transactions TestTransfersLoseNoUpdate \
  BankHand BankRefines '<<"toA", "toB">>' 's/!\[To\[t\]\] = @ + Amount\[t\]/![To[t]] = @/'

# The same election with five candidates, from a copy of the package with one
# more test, so the times are not mostly the checker's startup.
cp "$root"/examples/leaderelection/*.go "$scratch/"
cat > "$scratch/five_test.go" <<'EOF'
package leaderelection

import (
	"testing"

	"go.kenn.io/go2tla"
)

func TestFiveCandidates(t *testing.T) {
	modelcheck.Scenario[*election]{
		Setup: newElection,
		Actors: map[string]func(*election){
			"a": func(e *election) { newCandidate("a", e).campaign() },
			"b": func(e *election) { newCandidate("b", e).campaign() },
			"c": func(e *election) { newCandidate("c", e).campaign() },
			"d": func(e *election) { newCandidate("d", e).campaign() },
			"e": func(e *election) { newCandidate("e", e).campaign() },
		},
		Rules: rules,
	}.Verify(t, "")
}
EOF
workload leaderelection-5 leaderelection "$(basename "$scratch")" TestFiveCandidates \
  LeaderHand LeaderRefines '<<"a", "b", "c", "d", "e">>' 's/IF term = seen\[c\]\.term/IF TRUE/' \
  's/^Candidates == {"a", "b", "c"}$/Candidates == {"a", "b", "c", "d", "e"}/'

cat "$results"
echo "Output: $out" >&2
