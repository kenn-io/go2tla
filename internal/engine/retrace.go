package engine

import (
	"context"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/telemetry"
)

// retraceLimit bounds what the text of a counterexample may cost. The steps the
// checker did not get to then name no line, and the text says so.
const retraceLimit = 5 * time.Second

// retrace asks the checker which instructions each step of a counterexample
// ran, by the number of the state after it. The answer is only for the text of
// the steps, which names no line of Go for a step that has none, so a run that
// fails leaves the result as it is.
func retrace(ctx context.Context, p *extract.Program, actions []string, states []map[string]string) map[int][]extract.Ran {
	ctx, span := telemetry.Start(ctx, "go2tla.retrace")
	defer span.End()
	ctx, cancel := context.WithTimeout(ctx, retraceLimit)
	defer cancel()
	bin, err := checker(ctx)
	if err != nil {
		return nil
	}
	steps := map[int][]extract.Ran{}
	// A step the checker finds no way through ends the search. The steps after it
	// are then asked for on their own.
	for from := 1; from < len(states); {
		source := p.Replay(actions, states, from, len(states))
		if source == "" {
			break
		}
		printed, ok := replayed(ctx, bin, source, p.Data)
		if !ok {
			break
		}
		from = max(from, extract.Replayed(printed, steps)+1) + 1
	}
	return steps
}

// replayed runs a module of Replay and gives what the checker printed, also where
// it failed or had no more time: the lines it had come to by then are good.
func replayed(ctx context.Context, bin, source string, data func() string) (printed []byte, ok bool) {
	if ctx.Err() != nil {
		return nil, false
	}
	var files modelFiles
	defer files.remove()
	if err := files.create("go2tla-steps-", "", companionModule{name: extract.DataModule + ".tla", source: data}); err != nil {
		return nil, false
	}
	root, cfg, err := files.writeFlow(source, []byte(extract.ReplayConfig))
	if err != nil {
		return nil, false
	}
	return invokeChecker(ctx, bin, "-json", "-config", cfg, root).stdout, true
}
