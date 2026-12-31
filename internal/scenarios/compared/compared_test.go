package compared

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.kenn.io/go2tla"
	"go.kenn.io/go2tla/internal/scenariotest"
)

func fresh() *box {
	return &box{limit: 7, known: map[string]bool{"ready": true}, names: []string{"ready", "done"}, accept: big, level: high{at: 30}}
}

func noHit(b *box) bool { return !b.hit }

// A library result takes the values the code compares it with, wherever it
// goes first, so the check finds each branch Go takes.
func TestABranchOnALibraryResultIsTaken(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer server.Close()
	for name, row := range map[string]struct {
		run func(*box)
		in  string
	}{
		"above":        {(*box).above, "6"},
		"equals":       {(*box).equals, "404"},
		"between":      {(*box).between, "4"},
		"below":        {(*box).below, "-8"},
		"text":         {(*box).text, "ready"},
		"after":        {(*box).after, "~a"},
		"middle":       {(*box).middle, "20"},
		"cases":        {(*box).cases, "DONE"},
		"argument":     {(*box).argument, "100"},
		"shifted":      {(*box).shifted, "5"},
		"field":        {(*box).field, "8"},
		"stored":       {(*box).stored, "6"},
		"value":        {(*box).value, "100"},
		"method":       {(*box).method, "31"},
		"generic":      {(*box).generic, "12"},
		"literal":      {(*box).literal, "9"},
		"deferred":     {(*box).deferred, "6"},
		"sent":         {(*box).sent, "6"},
		"started":      {(*box).started, "6"},
		"atomic":       {(*box).atomic, "6"},
		"looked up":    {(*box).looked, "ready"},
		"listed":       {(*box).listed, "done"},
		"unsigned":     {(*box).unsigned, "6"},
		"decoded":      {(*box).decoded, `{"kind": "stop"}`},
		"two":          {(*box).two, `{"kind": "stop", "size": -1}`},
		"through":      {(*box).through, "6"},
		"status":       {(*box).status, server.URL},
		"failure":      {(*box).failure, "/no/such/file"},
		"parts":        {(*box).parts, "power=on"},
		"flagged":      {(*box).flagged, `{"Enabled": true}`},
		"both":         {(*box).both, `{"Before": {"Code": 200}, "After": {"Code": 429}}`},
		"predicate":    {(*box).predicate, "100"},
		"explicit":     {(*box).explicit, "done"},
		"less":         {(*box).less, "11"},
		"order":        {(*box).order, "11"},
		"raised":       {(*box).raised, "4"},
		"lowered":      {(*box).lowered, "6"},
		"boxed":        {(*box).boxed, "404"},
		"keyed":        {(*box).keyed, "100"},
		"held":         {(*box).held, "101"},
		"holding":      {(*box).holding, "101"},
		"expressed":    {(*box).expressed, "100"},
		"copied":       {(*box).throughCopy, "6"},
		"getter":       {(*box).throughGetter, "6"},
		"equal parts":  {(*box).equalParts, "stop"},
		"copied into":  {(*box).copiedInto, "6"},
		"interfaced":   {(*box).interfaced, "ready"},
		"decoded into": {(*box).decodedInto, "6"},
		"grouped":      {(*box).grouped, `{"a": [{"kind": "stop"}]}`},
		"its field":    {(*box).convertedField, `{"size": 429}`},
		"nested":       {(*box).nested, "429"},
		"switched":     {(*box).switched, "404"},
		"its slice":    {(*box).switchedSlice, "404"},
		"in a map":     {(*box).rangedMap, "404"},
		"in a channel": {(*box).rangedChan, "404"},
		"converted":    {(*box).converted, `{"size": 429}`},
		"allocated":    {(*box).allocated, "6"},
		"by type":      {(*box).byType, "101"},
		"by stored":    {(*box).byStoredType, "101"},
		"replaced":     {(*box).replaced, "429"},
		"raised by":    {(*box).raisedBy, "6"},
		"added to":     {(*box).addedTo, "5"},
		"errno":        {(*box).errno, "/no/such/file"},
		"recursive":    {(*box).recursive, "6"},
		"circled":      {(*box).circled, "07"},
		"owned":        {(*box).owned, "ready"},
		"digest":       {(*box).digest, "48"},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			b.in = row.in
			if row.run(b); !b.hit {
				t.Fatalf("Go does not take the branch with %q", row.in)
			}
			scenariotest.Breaks(t, fresh, row.run, "NoHit", noHit)
		})
	}
}

