// Package extract reads the functions of a scenario check from typed Go and
// writes the TLA+ modules that run them.
//
// Each function becomes a routine: a list of numbered instructions over one
// record that holds the state a caller can see. The generated module runs a
// caller's instructions from one synchronization point to the next inside a
// single transition of the checker, so the checker switches callers only
// where Go lets a program without data races be seen to switch.
//
// Whatever the package cannot read exactly it refuses, with the position.
// It never leaves code out of a model.
package extract

import (
	"context"
	"go/ast"
	"go/build"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	otelattribute "go.opentelemetry.io/otel/attribute"
	"golang.org/x/tools/go/packages"

	"go.kenn.io/go2tla/internal/effects"
	"go.kenn.io/go2tla/internal/oneway"
	"go.kenn.io/go2tla/internal/telemetry"
)

// Package is the type-checked package a scenario's functions are in.
type Package struct {
	Fset  *token.FileSet
	Files []*ast.File
	Info  *types.Info
	Pkg   *types.Package
	// Imported holds the positions of what other packages declare, where
	// the importer keeps them apart from Fset, or nil.
	Imported *token.FileSet
	// Build is the build the package was checked for, with its tags, or
	// nil for go/build's default: the source of another package of the
	// module is read for it.
	Build *build.Context
	// Facts holds what lowering finds by walking the whole package, for
	// the scenarios that read it to share, or nil.
	*Facts
	// Source indexes the exact package objects in the scenario's build.
	Source map[*types.Package]*packages.Package
	// Need is told of a package in Source when the lowering needs its bodies
	// and its syntax is not loaded. It may panic to stop the lowering. Nil
	// says no more can be loaded.
	Need func(*types.Package)
	// Effects reads what a function outside the package may change, or nil.
	Effects *effects.Analysis
}

// Actor is one caller of a scenario. Func is a *ast.FuncDecl or a
// *ast.FuncLit of the package.
type Actor struct {
	Name string
	Func ast.Node
}

// Scenario names the functions of a check. Setup is a *ast.FuncDecl or a
// *ast.FuncLit that takes nothing and returns what each actor takes.
type Scenario struct {
	Setup  ast.Node
	Actors []Actor
	// Rules are the only observations the follow plan can trace.
	Rules               []GoRule
	FollowLibrarySource bool
	// Stubs stand in for calls the check cannot read.
	Stubs []Stub
	// OneWay marks the conditions, so that the search can say which of them
	// went only one way.
	OneWay bool
	plan   *admission
}

// Stop is a place where a step starts: a caller's first instruction, or a
// call on a sync type. The checker can switch callers before one, and
// nowhere else.
type Stop struct {
	Actor string
	// Kind is "start", or the call, such as "Mutex.Lock".
	Kind string
	// Text is what a counterexample shows for the step: "starts", or the
	// call as written, such as "c.mu.Lock".
	Text string
	// Part is 1 for the first step of a sync.RWMutex.Lock, in which the caller
	// shuts out other callers and starts to wait for the readers inside, and 2
	// for the second, in which it gets the lock. Both have one position.
	Part int
	// Cases counts the cases of a select. A send or a receive has one.
	Cases int
	// Lock is where the lock is that the caller waits for here, or nil.
	Lock *LockPlace
	Pos  token.Position
	// File, Start and End are the file on disk and the byte offsets of the
	// Go node: the call, or the function a caller starts in.
	File       string
	Start, End int
}

// Loop is a loop in code a scenario's callers run.
type Loop struct {
	Function string
	Pos      token.Position
}

