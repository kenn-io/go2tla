package extract

import (
	"strconv"
	"strings"

	"go.kenn.io/go2tla/internal/tla"
)

func (r *routine) framePrefix() string {
	return "GoFrame" + strconv.Itoa(r.index) + "_"
}

// frameName names the constant that holds a frame's slots at their zero values.
func (r *routine) frameName(fid int) string {
	return r.framePrefix() + strconv.Itoa(fid)
}

func (r *routine) frameID(name string) (int, bool) {
	suffix, ok := strings.CutPrefix(name, r.framePrefix())
	id, err := strconv.Atoi(suffix)
	return id, ok && err == nil && id >= 1 && id <= len(r.frames)
}

// frameValue initializes a nested frame, overriding only the slots set on entry.
func (r *routine) frameValue(fid int, updates []string) string {
	name := r.frameName(fid)
	if len(updates) == 0 {
		return name
	}
	return "[" + name + " EXCEPT " + strings.Join(updates, ", ") + "]"
}

func (r *routine) splitFrameValue(rhs string) (int, string, bool) {
	name := rhs
	var updates string
	if strings.HasPrefix(rhs, "["+r.framePrefix()) && strings.HasSuffix(rhs, "]") && tla.Closing(rhs, 0) == len(rhs)-1 {
		before, after, ok := strings.Cut(rhs[1:len(rhs)-1], " EXCEPT ")
		if !ok || after == "" {
			return 0, "", false
		}
		name = strings.TrimSpace(before)
		updates = after
	}
	id, ok := r.frameID(name)
	return id, updates, ok
}

// A normal return carries results to slots of the caller. A panic can
// unwind the same frame without copying any of its results.
type resultTransfer struct {
	back []string
	rhs  string // exact flat update, recognized by both compilation paths
}

// resetFrame clears the callee's slots, carrying results only on a normal return.
func (r *routine) resetFrame(f *frame, back []string) string {
	reset := r.frameName(f.id) + " @@ @"
	if len(back) == 0 {
		return "!.l = " + reset
	}
	var b strings.Builder
	for i, key := range back {
		b.WriteString(quote(key) + " :> " + read(f.results[i]) + " @@ ")
	}
	b.WriteString(reset)
	f.transfer = &resultTransfer{back, b.String()}
	return "!.l = " + b.String()
}

// frameReset recognizes only the updates generated for this frame.
func (r *routine) frameReset(rhs string) (*frame, []string) {
	value, ok := strings.CutSuffix(rhs, " @@ @")
	if !ok {
		return nil, nil
	}
	// The last word names the frame, after any result overrides.
	start := strings.LastIndexByte(value, ' ') + 1
	id, ok := r.frameID(value[start:])
	if !ok {
		return nil, nil
	}
	f := r.frames[id-1]
	if start == 0 {
		return f, nil
	}
	if f.transfer == nil || rhs != f.transfer.rhs {
		return nil, nil
	}
	return f, f.transfer.back
}

// The entry instruction evaluates the arguments. A panic there still
// belongs to the caller, before any of the callee's slots are live.
func (r *routine) activeFrame(pc int) *frame {
	f := r.instrs[pc-1].frame
	if f.parent != nil && f.startPC == pc {
		return f.parent
	}
	return f
}