// The values are some Go can give, so a branch no result takes stays out, and a
// rule that holds for every result still passes.
func TestABranchNoResultTakesIsNotTaken(t *testing.T) {
	scenariotest.Verify(t, fresh, (*box).never, "NoHit", noHit)
	scenariotest.Verify(t, fresh, (*box).kept, "NoHit", noHit)
	// A duration keeps the one length it has beside a number that varies.
	scenariotest.Verify(t, fresh, (*box).steady, "NoHit", noHit)
}

// A rule compares too: this one holds for -1, 0 and 1 only.
func TestARuleGivesAValue(t *testing.T) {
	small := func(b *box) bool { return b.n < 50 }
	scenariotest.Breaks(t, fresh, func(b *box) { b.n = number(b.in) }, "Small", small)
}

// So does a state in Reached, which no other comparison names.
func TestAReachedStateGivesAValue(t *testing.T) {
	run := func(b *box) { b.n = number(b.in) }
	check := scenariotest.One(fresh, run, "Any", func(*box) bool { return true })
	check.Reached = map[string]func(*box) bool{"Teapot": func(b *box) bool { return b.n == 418 }}
	check.Verify(t)
}

// A stub gives the one value it returns, whatever the code compares it with.
func TestAStubStillDecidesTheResult(t *testing.T) {
	check := scenariotest.One(fresh, (*box).above, "NoHit", noHit)
	check.Stubs = map[string]any{"strconv.Atoi": func(string) (int, error) { return 5, nil }}
	check.Verify(t)
	check.Stubs = map[string]any{"strconv.Atoi": func(string) (int, error) { return 6, nil }}
	check.ExpectViolation(t, "NoHit")
}

// Many values in one step can pass the limit on it. The check then ends with a
// message that names the call to stub.
func TestTooManyValuesNameTheCall(t *testing.T) {
	check := scenariotest.One(fresh, (*box).crowded, "NoHit", noHit)
	scenariotest.UnfinishedBecause(t, check, "can be in more than 1,000 different states", "it tries the ones the code compares these calls' results with: strconv.Atoi. Give one of them a stub")
	check.Stubs = map[string]any{"number": func(string) int { return 10 }}
	check.ExpectViolation(t, "NoHit")
}

