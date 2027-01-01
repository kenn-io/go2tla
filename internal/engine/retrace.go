package engine

import (
	"context"
	"fmt"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/telemetry"
)

// retraceLimit bounds the run of the checker that finds the Go lines of a
// counterexample. The steps it did not get through by then name no line, and the
// text says so. The time to write the module and to read the answer comes on top.
const retraceLimit = 5 * time.Second

// retrace asks the checker which instructions each step of a counterexample may
// have run, by the number of the state after it. The answer is only for the text
// of the steps, which names no line of Go for a step that has none, so a run that
// fails leaves the result as it is. why then says what went wrong.
func retrace(ctx context.Context, bin string, p *extract.Program, actions []string, states []map[string]string) (steps map[int][]extract.Ran, why string) {
	ctx, span := telemetry.Start(ctx, "go2tla.retrace")
	defer span.End()
	source := p.Replay(actions, states)
	if source == "" {
		return nil, ""
	}
	var files modelFiles
	defer files.remove()
	if err := files.create("go2tla-steps-", "", companionModule{name: extract.DataModule + ".tla", source: p.Data}); err != nil {
		return nil, oneLine(err.Error())
	}
	root, cfg, err := files.writeFlow(source, []byte(extract.ReplayConfig))
	if err != nil {
		return nil, oneLine(err.Error())
	}
	// What it printed is good also where it failed or had no more time.
	// Replayed reads the lines in the order of one worker.
	limited, cancel := context.WithTimeout(ctx, retraceLimit)
	defer cancel()
	out := invokeChecker(limited, bin, "-json", "-workers", "1", "-config", cfg, root)
	switch {
	case ctx.Err() != nil:
		why = "the check was ended: " + ctx.Err().Error()
	case limited.Err() != nil:
		why = fmt.Sprintf("the checker had %v for it", retraceLimit)
	case out.err != nil:
		why = "the checker stopped: " + oneLine(out.err.Error())
	}
	return extract.Replayed(out.stdout, out.err == nil), why
}