// Program is a scenario lowered to instructions.
type Program struct {
	// home is the scenario's package, and shared the variables that live in
	// objects of their own. objects finds an object's pool by its identity.
	// A trace is written with them.
	home    *types.Package
	shared  map[*types.Var]bool
	objects map[string]*sitePool
	// followed is the origins' followed call, beside which no rule may read
	// an approximation.
	followed string
	// gaps and wides are as in receiverSet, for the rules, and unknowns is
	// set for either kind of number the checker does not hold.
	gaps, unknowns, wides bool
	// replaying lists, while Replay writes its module, the instructions of
	// each routine it needs.
	replaying map[int]map[int]bool
	// characters has those outside ASCII that the text of the model may hold,
	// for a replay, which leaves out some of the code they come from.
	characters string
	// makers names the calls that made values up, as in receiverSet.
	makers map[string]bool
	// madeMaps is receiverSet's, for the rules.
	madeMaps []*types.Map
	// numberGaps is set once a duration was made from a number that may be
	// made up, for a message.
	numberGaps bool
	// clock is what the program reads of the clock and asks it.
	clock clockUse
	// lowered counts the function bodies the lowering walked: once for
	// Setup and each caller and goroutine, and once for each call it
	// followed.
	lowered  int
	actors   []string
	routines []*routine
	sites    []*site
	loops    []Loop
	// ranges counts the loops that range over a map. Each has a mark.
	ranges int
	// named maps each name of a struct type of the package, and each alias
	// in the package of a defined struct type, to the type's name in an
	// object's identity.
	named map[string]string
	// boxes lists the types the program puts in an interface, in the order
	// the reader met them.
	boxes []*boxType
	// runs holds the operators that say, for a type an interface given to a
	// library holds, which of its methods may write (see judgeRuns).
	runs []string
	// asserted lists the interfaces a type assertion or a type switch
	// asks about; see assertions.go.
	asserted []*types.Interface
	// fieldCells holds the fields that live in cells of their own, named
	// after their object (see fieldcells.go).
	fieldCells map[string]bool
	// openings are the libraries whose types the program holds field by
	// field, and follows is set where the check follows library bodies at
	// all. The rules read values by the same representation.
	openings []opening
	follows  bool
	// cellRoots holds the local structs that move to an object because
	// the address of a field of theirs that lives in a cell is kept, by the
	// function that declares them or by a method called on them.
	cellRoots map[*types.Var]bool
	// cellObjects lists the struct field cells GoObjects lists by type.
	cellObjects []cellObject
	// globals holds the objects package variables name, by identity, which
	// the run starts with.
	globals map[string]string
	// timerSpawns are the routines time.AfterFunc calls start (see
	// timers.go).
	timerSpawns []timerSpawn
	// doneZero is the zero value of what a made-up Done channel carries,
	// for the step that closes one (see donechan.go).
	doneZero string
	// globalMaps names the maps package variables hold, among globals.
	globalMaps []string
	// Data and rules share one object set per type, including aliases.
	typeNames []string
	typeOps   map[string]string // name -> operator, empty for a known empty type
	typeSets  []objectSet
	objectNames
	// marks holds the marked conditions, or is nil.
	marks *oneway.Marks
}

// The bounds on the work of one step. A step has no states the checker can
// count, so the generated operator stops itself.
const (
	// maxDepth is how many instructions a step may run on one path.
	maxDepth = 1000
	// maxWidth is how many different states a step may be in at once. A
	// loop over a map takes every order of its keys, and a step that records
	// the order has one outcome for each.
	maxWidth = 1000
	// poolSize is how many objects one caller may make at one place.
	poolSize = 16
)

// The values of goStop for a step that stopped itself start with one of
// these: StopDeep for a step that ran maxDepth instructions without reaching
// a synchronization point, and StopWide for one in more than maxWidth states.
// The program counter it stopped at follows a colon.
const (
	StopDeep = "deep"
	StopWide = "wide"
)

// routine is the instructions of Setup or of one caller.
type routine struct {
	// index is 0 for Setup and the caller's place in the sorted actors,
	// counted from 1, otherwise.
	index     int
	actor     string
	instrs    []*instr
	slotCount int
	// frames lists the slots of each walked call, which go back to their
	// zero values when it returns.
	frames []*frame
	// trace is worked out for the first counterexample that needs it.
	trace *traced
	// planned is set once the module is written, and nested then says whether
	// the locals are one sequence for each call.
	planned, nested bool
	// result is the slot that holds what Setup returns.
	result string
	// Pools in the order this routine first allocates at each site.
	pools []*sitePool
	// instances names the goroutines that run a routine a go statement
	// starts. Setup and the callers have none: each runs once, as actor.
	instances []string
	// starts are the slots a goroutine of the routine starts with given:
	// its receiver, its parameters and the variables it captured.
	starts []string
	// PCs of the allocations in this routine, until its pools are sized.
	allocations []poolUse
}

// runners names the callers that run the routine: its instances, or its
// actor.
func (r *routine) runners() []string {
	if r.instances != nil {
		return r.instances
	}
	return []string{r.actor}
}

// slot is one local of a routine.
type slot struct {
	key, zero string
	// from is the call whose result the slot holds, as written, or "".
	from string
	// typ is the Go type of what the slot holds, or nil where the model keeps
	// something of its own in it. A trace is written with it.
	typ   types.Type
	order int // position in the routine's flat initial state
}

// instr is one instruction. Its program counter is its index plus one.
type instr struct {
	pos token.Position
	instructionText
	stop  *Stop
	frame *frame // function that emitted this instruction
	// loop is the index of the innermost loop around the instruction,
	// counted from 1, or 0.
	loop int
}

