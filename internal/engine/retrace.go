package engine

import (
	"context"

	"go.kenn.io/go2tla/internal/extract"
	"go.kenn.io/go2tla/internal/telemetry"
)

// retrace asks the checker which instructions each step of a counterexample
// ran, by the number of the state after it. The answer is only for the text of
// the steps, which names no line of Go for a step that has none, so a run that
// fails leaves the result as it is.
func retrace(ctx context.Context, p *extract.Program, actions []string, states []map[string]string) map[int][]extract.Ran {
	source := p.Replay(actions, states)
	if source == "" {
		return nil
	}
	ctx, span := telemetry.Start(ctx, "go2tla.retrace")
	defer span.End()
	bin, err := checker(ctx)
	if err != nil {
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
	out := invokeChecker(ctx, bin, "-json", "-config", cfg, root)
	return extract.Replayed(out.stdout)
}