// Where no value the check tries settles a comparison, it ends there and names
// the call to stub. It does not pass.
func TestACheckEndsWhereNoValueSettlesAComparison(t *testing.T) {
	for name, row := range map[string]struct {
		run func(*box)
		in  string
		why string
	}{
		"a product":               {(*box).scaled, "3", "goes one way for every value the check tries there, -10, 0, 10, made from what a call outside the package gives (strconv.Atoi)"},
		"a product of a maximum":  {(*box).clamped, "3", "max(number(b.in), 2) * 10 > 25 at compared.go"},
		"a bound in a variable":   {(*box).clampedLater, "3", "max(number(b.in), floor) * 10 > 25 at compared.go"},
		"a bound in a field":      {(*box).clampedByLimit, "3", "max(number(b.in), b.limit) * 10 > 25 at compared.go"},
		"a rest of a bound":       {(*box).clampedRest, "4", "max(number(b.in), floor) % 3 == 1 at compared.go"},
		"a bound that wraps":      {(*box).narrowed, "128", "int8(max(number(b.in), 0)) < 0 at compared.go"},
		"a wide bound":            {(*box).widest, `{"N": 4294967295}`, "v == 4294967295 at compared.go"},
		"a bound that widens":     {(*box).widened, "128", "int(int8(max(number(b.in), 0))) < 0 at compared.go"},
		"a bound that hides it":   {(*box).hidden, "3", "max(number(b.in) * 10, floor) > 25 at compared.go"},
		"a bound of a library":    {(*box).overBound, "103", "max(number(b.in), floor) > floor at compared.go"},
		"an unsigned number":      {(*box).signed, "9223372036854775808", "int64(n) < 0 at compared.go"},
		"an unsigned bound":       {(*box).signedBound, "9223372036854775808", "int64(max(n, 1)) < 0 at compared.go"},
		"a variable that wraps":   {(*box).narrowedLater, "128", "int8(max(number(b.in), floor)) < 0 at compared.go"},
		"a bound a call gives":    {(*box).clampedByLength, "3", "max(number(b.in), len(waiting)) * 10 > 25 at compared.go"},
		"text of a String method": {(*box).labelled, "on", "compares what the code computes from"},
		"a length":                {(*box).long, "a text of more than forty characters, in all", "len(strings.TrimSpace(b.in)) > 40 at compared.go"},
		"a text put in one":       {(*box).joined, "line", `"on-" + strings.TrimSpace(b.in) == "on-line" at compared.go`},
		"a formatted text":        {(*box).formatted, "on", "compares what the code computes from"},
		"a printed value":         {(*box).printed, "on", "compares what the code computes from what a call outside the package gives (the text fmt prints for"},
		"a number as text":        {(*box).digits, "3", "compares what the code computes from"},
		"a byte of a text":        {(*box).first, "X", "s[0] == 'X' at compared.go"},
		"a part of its bytes":     {(*box).lettered, "X", "len(raw) > 0 at compared.go"},
		"a product of two":        {(*box).weighed, "3", "number(b.in) * number(b.other) > number(b.in) at compared.go"},
		"a length in bytes":       {(*box).bytes, "a text of more than forty characters, in all", "len([]byte(strings.TrimSpace(b.in))) > 40 at compared.go"},
		"a character of a text":   {(*box).searched, "aX", "r == 'X' at compared.go"},
		"a value of a map":        {(*box).valued, `{"a": 1099511627777}`, "n > 1 << 40 at compared.go"},
		"a length of encoded":     {(*box).encoded, "ab", "len(string(raw)) == 4 at compared.go"},
		"an appended byte":        {(*box).appended, "hello", "== \"hellox\" at compared.go"},
		"a byte changed":          {(*box).overwritten, "wello", "at compared.go"},
		"a shared byte":           {(*box).shared, "A", "at compared.go"},
		"two formatted texts":     {(*box).prefixed, "b2", "at compared.go"},
		"an index of a text":      {(*box).indexed, "twelve chars", "i > 10 at compared.go"},
		"a part split off":        {(*box).split, "X", "p == \"X\" at compared.go"},
		"a length of its bytes":   {(*box).weighty, "a text of more than forty characters, in all", "len(raw) > 40 at compared.go"},
		"a length of its digits":  {(*box).lengthy, "1000", "len(raw) > 3 at compared.go"},
		"a length of a spread":    {(*box).spread, "a text of more than forty characters, in all", "len(raw) > 40 at compared.go"},
		"a length after a header": {(*box).headed, "a text of more than forty characters, in all", "len(raw) > 40 at compared.go"},
		"a text in an error":      {(*box).complained, "no", "err.Error() == \"no!\" at compared.go"},
		"a text in its own":       {(*box).objected, "no", "err.Error() == \"no!\" at compared.go"},
		"a length kept first":     {(*box).measuredLater, "abc", "compares what the code computes from"},
		"its length as text":      {(*box).measured, "abc", "compares what the code computes from"},
		"elements of one array":   {(*box).elements, "48", "sum[1] != sum[2] at compared.go"},
		"a product in place":      {(*box).multiplied, "3", "n == 30 at compared.go"},
		"two made-up values":      {(*box).apart, "4", "> number(b.other) + 25 at compared.go"},
		"a shift":                 {(*box).shiftedLeft, "13", "number(b.in) << 1 > 25 at compared.go"},
		"past int64":              {(*box).largest, "9223372036854775808", "n > math.MaxInt64 at compared.go"},
		"past 32 bits":            {(*box).wide, "1099511627777", "n > 1 << 40 at compared.go"},
		"a computed number":       {(*box).counted, "14", "number(b.in) > b.limit at compared.go"},
		"a sum with one":          {(*box).summed, "8", "compares what the code computes from what a call outside the package gives (strconv.Atoi)"},
		"a case of a switch":      {(*box).chosen, "7", "case 700 at compared.go"},
	} {
		t.Run(name, func(t *testing.T) {
			b := fresh()
			b.in, b.other = row.in, "2"
			if name == "two made-up values" {
				b.other = "0"
			}
			if row.run(b); !b.hit {
				t.Fatalf("Go does not take the branch with %q", row.in)
			}
			scenariotest.UnfinishedBecause(t, scenariotest.One(fresh, row.run, "NoHit", noHit), row.why, "add a stub for that call")
		})
	}
	// A stub for the text of the error decides it, as the message asks for.
	said := scenariotest.One(fresh, (*box).complained, "NoHit", noHit)
	said.Stubs = map[string]any{"error.Error": func(error) string { return "yes" }}
	said.Verify(t)
	said.Stubs = map[string]any{"error.Error": func(error) string { return "no!" }}
	said.ExpectViolation(t, "NoHit")
	check := scenariotest.One(fresh, (*box).scaled, "NoHit", noHit)
	check.Stubs = map[string]any{"strconv.Atoi": func(string) (int, error) { return 3, nil }}
	check.ExpectViolation(t, "NoHit")
}