// Every body gives the successor states over s. At a synchronization
// point the scheduler checks the guard before running that body.
type instructionText struct {
	body, guard string
}

// site is a place in the source that makes objects.
type site struct {
	index int
	// typ is the Go type of what it makes, as a contract names it.
	typ string
	// pos is the place as messages show it, which names the objects.
	pos token.Position
	// variable names the variable a place makes an object for, or is "".
	variable string
	// column is true for a place that shares its line and type with another.
	column bool
	// Include the source path only when two files share a basename.
	qualifier string
	// instance labels the type arguments a library body was read with.
	instance string
	// several is set where the pools hold more than one type, which the names
	// of the objects then show.
	several bool
	pools   []*sitePool
}

// GoData and GoFlow refer to the same objects, ordered first by
// caller, then by allocation number. Setup has no caller name.
func (p *sitePool) objects() []string {
	if p.ids != nil {
		return p.ids
	}
	file := filepath.Base(p.pos.Filename)
	if p.qualifier != "" {
		file = p.qualifier + "/" + file
	}
	at := p.typ + "@" + file + ":" + strconv.Itoa(p.pos.Line)
	if p.column {
		at += ":" + strconv.Itoa(p.pos.Column)
	}
	if p.instance != "" {
		at += "[" + p.instance + "]"
	}
	if p.several {
		at += "[" + p.holds + "]"
	}
	size := p.size()
	actors := p.r.runners()
	ids := make([]string, 0, len(actors)*size)
	for _, actor := range actors {
		if actor != "" {
			actor += "."
		}
		for n := 1; n <= size; n++ {
			ids = append(ids, quote(at+"#"+actor+strconv.Itoa(n)))
		}
	}
	if p.namedStruct() {
		p.ids = ids
	}
	return ids
}

// Compile lowers a scenario's functions. Its error is a *Refused when the
// scenario holds code the package cannot read.
func Compile(ctx context.Context, pkg Package, s Scenario) (*Program, error) {
	ctx, span := telemetry.StartChild(ctx, "go2tla.lower", otelattribute.Int("go2tla.actors", len(s.Actors)))
	defer span.End()
	pkg = pkg.indexed()
	// A later actor, loop iteration or stub may install a receiver for
	// a call already lowered. Revisit a branch when we learn the Go
	// type behind its tag. Each retry resolves at least one more tag.
	receivers := &receiverSet{tags: make(map[string]types.Type), makers: make(map[string]bool), boxed: make(map[string]types.Type)}
	for _, rule := range s.Rules {
		// A rule may compare any integer of the state with its constant.
		receivers.wides = receivers.wides || namesLarge(pkg.Info, rule.Func)
	}
	l := lowerScenario(ctx, pkg, s, receivers)
	for l.retryDispatch {
		l = lowerScenario(ctx, pkg, s, receivers)
	}
	span.SetAttributes(otelattribute.Int("go2tla.functions_lowered", l.p.lowered))
	l.misnamedStubs()
	l.checkOrigins()
	l.judgeKept()
	if err := l.refusal(); err != nil {
		return nil, err
	}
	l.p.gaps, l.p.unknowns, l.p.wides = receivers.gaps, receivers.unknowns || receivers.wides, receivers.wides
	l.p.makers, l.p.madeMaps = receivers.makers, receivers.madeMaps
	l.p.settleClock()
	l.judgeKeepers()
	l.judgeRuns()
	l.judgeChanges()
	l.judgeRecovered()
	return l.p, nil
}

func lowerScenario(ctx context.Context, pkg Package, s Scenario, receivers *receiverSet) *lowerer {
	l := newLowerer(pkg, &Program{named: pkg.structNames})
	l.plan, l.contract = s.plan, len(s.Rules) == 0
	if s.OneWay {
		l.p.marks = &oneway.Marks{}
		l.behinds, l.calleeCode = map[ast.Expr]oneway.Behind{}, map[*ast.BlockStmt]oneway.Code{}
		l.ruleFields = fieldsRead(pkg.Info, s.Rules)
	}
	if l.plan == nil && s.FollowLibrarySource && len(s.Rules) > 0 {
		l.plan = &admission{depth: 32, instructions: 32_768}
		l.p.follows = true
		for _, o := range openings {
			if l.imports(o) {
				l.p.openings = append(l.p.openings, o)
			}
		}
	}
	l.ctx, l.receivers, l.sites = ctx, receivers, make(map[siteKey]*site)
	l.dir, _ = os.Getwd()
	if len(s.Stubs) != 0 {
		l.asked = make(map[string]bool)
		l.stubs = make(map[string]ast.Node, len(s.Stubs))
		for _, stub := range s.Stubs {
			l.stubs[stub.Name] = stub.Func
		}
		l.findStubInstances()
		l.resolveStubs(pkg.Pkg, pkg.Info)
	}
	l.callers = len(s.Actors)
	// A generic call adds the variables of its instance to both, so the
	// lowerer keeps copies of its own.
	escapes := pkg.escapes
	l.captured, l.unshared = captured(escapes, l.cellable), maps.Clone(escapes.unshared)
	l.p.home, l.p.shared = pkg.Pkg, l.captured
	l.findInits(s)
	for v := range l.p.cellRoots {
		if _, notOwn := l.unshared[v]; !notOwn {
			l.captured[v] = true
		}
	}
	shared := l.setup(s.Setup)
	for i, a := range s.Actors {
		l.p.actors = append(l.p.actors, a.Name)
		l.caller(i+1, a, shared)
	}
	// A goroutine may start more goroutines, whose routines come after.
	for i := 0; i < len(l.spawns); i++ {
		l.goroutine(l.spawns[i])
	}
	return l
}

