package compared

import (
	"net/http"
	"net/http/httptest"
	"testing"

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
