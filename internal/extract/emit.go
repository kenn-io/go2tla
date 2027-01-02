package extract

import (
	"fmt"
	"go/types"
	"maps"
	"slices"
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

// DataModule is the name of the module that declares the state a scenario
// check keeps. A contract extends it to read that state.
const DataModule = "GoData"

// Follows is the invariant that fails when a step stopped because the model
// could not go on. Check adds it to the config.
const Follows = "GoFollows"

// SetUp is the invariant that fails where Setup stopped before its end. The
// program never starts from that state, so no rule of the contract is
// tested in it.
const SetUp = "GoSetUp"

// Contract is the name GoFlow reads the contract under. GoFlow does not
// extend the contract: TLA+ refuses two definitions of one name across
// EXTENDS, so a contract could not use a name GoFlow has. Under a name, the
// contract's definitions are its own, and GoFlow's are GoFlow's.
const Contract = "GoContract"

// Rule is the name GoFlow gives the n-th rule the config names, counting
// from 1. The checker is told to check that name, so no name a contract
// chose is ever defined in GoFlow.
func Rule(n int) string { return "GoRule" + strconv.Itoa(n) }

// NoType starts the checker's message for GoObjects of a name no type has.
const NoType = "GoObjects: no struct type of the package is named"

// Only named struct allocations contribute their own objects to GoObjects.
func (s *site) namedStruct() bool {
	switch s.typ {
	case mapSite, arraySite, condSite, semaphoreSite, errorSite, wrapSite, joinSite,
		chanSite, doneSite, timerSite, varSite, structSite:
		return false
	}
	return !strings.HasPrefix(s.typ, columnSite)
}

// Types lists the names GoObjects takes: each struct type of the package,
// each alias of one, and each type of another package the callers make.
func (p *Program) Types() []string {
	p.indexTypes()
	return slices.Clone(p.typeNames)
}

const (
	heapVar = iota
	localsVar
	rootVar
	pcVar
	allocVar
	rangedVar
	fatalVar
	stopVar
	wakeVar
)

// variables are the state variables, in the order GoData declares them.
var variables = [...]string{
	heapVar: "goHeap", localsVar: "goLocals", rootVar: "goRoot", pcVar: "goPC",
	allocVar: "goAlloc", rangedVar: "goRanged", fatalVar: "goFatal", stopVar: "goStop", wakeVar: "goWake",
}

// Count allocation instructions once, after dispatch has discarded
// refused branches. A cycle can exhaust the entire pool.
func (p *sitePool) size() int {
	r := p.r
	if len(r.allocations) > 0 {
		cyclic := tla.Cycles(len(r.instrs), func(pc int) string {
			return r.instrs[pc-1].body
		})
		for _, use := range r.allocations {
			if r.instrs[use.pc-1].loop != 0 || cyclic[use.pc] {
				*use.pool.capacity = poolSize
			} else {
				*use.pool.capacity++
			}
		}
		r.allocations = nil
	}
	if *p.capacity == 0 {
		return poolSize
	}
	return min(*p.capacity, poolSize)
}

type objectSet struct {
	op  string
	ids []string
}

// indexTypes assigns one operator to each non-empty type, in order of
// the first name that refers to it. Unknown names must still fail.
func (p *Program) indexTypes() {
	if p.typeOps != nil {
		return
	}
	made := map[string]objectSet{}
	for _, s := range p.sites {
		if !s.namedStruct() {
			continue
		}
		set := made[s.typ]
		for _, pool := range s.pools {
			set.ids = append(set.ids, pool.objects()...)
		}
		made[s.typ] = set
	}
	// A cell belongs to one global or to every object at its site.
	// An anonymous parent contributes only its named cells.
	for _, c := range p.cellObjects {
		set := made[c.typ]
		add := func(parent string) {
			set.ids = append(set.ids, parent[:len(parent)-1]+c.suffix+`"`)
		}
		if c.site == nil {
			add(c.id)
		} else {
			for _, pool := range c.site.pools {
				pool.ids = pool.objects()
				for _, id := range pool.ids {
					add(id)
				}
			}
		}
		made[c.typ] = set
	}
	// Add declared types, including empty ones, and resolve aliases.
	// Replace each type name with its operator in sorted order.
	ops := maps.Clone(p.named)
	if ops == nil {
		ops = make(map[string]string, len(made))
	}
	for typ := range made {
		if _, known := ops[typ]; !known {
			ops[typ] = typ
		}
	}
	// A contract may ask for a type by any spelling the code has. One that
	// several types share asks for the objects of each.
	for spelling := range p.spelled {
		names := p.under(spelling)
		if len(names) == 1 {
			ops[spelling] = names[0]
			continue
		}
		var all objectSet
		for _, name := range names {
			all.ids = append(all.ids, made[name].ids...)
		}
		shared := "all " + spelling
		made[shared], ops[spelling] = all, shared
	}
	p.typeNames = slices.AppendSeq(make([]string, 0, len(ops)), maps.Keys(ops))
	slices.Sort(p.typeNames)
	for _, name := range p.typeNames {
		typ := ops[name]
		set := made[typ]
		if set.op == "" && len(set.ids) != 0 {
			set.op = "GoType" + strconv.Itoa(len(p.typeSets)+1)
			p.typeSets = append(p.typeSets, set)
			made[typ] = set
		}
		ops[name] = set.op
	}
	p.typeOps = ops
}

// TypeSet returns the GoData constant set operator name for the objects of
// Go type name, whether that set is statically empty, and whether name is a
// known struct type of the program.
func (p *Program) TypeSet(name string) (op string, empty bool, ok bool) {
	p.indexTypes()
	op, ok = p.typeOps[name]
	return op, ok && op == "", ok
}

// Data returns the text of GoData.tla: the variables that hold the state of
// the Go values the callers use, and what a contract reads them with.
func (p *Program) Data() string {
	var b strings.Builder
	// A contract gets :> and @@ from here, which write a map. It gets no name
	// that depends on the code: a field that lives in a cell is named by \o,
	// and a contract may have a Head or a Tail of its own.
	fmt.Fprintf(&b, "---- MODULE %s ----\nEXTENDS TLC\n", DataModule)
	if len(p.fieldCells) > 0 {
		b.WriteString("LOCAL INSTANCE Sequences\n")
	}
	b.WriteString("\\* Generated from a scenario. It holds the state of the Go values the\n\\* callers use. A contract that extends this module can read that state, and\n\\* must not change it.\n")
	fmt.Fprintf(&b, "VARIABLES %s\ngoData == <<%[1]s>>\n", strings.Join(variables[:], ", "))
	b.WriteString("\\* True once the caller has returned.\nGoDone(actor) == goPC[actor] = 0\n")
	b.WriteString("\\* False for a time.Duration that depends on how much time passed between two\n\\* readings of the machine's clock. Its first three numbers are not its length.\nGoDurationKnown(d) == 4 \\notin DOMAIN d\n")
	b.WriteString(boxParts)
	if len(p.fieldCells) > 0 {
		b.WriteString(fieldCellOperators)
	}
	// The objects of each Go type are the ones its places in the source
	// can make, so a contract can ask for them by the type's name.
	p.indexTypes()
	for _, set := range p.typeSets {
		fmt.Fprintf(&b, "%s == {%s}\n", set.op, strings.Join(set.ids, ", "))
	}
	var emptyNames []string
	for _, name := range p.typeNames {
		if p.typeOps[name] == "" {
			emptyNames = append(emptyNames, quote(name))
		}
	}
	if len(emptyNames) > 0 {
		fmt.Fprintf(&b, "GoEmptyTypes == {%s}\n", strings.Join(emptyNames, ", "))
	}
	// A name no type has is an error. As the empty set it would let a rule
	// over the objects of a misspelled type pass with nothing to test.
	b.WriteString("\\* The objects of a Go type made so far, as in GoObjects(\"counter\").\nGoObjects(type) == DOMAIN goHeap \\cap\n  (CASE")
	for _, name := range p.typeNames {
		if op := p.typeOps[name]; op != "" {
			fmt.Fprintf(&b, " type = %s -> %s\n     []", quote(name), op)
		}
	}
	if len(emptyNames) > 0 {
		b.WriteString(" type \\in GoEmptyTypes -> {}\n     []")
	}
	fmt.Fprintf(&b, " OTHER -> Assert(FALSE, <<%s, type>>))\n", quote(NoType))
	b.WriteString("====\n")
	return b.String()
}

// Division holds the operators the model divides with. Go's integer division
// rounds toward zero, and its remainder has the sign of the dividend, where
// \div rounds down and % is never negative. The checker adds, subtracts and
// multiplies in 32 bits, so nothing computed on the way may leave that range
// when the operands and the result are in it: down and toward are no larger
// in size than the dividend. GoSize is the size of the divisor.
const Division = `GoSize(b) == IF b < 0 THEN 0 - b ELSE b
GoQuo(a, b) == LET m == GoSize(b)
                   down == a \div m
                   toward == IF a < 0 /\ a % m # 0 THEN down + 1 ELSE down
               IN IF b < 0 THEN 0 - toward ELSE toward
GoRem(a, b) == LET m == GoSize(b)
                   r == a % m
               IN IF a < 0 /\ r # 0 THEN r - m ELSE r
`

// function writes a TLA+ function from its entries, each "key :> value".
func function(entries []string) string {
	if len(entries) == 0 {
		return "<<>>"
	}
	return "(" + strings.Join(entries, " @@ ") + ")"
}

// Flow returns the text of GoFlow.tla for a contract module of the given
// name: each routine's instructions, the operator that runs a caller from
// one synchronization point to the next, and one action for each such point.
// Rules are emitted at the end of the module. Inline Go rules can also
// introduce string operators and characters absent from the routines.
// tla.Order puts each definition below the ones it uses, as TLA+ asks, so
// the order in which this function writes them does not matter.
func (p *Program) Flow(contract, rules string) string {
	var b strings.Builder
	library := "TLC"
	if p.replaying != nil {
		library = "TLC, TLCExt"
	}
	fmt.Fprintf(&b, "---- MODULE GoFlow ----\nEXTENDS %s, Integers, Sequences, FiniteSets, %s\n", DataModule, library)
	if contract != "" {
		fmt.Fprintf(&b, "\\* The contract, read under a name so that neither module can replace a\n\\* definition of the other.\n%s == INSTANCE %s\n", Contract, contract)
	}
	actors := make([]string, len(p.actors))
	allDone := make([]string, len(p.actors))
	for i, a := range p.actors {
		actors[i] = quote(a)
		allDone[i] = "goPC[" + actors[i] + "] = 0"
	}
	fmt.Fprintf(&b, "GoActors == {%s}\n", strings.Join(actors, ", "))

	// Build pools, routines, and actions into bodyBuf so we can omit any
	// top-level runtime helper definitions that the model never references.
	var bodyBuf strings.Builder
	var timers, channels, done []string
	for _, r := range p.routines {
		for _, s := range r.pools {
			ids := s.objects()
			switch s.typ {
			case timerSite:
				timers = append(timers, ids...)
			case doneSite:
				done = append(done, ids...)
				fallthrough
			case chanSite:
				channels = append(channels, ids...)
			}
			runners := r.runners()
			entries := make([]string, len(runners))
			size := s.size()
			for i, actor := range runners {
				entries[i] = "<<" + strings.Join(ids[i*size:(i+1)*size], ", ") + ">>"
				if r.instances != nil {
					entries[i] = quote(actor) + " :> " + entries[i]
				}
			}
			fmt.Fprintf(&bodyBuf, "\\* The objects %s makes at %s.\n", who(r), s.pos)
			if r.instances == nil {
				fmt.Fprintf(&bodyBuf, "%s == %s\n", s.name(), entries[0])
				continue
			}
			fmt.Fprintf(&bodyBuf, "%s == %s\n", s.name(), function(entries))
		}
	}

	// Setup builds the initial state. Every caller waits at its start, and
	// a goroutine Setup started waits at its own.
	setup := p.routines[0]
	initFlow := planRoutine(setup)
	initFlow.wides = p.wides
	var globals []string
	for _, id := range slices.Sorted(maps.Keys(p.globals)) {
		globals = append(globals, id+" :> "+p.globals[id])
	}
	// A map a package variable holds has no range loop's mark yet.
	var marks []string
	for _, id := range p.globalMaps {
		marks = append(marks, id+" :> {}")
	}
	initState := fmt.Sprintf("[h |-> %s, l |-> GoLocals0, pc |-> 1, a |-> GoAlloc0, w |-> %s, f |-> \"\", x |-> \"\", k |-> GoAwake, me |-> \"\", n |-> <<>>, y |-> {}]", function(globals), function(marks))
	var initExec string
	if p.replaying != nil {
		// A replay starts from the states of a trace and takes no action. It
		// needs what the instructions name, which Flow writes for it alone.
	} else if setup.fused(1) && initFlow.acyclicFused(initFlow.body(1)) {
		initFlow.steps[1].root = true
		initExec = initFlow.keyed(fmt.Sprintf("GoFrom0_1(%s)", initState))
	} else {
		initFlow.needRun = true
		initExec = fmt.Sprintf("GoRun0(%s, {}, GoDepth)", initFlow.keyed("{"+initState+"}"))
	}

	if p.replaying == nil {
		initFlow.write(&bodyBuf)
	}
	rootAccess := "t.l" + initFlow.lay.slotIndex(setup.result)

	var startsBuf, actionsBuf, replayBuf strings.Builder
	var callers []*routine
	var actions, all, locals, pcs, counts []string
	usesCommit, usesCommitFast := false, false
	for _, r := range p.routines[1:] {
		if p.replaying != nil && !p.replayNeeds(r) {
			continue
		}
		flow := planRoutine(r)
		flow.wides = p.wides
		lay := flow.lay
		joins := r.joins()
		if joins && p.replaying == nil {
			callers = append(callers, r)
			fmt.Fprintf(&startsBuf, "GoBegin%d(t) == LET s == [t EXCEPT !.l = goLocals[%[2]s], !.pc = 1, !.a = goAlloc[%[2]s], !.me = %[2]s] IN\n  IF s.f # \"\" \\/ s.x # \"\" THEN %s ELSE %s\n", r.index, quote(r.actor), flow.keyed("{s}"), flow.effect(1))
		}
		// A timer's Reset starts goroutines through GoTimerRestart.
		spawns := slices.ContainsFunc(r.instrs, func(in *instr) bool {
			return tla.Uses(in.body, "!.n") || tla.Uses(in.body, "GoTimerRestart(")
		})
		stateOp, commitOp := stepOperatorNames(spawns)
		runners := r.runners()
		var indirect []pcAction
		for i, in := range r.instrs {
			// The start of a caller that joins the others is in GoStarts.
			if in.stop == nil || i == 0 && joins || p.replaying != nil {
				continue
			}
			// Check whether every runner can compile directly; if so, emit
			// per-actor direct primed actions.
			allDirect := true
			directs := make([]string, len(runners))
			for n, actor := range runners {
				d, ok := r.compileDirect(actor, i+1, lay)
				if !ok {
					allDirect = false
					break
				}
				directs[n] = d
			}
			if allDirect {
				for n, actor := range runners {
					name := r.actionName(n, i+1)
					flow.markFrames(directs[n])
					fmt.Fprintf(&actionsBuf, "\\* %s  %s  %s\n%s == %s\n", actor, in.pos, in.stop.Text, name, directs[n])
					actions = append(actions, name)
				}
				continue
			}
			if spawns {
				usesCommit = true
			} else {
				usesCommitFast = true
			}
			step := lay.text(i + 1)
			effect := flow.effect(i + 1)
			flow.markFrames(effect)
			// Multiple goroutines share one action body, parameterized by self.
			// A single runner binds self inside its action.
			var name string
			if len(runners) > 1 {
				name = fmt.Sprintf("GoAt%d_%d", r.index, i+1)
				fmt.Fprintf(&actionsBuf, "\\* %s  %s  %s\n%s(self) == goPC[self] = %d /\\ goFatal = \"\" /\\ goStop = \"\" /\\ LET s == %s(self) IN\n", who(r), in.pos, in.stop.Text, name, i+1, stateOp)
			} else {
				name = r.actionName(0, i+1)
				fmt.Fprintf(&actionsBuf, "\\* %s  %s  %s\n%s == goPC[%s] = %d /\\ goFatal = \"\" /\\ goStop = \"\" /\\ LET self == %[5]s s == %[7]s(self) IN\n", runners[0], in.pos, in.stop.Text, name, quote(runners[0]), i+1, stateOp)
			}
			if guard := step.guard; guard != "" {
				fmt.Fprintf(&actionsBuf, "  /\\ %s\n", guard)
			}
			fmt.Fprintf(&actionsBuf, "  /\\ %s %s(self, t)\n", p.outcome("t", effect), commitOp)
			indirect = append(indirect, pcAction{pc: i + 1, name: name})
		}
		actions = append(actions, r.dispatch(&actionsBuf, indirect)...)
		flow.replay(&replayBuf, p.replaying[r.index])
		flow.write(&bodyBuf)

		fallback := "<<>>"
		if r.instances == nil || !lay.nested {
			// A nested goroutine gets its locals from GoStart when spawned.
			fallback = "GoLocals" + strconv.Itoa(r.index)
		}
		for _, runner := range runners {
			actor := quote(runner)
			all = append(all, actor)
			locals = append(locals, fmt.Sprintf("%s :> (IF %[1]s \\in DOMAIN t.n THEN t.n[%[1]s] ELSE %s)", actor, fallback))
			pc := "1"
			if r.instances != nil {
				pc = fmt.Sprintf("(IF %s \\in DOMAIN t.n THEN 1 ELSE -1)", actor)
			}
			pcs = append(pcs, actor+" :> "+pc)
			counts = append(counts, fmt.Sprintf("%s :> GoAlloc%d", actor, r.index))
		}
	}
	fmt.Fprintf(&bodyBuf, "\\* The callers and the goroutines go statements may start.\nGoAll == {%s}\n", strings.Join(all, ", "))
	if usesCommit {
		emitStepOperators(&bodyBuf, true)
	}
	if usesCommitFast {
		emitStepOperators(&bodyBuf, false)
	}
	fmt.Fprintf(&bodyBuf, "GoAwake == [a \\in GoAll |-> %s]\n", awake)
	if p.replaying == nil {
		p.writeInit(&bodyBuf, initExec, rootAccess, function(locals), function(pcs), function(counts))
	}
	if len(callers) > 0 {
		p.writeStarts(&startsBuf, callers)
		actions = slices.Insert(actions, 0, StartStep)
	}
	bodyBuf.WriteString(startsBuf.String())
	// Reset on a timer AfterFunc made starts the routine again.
	if strings.Contains(tla.Code(bodyBuf.String()), "GoTimerRestart(") || strings.Contains(tla.Code(actionsBuf.String()+replayBuf.String()), "GoTimerRestart(") {
		bodyBuf.WriteString(p.timerRestart())
	}
	bodyBuf.WriteString(actionsBuf.String())
	// A channel a Done method gave may close at any step. A program that
	// makes none has no such step.
	if len(done) > 0 && p.replaying == nil {
		bodyBuf.WriteString(closeDone(p.doneZero))
		actions = append(actions, CloseDone)
	}
	if p.replaying == nil {
		actions = append(actions, "(("+strings.Join(allDone, " /\\ ")+") /\\ goFatal = \"\" /\\ goStop = \"\" /\\ UNCHANGED goData)")
		fmt.Fprintf(&bodyBuf, "GoNext ==\n  \\/ %s\n", strings.Join(actions, "\n  \\/ "))
		fmt.Fprintf(&bodyBuf, "\\* False once a step stopped because the model could not go on.\n%s == goStop = \"\"\n", Follows)
		// Setup did not end when the run has stopped and no caller has taken its
		// first step. What Setup returned does not say: a result with a name
		// holds an object before Setup ends, and a Setup that ended may return
		// nil, or a number.
		fmt.Fprintf(&bodyBuf, "\\* False where Setup stopped before its end: the run has stopped and no caller has started.\n%s == (goFatal = \"\" /\\ goStop = \"\") \\/ (\\E a \\in GoActors : goPC[a] # 1)\n", SetUp)
	}

	// Prepend only the runtime helpers referenced by bodyBuf.
	defined := bodyBuf.String()
	body := defined + replayBuf.String()
	// A text of the program may look like any of them.
	code, ruleCode := tla.Code(body), tla.Code(rules)
	if strings.Contains(code, "GoDepth") || strings.Contains(code, "GoWidth") {
		fmt.Fprintf(&b, "\\* A step runs at most GoDepth instructions on one path, and is in at most\n\\* GoWidth different states at once, counting the states it has ended in.\nGoDepth == %d\nGoWidth == %d\n", maxDepth, maxWidth)
	}
	if strings.Contains(code, "GoRanges") {
		var marks []string
		for i := range p.ranges {
			marks = append(marks, fmt.Sprint(i+1))
		}
		fmt.Fprintf(&b, "\\* The marks of the loops that range over a map.\nGoRanges == {%s}\n", strings.Join(marks, ", "))
	}
	needIs := strings.Contains(code, "GoIs(")
	needValue := strings.Contains(code, "GoContextValue(")
	needComparison := needIs || needValue || strings.Contains(code, "GoBoxCompare(")
	if needComparison || strings.Contains(code, "GoUncomparable") {
		var names []string
		for _, box := range p.boxes {
			if !types.Comparable(box.typ) {
				names = append(names, quote(box.tag))
			}
		}
		fmt.Fprintf(&b, "\\* The types in an interface Go cannot compare.\nGoUncomparable == {%s}\n", strings.Join(names, ", "))
	}
	compared := ""
	if needComparison {
		compared = p.comparisons()
		b.WriteString(compared)
	}
	if strings.Contains(code, "GoPrinted(") || strings.Contains(compared, "GoPrinted(") {
		b.WriteString(p.printedType())
	}
	if needValue {
		b.WriteString(contextValue)
	}
	if len(p.asserted) > 0 {
		b.WriteString(p.implementations())
	}
	if usesText(code) || usesText(ruleCode) {
		made := ""
		if strings.Contains(code, "GoSpanText(") {
			// The text of a duration may hold a character no part of the
			// program does.
			made = "µ"
		}
		if p.replaying == nil {
			p.characters = string(beyondASCII(body, rules, made))
		}
		b.WriteString(textDefinitions(body, rules, made, p.characters))
	}
	if strings.Contains(code, "GoPanic(") {
		b.WriteString("GoPanic(s, message) == {[s EXCEPT !.f = message]}\n")
	}
	if strings.Contains(code, "GoDrop(") {
		b.WriteString("\\* A record without the fields that live in cells of their own.\nGoDrop(r, fields) == [f \\in DOMAIN r \\ fields |-> r[f]]\n")
	}
	if strings.Contains(code, lengthReason) {
		b.WriteString(lengthReason + " == " + quote(p.unknownLength()) + "\n")
	}
	// A rule may compare with an integer past 32 bits where the code has none.
	wides := p.wides || strings.Contains(ruleCode, "GoIntSame(") || strings.Contains(ruleCode, "GoIntLess(") || strings.Contains(ruleCode, "GoIntHeld(")
	if p.wides {
		b.WriteString("\\* The states a step may end in, each behind its text.\nGoKeyed(states) == {<<ToString(t), t>> : t \\in states}\n")
	}
	if wides {
		b.WriteString(Wides)
	}
	if strings.Contains(code, "GoTimeCounted(") {
		b.WriteString(WideTimes)
	}
	if wides || strings.Contains(code, readReason) {
		b.WriteString(readReason + " == " + quote(p.UnknownRead()) + "\n")
	}
	if strings.Contains(code, "GoHalt(") {
		b.WriteString("GoHalt(s, reason) == {[s EXCEPT !.x = reason]}\n")
	}
	if strings.Contains(code, "GoQuo(") || strings.Contains(code, "GoRem(") {
		b.WriteString(Division)
	}
	gaps := strings.Contains(code, "GoGap") || strings.Contains(ruleCode, "GoGap") || strings.Contains(compared, "GoGap")
	times := gaps || usesTimes(code)
	if times || wides || usesSpans(code) || usesSpans(ruleCode) {
		b.WriteString(Spans)
	}
	if times {
		b.WriteString(Times + p.clockOrder())
	}
	if gaps {
		b.WriteString(Gaps)
	}
	if unknowns := "GoUnknown("; wides || p.unknowns || strings.Contains(code, unknowns) || strings.Contains(compared, unknowns) || strings.Contains(ruleCode, "GoKnownValue(") || strings.Contains(code, "GoHoldsUnknown(") {
		b.WriteString(Unknowns)
	}
	if contract != "" && p.unknowns {
		b.WriteString(knownState)
	}
	if wides || usesBits(code) {
		b.WriteString(Bits)
	}
	if slices.ContainsFunc([]string{"GoRuns", "GoChanges", recoveredTest, "GoKeeps", keptTest, givesTest}, func(name string) bool { return strings.Contains(code, name) }) {
		b.WriteString("\\* What a library may run of each type it is given in an interface that does\n\\* not only read.\n" + strings.Join(p.runs, "\n") + "\n")
	}
	needUnwait := strings.Contains(code, "GoUnwait(")
	if strings.Contains(code, "GoTimers") {
		fmt.Fprintf(&b, "\\* The timers time.AfterFunc made.\nGoTimers == {%s}\n", strings.Join(timers, ", "))
	}
	if needUnwait || strings.Contains(code, "GoChannels") || strings.Contains(code, "GoDoneChannels") {
		fmt.Fprintf(&b, "\\* The channels the callers may make.\nGoChannels == {%s}\n", strings.Join(channels, ", "))
		if strings.Contains(code, "GoDoneChannels") {
			fmt.Fprintf(&b, "\\* The channels Done methods gave, which the model may close at any step.\nGoDoneChannels == {%s}\n", strings.Join(done, ", "))
		}
	}
	b.WriteString(fmtOperators(code))
	needJoinText := strings.Contains(code, "GoJoinText(")
	if needJoinText || strings.Contains(code, "GoErrText(") {
		text := "h[GoValueOf(e)].s"
		if p.unknowns {
			// GoKnown is false of such an error, and only a use of its text
			// ends the check.
			text = "(IF GoUnknown(h[GoValueOf(e)].s) THEN \"<unknown>\" ELSE h[GoValueOf(e)].s)"
		}
		fmt.Fprintf(&b, "GoErrText(h, e) == IF GoTypeOf(e) = \"\" THEN \"<nil>\" ELSE IF GoTypeOf(e) \\in {%s, %s, %s} THEN %s ELSE \"<error>\"\n",
			quote(errorTag.tag), quote(wrapTag.tag), quote(joinTag.tag), text)
	}
	if strings.Contains(code, "GoKnown(") {
		made := "GoTypeOf(e) = " + quote(errorTag.tag)
		if p.unknowns {
			made = "(" + made + " /\\ ~GoUnknown(h[GoValueOf(e)].s))"
		}
		fmt.Fprintf(&b, "GoKnown(h, e) == GoTypeOf(e) = \"\" \\/ %s \\/ (GoTypeOf(e) \\in {%s, %s} /\\ h[GoValueOf(e)].k)\n",
			made, quote(wrapTag.tag), quote(joinTag.tag))
	}
	if needJoinText {
		b.WriteString("RECURSIVE GoJoinText(_, _)\nGoJoinText(h, es) == IF es = <<>> THEN \"\" ELSE IF Len(es) = 1 THEN GoErrText(h, Head(es)) ELSE GoErrText(h, Head(es)) \\o \"\\n\" \\o GoJoinText(h, Tail(es))\n")
	}
	needAs := strings.Contains(code, "GoAsWalk(")
	needOwnUnwrap := strings.Contains(code, "GoOwnUnwrap")
	if strings.Contains(code, "GoShares") {
		var shares []string
		for _, box := range p.boxes {
			if box.shares {
				shares = append(shares, quote(box.tag))
			}
		}
		fmt.Fprintf(&b, "\\* The types in an interface whose values reach what the scenario shares.\nGoShares == {%s}\n", strings.Join(shares, ", "))
	}
	if needIs || needAs || needOwnUnwrap {
		var ownIs, ownAs, ownUnwrap, direct []string
		for _, box := range p.boxes {
			result := func(name string, params int) types.Type {
				if sel := methodSelection(box.typ, nil, name); sel != nil {
					sig := sel.Obj().(*types.Func).Signature()
					if sig.Params().Len() == params && sig.Results().Len() == 1 {
						return sig.Results().At(0).Type()
					}
				}
				return nil
			}
			unwrap, is := result("Unwrap", 0), result("Is", 1)
			if box.unwrap != "" && is == nil {
				direct = append(direct, "\n    ELSE IF GoTypeOf(e) = "+quote(box.tag)+" THEN GoIsWalk(h, GoValueOf(e)["+quote(box.unwrap)+"], t)")
			} else if is != nil || unwrap != nil {
				ownIs = append(ownIs, quote(box.tag))
			}
			if result("As", 1) != nil || unwrap != nil {
				ownAs = append(ownAs, quote(box.tag))
			}
			if unwrap != nil && isError(unwrap) {
				ownUnwrap = append(ownUnwrap, quote(box.tag))
			}
		}
		if needIs {
			// A named error of another package matches itself. Otherwise
			// the outside policy leaves what it wraps open.
			// syscall.Errno's Is matches only the errors of io/fs, so one
			// errno is another only where the two are equal.
			fmt.Fprintf(&b, `GoOwnIs == {%[4]s}
RECURSIVE GoIsWalk(_, _, _)
RECURSIVE GoIsAll(_, _, _, _)
GoIsWalk(h, e, t) == IF GoTypeOf(e) = "" THEN "no"
  ELSE IF GoTypeOf(e) = %[3]s THEN (IF e = t THEN "yes" ELSE "outside")
  ELSE LET c == IF GoTypeOf(t) \in GoUncomparable \/ GoTypeOf(t) = %[3]s THEN GoDifferent ELSE GoBoxCompare(e, t) IN
    IF c.blind THEN "blind"
    ELSE IF c.bad # "" THEN c.bad
    ELSE IF c.eq THEN "yes"
    ELSE IF GoTypeOf(e) \in GoOwnIs /\ ~(GoTypeOf(e) = %[6]s /\ GoTypeOf(t) = %[6]s) THEN "own"%[5]s
    ELSE IF GoTypeOf(e) = %[1]s THEN GoIsWalk(h, h[GoValueOf(e)].w, t)
    ELSE IF GoTypeOf(e) = %[2]s THEN GoIsAll(h, h[GoValueOf(e)].es, t, "no")
    ELSE "no"
GoIsAll(h, es, t, r) == IF es = <<>> THEN r
  ELSE LET x == GoIsWalk(h, Head(es), t) IN
    IF x \in {"no", "outside"} THEN GoIsAll(h, Tail(es), t, IF x = "outside" THEN "outside" ELSE r)
    \* A possible earlier match may have skipped a later panic.
    ELSE IF r = "outside" /\ x \notin {"yes", "own"} THEN "blind"
    ELSE x
GoIs(h, e, t) ==
  LET r == IF GoTypeOf(t) = "" THEN (IF GoTypeOf(e) = "" THEN "yes" ELSE "no") ELSE GoIsWalk(h, e, t) IN
    [r |-> r, blind |-> r = "blind", bad |-> IF r \in {"yes", "no", "outside", "own", "blind"} THEN "" ELSE r]
`, quote(wrapTag.tag), quote(joinTag.tag), quote(outsideErrorTag.tag), strings.Join(ownIs, ", "), strings.Join(direct, ""), quote(errnoTag.tag))
		}
		if needAs {
			fmt.Fprintf(&b, `GoOwnAs == {%[4]s}
RECURSIVE GoAsWalk(_, _, _)
RECURSIVE GoAsAll(_, _, _)
GoAsWalk(h, e, name) == IF GoTypeOf(e) = "" THEN [r |-> "no", e |-> %[5]s]
  ELSE IF GoTypeOf(e) = name THEN [r |-> "yes", e |-> e]
  ELSE IF GoTypeOf(e) \in GoOwnAs THEN [r |-> "own", e |-> %[5]s]
  ELSE IF GoTypeOf(e) = %[3]s THEN [r |-> "outside", e |-> %[5]s]
  ELSE IF GoTypeOf(e) = %[1]s THEN GoAsWalk(h, h[GoValueOf(e)].w, name)
  ELSE IF GoTypeOf(e) = %[2]s THEN GoAsAll(h, h[GoValueOf(e)].es, name)
  ELSE [r |-> "no", e |-> %[5]s]
GoAsAll(h, es, name) == IF es = <<>> THEN [r |-> "no", e |-> %[5]s]
  ELSE LET x == GoAsWalk(h, Head(es), name) IN IF x.r # "no" THEN x ELSE GoAsAll(h, Tail(es), name)
`, quote(wrapTag.tag), quote(joinTag.tag), quote(outsideErrorTag.tag), strings.Join(ownAs, ", "), nilBox)
		}
		if needOwnUnwrap {
			fmt.Fprintf(&b, "GoOwnUnwrap == {%s}\n", strings.Join(ownUnwrap, ", "))
		}
	}
	if needUnwait {
		b.WriteString(`GoUnwait(h, gs) == [o \in DOMAIN h |-> IF o \in GoChannels
  THEN [h[o] EXCEPT !.rq = SelectSeq(@, LAMBDA e : e.g \notin gs), !.sq = SelectSeq(@, LAMBDA e : e.g \notin gs)]
  ELSE h[o]]
`)
	}
	return tla.Order(b.String()+defined+rules) + replayBuf.String() + "====\n"
}

// writeInit writes the state Setup leaves, with the callers at their starts.
func (p *Program) writeInit(b *strings.Builder, exec, root, locals, pcs, counts string) {
	fmt.Fprintf(b, "GoInit == %s\n", p.outcome("t", exec))
	fmt.Fprintf(b, "  /\\ goHeap = t.h\n  /\\ goRoot = %s\n  /\\ goLocals = %s\n  /\\ goPC = %s\n  /\\ goAlloc = %s\n  /\\ goRanged = t.w\n  /\\ goFatal = t.f\n  /\\ goStop = t.x\n  /\\ goWake = t.k\n",
		root, locals, pcs, counts)
}

func stepOperatorNames(spawns bool) (state, commit string) {
	if spawns {
		return "GoState", "GoCommit"
	}
	return "GoStateFast", "GoCommitFast"
}

// A routine that cannot start a goroutine needs only its own locals and
// program counter. Both forms read and commit the same shared state.
func emitStepOperators(b *strings.Builder, spawns bool) {
	state, commit := stepOperatorNames(spawns)
	started := "{}"
	locals := "[goLocals EXCEPT ![self] = t.l]"
	pc := "[goPC EXCEPT ![self] = t.pc]"
	if spawns {
		b.WriteString(`\* The state one caller sees, and the state after its step. A step that
\* starts goroutines gives each its locals in n. A goroutine not yet
\* started is at -1.
`)
		started = `{a \in DOMAIN goPC : goPC[a] # -1}`
		locals = "IF t.n = <<>> THEN " + locals + `
       ELSE [a \in DOMAIN goLocals |-> IF a = self THEN t.l ELSE IF a \in DOMAIN t.n THEN t.n[a] ELSE goLocals[a]]`
		pc = "IF t.n = <<>> THEN " + pc + `
       ELSE [a \in DOMAIN goPC |-> IF a = self THEN t.pc ELSE IF a \in DOMAIN t.n THEN 1 ELSE goPC[a]]`
	}
	fmt.Fprintf(b, `%s(self) == [h |-> goHeap, l |-> goLocals[self], pc |-> goPC[self], a |-> goAlloc[self], w |-> goRanged, f |-> goFatal, x |-> goStop, k |-> goWake,
  me |-> self, n |-> <<>>, y |-> %s]
%s(self, t) ==
  /\ goHeap' = t.h
  /\ goLocals' = %s
  /\ goPC' = %s
  /\ goAlloc' = [goAlloc EXCEPT ![self] = t.a]
  /\ goRanged' = t.w
  /\ goFatal' = t.f
  /\ goStop' = t.x
  /\ goWake' = t.k
  /\ UNCHANGED goRoot
`, state, started, commit, locals, pc)
}

// StartStep is the action in which every caller runs its code up to its
// first synchronization point.
const StartStep = "GoStarts"

// CloseDone is the action in which a channel a Done method gave closes, which
// no caller does.
const CloseDone = "GoCloseDone"

// actorPrefix names a runner's actions, including its instance number
// when a go statement starts the routine.
func (r *routine) actorPrefix(n int) string {
	if r.instances != nil {
		return fmt.Sprintf("Actor%d_%d", r.index, n+1)
	}
	return fmt.Sprintf("Actor%d", r.index)
}

func (r *routine) actionName(n, pc int) string {
	return r.actorPrefix(n) + "At" + strconv.Itoa(pc)
}

type pcAction struct {
	pc   int
	name string
}

// writeDispatch selects an action by binary search over increasing program
// counters. Both GoNext and GoMicro use the same tree. Write each branch
// straight into the module so a subtree is never copied into its parents.
func writeDispatch[T any](b *strings.Builder, pc string, items []T, key func(T) int, action func(T) string) {
	if len(items) == 1 {
		b.WriteString(action(items[0]))
		return
	}
	mid := len(items) / 2
	b.WriteString("(IF ")
	b.WriteString(pc)
	b.WriteString(" < ")
	b.WriteString(strconv.Itoa(key(items[mid])))
	b.WriteString(" THEN ")
	writeDispatch(b, pc, items[:mid], key, action)
	b.WriteString(" ELSE ")
	writeDispatch(b, pc, items[mid:], key, action)
	b.WriteByte(')')
}

// dispatch lists the actions GoNext can take. For more than three stops,
// select the action by binary search on the runner's program counter.
// The instruction walk supplies the actions in increasing pc order.
func (r *routine) dispatch(b *strings.Builder, list []pcAction) []string {
	// The checker looks through a definition that is only another's call, and
	// names the step after that one, which says nothing of the actor. So each
	// name of an actor's own has a condition of its own.
	const groupThreshold = 3
	runners := r.runners()
	var actions []string
	if len(list) <= groupThreshold {
		for _, a := range list {
			if len(runners) == 1 {
				actions = append(actions, a.name)
				continue
			}
			for n, actor := range runners {
				name := r.actionName(n, a.pc)
				fmt.Fprintf(b, "%s == goPC[%s] = %d /\\ %s(%[2]s)\n", name, quote(actor), a.pc, a.name)
				actions = append(actions, name)
			}
		}
		return actions
	}

	actor, args, step := "self", "(self)", fmt.Sprintf("GoStep%d", r.index)
	if len(runners) == 1 {
		actor, args, step = quote(runners[0]), "", r.actorPrefix(0)+"Step"
	}
	counter := "goPC[" + actor + "]"
	fmt.Fprintf(b, "%s%s == %s > 0 /\\ goFatal = \"\" /\\ goStop = \"\" /\\ ", step, args, counter)
	writeDispatch(b, counter, list, func(a pcAction) int { return a.pc }, func(a pcAction) string { return a.name + args })
	b.WriteByte('\n')
	if len(runners) == 1 {
		return []string{step}
	}
	for n, actor := range runners {
		name := r.actorPrefix(n) + "Step"
		fmt.Fprintf(b, "%s == goPC[%s] > 0 /\\ %s(%[2]s)\n", name, quote(actor), step)
		actions = append(actions, name)
	}
	return actions
}

// writeStarts writes GoStarts. A caller's code before its first synchronization
// point is code no other caller can see run, without a data race, so the
// callers run it in one step, one after another, in any order. A state in
// which some callers have run it and some have not is not one the program
// can tell from the state after it, and the step leaves out every such
// state. The step stops at the first caller that stops the program or the
// model, and the callers after it stay at their start. A caller that may
// return in its start is not one of them: see joins.
func (p *Program) writeStarts(b *strings.Builder, callers []*routine) {
	var waiting []string
	for _, r := range callers {
		waiting = append(waiting, fmt.Sprintf("goPC[%s] = 1", quote(r.actor)))
	}
	b.WriteString("\\* The callers run to their first synchronization point.\n" + StartStep + " ==\n  /\\ " + strings.Join(waiting, " /\\ ") + "\n  /\\ goFatal = \"\" /\\ goStop = \"\"\n")
	t := `[h |-> goHeap, l |-> <<>>, pc |-> 1, a |-> <<>>, w |-> goRanged, f |-> goFatal, x |-> goStop, k |-> goWake, me |-> "", n |-> <<>>, y |-> {a \in DOMAIN goPC : goPC[a] # -1}]`
	lead := "  /\\ "
	var locals, pcs, counts []string
	for _, r := range callers {
		fmt.Fprintf(b, "%s%s\n", lead, p.outcome(fmt.Sprintf("t%d", r.index), fmt.Sprintf("GoBegin%d(%s)", r.index, t)))
		lead, t = "     ", fmt.Sprintf("t%d", r.index)
		locals = append(locals, fmt.Sprintf("%s :> %s.l", quote(r.actor), t))
		pcs = append(pcs, fmt.Sprintf("%s :> %s.pc", quote(r.actor), t))
		counts = append(counts, fmt.Sprintf("%s :> %s.a", quote(r.actor), t))
	}
	// A goroutine a caller started waits at its start.
	locals = append(locals, t+".n", "goLocals")
	pcs = append(pcs, fmt.Sprintf("[g \\in DOMAIN %s.n |-> 1]", t), "goPC")
	counts = append(counts, "goAlloc")
	fmt.Fprintf(b, "%[1]s/\\ goHeap' = %[2]s.h\n%[1]s/\\ goLocals' = %[3]s\n%[1]s/\\ goPC' = %[4]s\n%[1]s/\\ goAlloc' = %[5]s\n%[1]s/\\ goRanged' = %[2]s.w\n%[1]s/\\ goFatal' = %[2]s.f\n%[1]s/\\ goStop' = %[2]s.x\n%[1]s/\\ goWake' = %[2]s.k\n%[1]s/\\ UNCHANGED goRoot\n",
		lead, t, strings.Join(locals, " @@ "), strings.Join(pcs, " @@ "), strings.Join(counts, " @@ "))
}

func who(r *routine) string {
	if r.actor == "" {
		return "Setup"
	}
	return r.actor
}

// A fused jump invokes GoFrom directly, even when the callee needs
// the new pc as data. Only states returned to GoRun need dispatch.
func (f *routineFlow) target(pc int) {
	if f.lay.r.fused(pc) {
		f.step(pc).target = true
	}
}

// Record jumps from the parts of an instruction left intact by fusion,
// including set comprehensions and states with computed destinations.
func (f *routineFlow) unfused(text string) {
	if text == "" || f.unknown {
		return
	}
	pcs, ok := tla.AppendSuccessors(make([]int, 0, 2), text)
	f.unknown = !ok
	for _, pc := range pcs {
		f.target(pc)
	}
}

func (f *routineFlow) microTargets() []int {
	r := f.lay.r
	if r.index == 0 {
		f.target(1)
	}
	for i, in := range r.instrs {
		if in.stop == nil {
			f.body(i + 1)
		} else if !f.unknown {
			// Include the effects of stops compiled as direct actions.
			f.fuse(f.lay.text(i+1).body, i+1)
		}
	}
	var pcs []int
	for pc, step := range f.steps {
		if step.target || f.unknown && r.fused(pc) {
			pcs = append(pcs, pc)
		}
	}
	return pcs
}

// A routineFlow plans one routine and emits it before the next one is
// planned. Its action roots and the bodies checked for direct execution
// are also the inputs to coalescing.
type routineFlow struct {
	lay              *localLayout
	frames           map[int]bool
	steps            []plannedStep
	prefix           string
	unknown, needRun bool
	wides            bool
}

// GoFrom operators have the same dense, one-based numbering as the
// instructions. Their callers and dispatch entries live alongside them.
type plannedStep struct {
	fusedStep
	incoming                           int
	ready, checked, target, root, live bool
}

func planRoutine(r *routine) routineFlow {
	lay := buildLocalLayout(r)
	r.planned, r.nested = true, lay.nested
	return routineFlow{lay: lay, prefix: r.fromPrefix(), frames: map[int]bool{}}
}

// A routine compiled entirely to direct actions has no GoFrom operators.
func (f *routineFlow) step(pc int) *plannedStep {
	if f.steps == nil {
		f.steps = make([]plannedStep, len(f.lay.r.instrs)+1)
	}
	return &f.steps[pc]
}

func (f *routineFlow) body(pc int) fusedStep {
	s := f.step(pc)
	if !s.ready {
		s.fusedStep = f.fuse(f.lay.text(pc).body, pc)
		s.ready = true
	}
	return s.fusedStep
}

// effect records which operators the step calls. A step that can loop or
// produce a set of states needs the depth and width checks in GoRun.
func (f *routineFlow) effect(pc int) string {
	r := f.lay.r
	step := f.fuse(f.lay.text(pc).body, pc)
	effect := step.render(r)
	for n, err := range step.calls(f.prefix) {
		if err == nil && r.fused(n) {
			f.step(n).root = true
		}
	}
	if f.acyclicFused(step) {
		return f.keyed(effect)
	}
	f.needRun = true
	return fmt.Sprintf("GoRun%d(%s, {}, GoDepth)", r.index, f.keyed(effect))
}

// The checker orders the states a step may end in, and stops where a place
// has a number in one and an integer past 32 bits in another. A program that
// has both keeps each state behind its text, which tells two apart before the
// checker looks into them.
func (f *routineFlow) keyed(states string) string {
	if !f.wides {
		return states
	}
	return "GoKeyed(" + states + ")"
}

// outcome names one of the states a step may end in.
func (p *Program) outcome(name, states string) string {
	if !p.wides {
		return "\\E " + name + " \\in " + states + " :"
	}
	return "\\E " + name + "k \\in " + states + " : LET " + name + " == " + name + "k[2] IN"
}

func (f *routineFlow) write(b *strings.Builder) {
	lay := f.lay
	r := lay.r
	i := r.index
	fmt.Fprintf(b, "\\* ---- %s ----\n", who(r))

	// Acyclic steps have already visited every reachable body. A GoRun
	// dispatch can enter other instructions through a computed jump.
	var microPCs []int
	if f.needRun {
		microPCs = f.microTargets()
	}
	f.coalesceFroms(microPCs)
	if lay.nested && len(r.frames) > 0 {
		f.frames[1] = true
	}
	// Each flat entry is shared by the initial state and its frame reset.
	var flat []string
	if !lay.nested {
		flat = make([]string, r.slotCount)
		for _, frame := range r.frames {
			for _, s := range frame.keys {
				flat[s.order] = quote(s.key) + " :> " + s.zero
			}
		}
	}
	for _, frame := range r.frames {
		if !f.frames[frame.id] {
			continue
		}
		var entries []string
		if lay.nested {
			entries = append(entries, frame.frameLabel())
		}
		for _, s := range frame.keys {
			if lay.nested {
				entries = append(entries, s.zero)
			} else {
				entries = append(entries, flat[s.order])
			}
		}
		if lay.nested {
			fmt.Fprintf(b, "%s == <<%s>>\n", r.frameName(frame.id), strings.Join(entries, ", "))
		} else {
			fmt.Fprintf(b, "%s == %s\n", r.frameName(frame.id), function(entries))
		}
	}
	var counts []string
	for _, s := range r.pools {
		if count := strconv.Itoa(s.index) + " :> 0"; !slices.Contains(counts, count) {
			counts = append(counts, count)
		}
	}
	var locals string
	if lay.nested {
		slots := make([]string, lay.maxDepth)
		slots[0] = r.frameName(1)
		for d := 1; d < lay.maxDepth; d++ {
			slots[d] = "<<>>"
		}
		locals = "<<" + strings.Join(slots, ", ") + ">>"
	} else {
		locals = function(flat)
	}
	fmt.Fprintf(b, "GoLocals%d == %s\nGoAlloc%d == %s\n", i, locals, i, function(counts))
	if r.instances != nil {
		// What a goroutine of the routine starts with: its locals at their
		// zero values, with what the go statement gave it.
		var params, given []string
		for n, key := range r.starts {
			param := "start" + strconv.Itoa(n+1)
			params = append(params, param)
			given = append(given, "!"+lay.slotIndex(key)+" = "+param)
		}
		if len(params) == 0 {
			fmt.Fprintf(b, "GoStart%d == GoLocals%d\n", i, i)
		} else {
			fmt.Fprintf(b, "GoStart%d(%s) == [GoLocals%d EXCEPT %s]\n", i, strings.Join(params, ", "), i, strings.Join(given, ", "))
		}
	}
	// Each instruction runs on into the next forward instruction, so the
	// checker does not go back through GoRun for each.
	for n := len(f.steps) - 1; n >= 1; n-- {
		if f.steps[n].live {
			fmt.Fprintf(b, "GoFrom%d_%d(s) == %s\n", i, n, f.steps[n].render(r))
		}
	}
	if !f.needRun {
		return
	}
	stops := []string{"0"}
	for n, in := range r.instrs {
		if in.stop != nil {
			stops = append(stops, strconv.Itoa(n+1))
		}
	}
	// Dispatch GoMicro via a balanced binary search tree over only the
	// reachable non-stop PCs.
	fmt.Fprintf(b, "GoMicro%d(s) == ", i)
	if len(microPCs) == 0 {
		b.WriteString("{s}")
	} else {
		writeDispatch(b, "s.pc", microPCs, func(pc int) int { return pc }, func(pc int) string { return r.fromCall(pc, "") })
	}
	b.WriteByte('\n')
	fmt.Fprintf(b, "GoRestPC%d == {%s}\n", i, strings.Join(stops, ", "))
	if f.wides {
		fmt.Fprintf(b, "GoRest%d(s) == s.f # \"\" \\/ s.x # \"\" \\/ s.pc \\in GoRestPC%d\n", i, i)
		fmt.Fprintf(b, `RECURSIVE GoRun%[1]d(_, _, _)
GoRun%[1]d(front, out, fuel) ==
  LET rest == {k \in front : GoRest%[1]d(k[2])}
      live == front \ rest
      done == out \cup rest IN
  IF Cardinality(live) + Cardinality(done) > GoWidth
    THEN {LET k == CHOOSE u \in (IF live = {} THEN done ELSE live) : TRUE IN <<k[1], [k[2] EXCEPT !.x = %[3]s \o ToString(k[2].pc)]>>}
  ELSE IF live = {} THEN done
  ELSE IF fuel = 0 THEN done \cup {<<k[1], [k[2] EXCEPT !.x = %[2]s \o ToString(k[2].pc)]>> : k \in live}
  ELSE GoRun%[1]d(UNION {GoKeyed(GoMicro%[1]d(k[2])) : k \in live}, done, fuel - 1)
`, i, quote(StopDeep+":"), quote(StopWide+":"))
		return
	}
	fmt.Fprintf(b, "GoRest%d(s) == s.f # \"\" \\/ s.x # \"\" \\/ s.pc \\in GoRestPC%d\n", i, i)
	fmt.Fprintf(b, `RECURSIVE GoRun%[1]d(_, _, _)
GoRun%[1]d(front, out, fuel) ==
  IF out = {} /\ Cardinality(front) = 1 THEN
    LET u == CHOOSE t \in front : TRUE IN
    IF GoRest%[1]d(u) THEN front
    ELSE IF fuel = 0 THEN {[u EXCEPT !.x = %[2]s \o ToString(u.pc)]}
    ELSE GoRun%[1]d(GoMicro%[1]d(u), {}, fuel - 1)
  ELSE
    LET rest == {t \in front : GoRest%[1]d(t)}
        live == front \ rest
        done == out \cup rest IN
    IF Cardinality(live) + Cardinality(done) > GoWidth
      THEN {[t EXCEPT !.x = %[3]s \o ToString(t.pc)] : t \in {CHOOSE u \in (IF live = {} THEN done ELSE live) : TRUE}}
    ELSE IF live = {} THEN done
    ELSE IF fuel = 0 THEN done \cup {[t EXCEPT !.x = %[2]s \o ToString(t.pc)] : t \in live}
    ELSE GoRun%[1]d(UNION {GoMicro%[1]d(t) : t \in live}, done, fuel - 1)
`, i, quote(StopDeep+":"), quote(StopWide+":"))
}