// Lowered counts the function bodies the lowering walked: once for Setup and
// each caller and goroutine, and once for each call it followed.
func (p *Program) Lowered() int { return p.lowered }

// Action decodes the actor prefix emitted by routine.actorPrefix. An
// Actor<i>At<pc> names its instruction. For Actor<i>Step, pc is zero
// and the previous state's goPC selects the instruction. Both names
// can include a goroutine instance after the routine number.
// An empty actor means the action names no caller.
func (p *Program) Action(action string) (actor string, pc int) {
	rest, ok := strings.CutPrefix(action, "Actor")
	if !ok {
		return "", 0
	}
	prefix, step := strings.CutSuffix(rest, "Step")
	if !step {
		var text string
		prefix, text, ok = strings.Cut(rest, "At")
		if !ok {
			return "", 0
		}
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			return "", 0
		}
		pc = n
	}
	index, nth, started := strings.Cut(prefix, "_")
	i, err := strconv.Atoi(index)
	if err != nil || i < 1 || i >= len(p.routines) {
		return "", 0
	}
	runners := p.routines[i].runners()
	k := 1
	if started {
		k, err = strconv.Atoi(nth)
	}
	if err != nil || k < 1 || k > len(runners) {
		return "", 0
	}
	return runners[k-1], pc
}

// instruction resolves the one-based program counter in a trace.
// Setup has the empty actor name and can have positions and loops.
func (p *Program) instruction(actor string, pc int) *instr {
	for _, r := range p.routines {
		if slices.Contains(r.runners(), actor) {
			if pc < 1 || pc > len(r.instrs) {
				return nil
			}
			return r.instrs[pc-1]
		}
	}
	return nil
}

// Runners lists the callers, and then the goroutines go statements may
// start.
func (p *Program) Runners() []string {
	var all []string
	for _, r := range p.routines[1:] {
		all = append(all, r.runners()...)
	}
	return all
}

// Starts returns where each caller GoStarts runs starts, in the order it
// runs them.
func (p *Program) Starts() []Stop {
	var all []Stop
	for _, r := range p.routines[1:] {
		if r.joins() {
			stop := *r.instrs[0].stop
			stop.Actor = r.actor
			all = append(all, stop)
		}
	}
	return all
}

// StopAt returns the synchronization point at a caller's or a goroutine's
// program counter.
func (p *Program) StopAt(actor string, pc int) (Stop, bool) {
	in := p.instruction(actor, pc)
	if in == nil || actor == "" || in.stop == nil {
		return Stop{}, false
	}
	stop := *in.stop
	stop.Actor = actor
	return stop, true
}

// Loops lists the loops in the code Setup and the callers run, in the order
// they are read: Setup first, then each caller by name. A loop two callers
// reach is listed once.
func (p *Program) Loops() []Loop { return p.loops }

// LoopAt returns the innermost loop around the instruction at a caller's
// program counter. Setup is the caller named "".
func (p *Program) LoopAt(actor string, pc int) (Loop, bool) {
	if in := p.instruction(actor, pc); in != nil && in.loop > 0 {
		return p.loops[in.loop-1], true
	}
	return Loop{}, false
}

// PosAt returns the position of the instruction at a caller's program
// counter.
func (p *Program) PosAt(actor string, pc int) (token.Position, bool) {
	if in := p.instruction(actor, pc); in != nil {
		return in.pos, true
	}
	return token.Position{}, false
}

func (pkg Package) hasBody(fn *types.Func) bool {
	d := pkg.decls[fn.Origin()]
	return d != nil && d.Body != nil
}
