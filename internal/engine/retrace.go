package engine

import (
	"context"
	"time"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/telemetry"
)

// retraceLimit bounds what the text of a counterexample may cost. The steps the
// checker did not get through by then name no line, and the text says so.
const retraceLimit = 5 * time.Second

// retrace asks the checker which instructions each step of a counterexample may
// have run, by the number of the state after it. The answer is only for the text
// of the steps, which names no line of Go for a step that has none, so a run that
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
	source := p.Replay(actions, states)
	if source == "" {
		return nil
	}
	var files modelFiles
	defer files.remove()
	if err := files.create("go2tla-steps-", "", companionModule{name: extract.DataModule + ".tla", source: p.Data}); err != nil {
		return nil
	}
	root, cfg, err := files.writeFlow(source, []byte(extract.ReplayConfig))
	if err != nil {
		return nil
	}
	// What it printed is good also where it failed or had no more time.
	out := invokeChecker(ctx, bin, "-json", "-config", cfg, root)
	return extract.Replayed(out.stdout, out.err == nil)
}