// A comparison the tried values settle does not end the check, and nor does one
// that has one answer in Go, or one of a value no call made up.
func TestACheckGoesOnWhereTheValuesSettleIt(t *testing.T) {
	for name, run := range map[string]func(*box){"a remainder": (*box).even, "a minimum": (*box).capped, "the larger of two": (*box).peaked, "an empty text": (*box).blank, "two made-up values": (*box).paired, "a value and its copy": (*box).copied, "a text whose copy changes": (*box).untouched, "bytes from a library": (*box).loaded, "a loop": (*box).turned} {
		t.Run(name, func(t *testing.T) {
			scenariotest.Breaks(t, fresh, run, "NoHit", noHit)
			scenariotest.Breaks(t, fresh, run, "Hit", func(b *box) bool { return !go2tla.Done("a") || b.hit })
		})
	}
	scenariotest.Verify(t, fresh, (*box).signless, "NoHit", noHit)
	scenariotest.Verify(t, fresh, (*box).ranged, "NoHit", noHit)
	scenariotest.Verify(t, fresh, (*box).sized, "NoHit", noHit)
	scenariotest.Verify(t, fresh, (*box).keptKey, "NoHit", noHit)
	scenariotest.Verify(t, fresh, (*box).ranged, "InRange", func(b *box) bool { return b.n >= 0 && b.n <= 100 })
	scenariotest.Breaks(t, fresh, (*box).unmade, "NoHit", noHit)
}

// A rule ends the check in the same way, and so does a state in Reached.
func TestARuleNoValueSettlesEndsTheCheck(t *testing.T) {
	run := func(b *box) { b.n = number(b.in) * 10 }
	under := func(b *box) bool { return b.n < 25 }
	stopped := scenariotest.Unfinished(t, scenariotest.One(fresh, run, "Under", under))
	if !strings.HasPrefix(stopped.Reason, "b.n < 25 at compared_test.go") {
		t.Errorf("the reason does not start with the comparison: %s", stopped.Reason)
	}
	check := scenariotest.One(fresh, run, "Any", func(*box) bool { return true })
	check.Reached = map[string]func(*box) bool{"Under": under, "Over": func(b *box) bool { return b.n > 25 }}
	scenariotest.UnfinishedBecause(t, check, "b.n > 25 at compared_test.go")
}
