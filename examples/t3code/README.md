# Races in Forge's T3 Code agent type

Forge can launch a T3 Code thread in a workspace checkout and show its chat panel through a proxy. These checks read Forge's Go code at two revisions of the `feat/t3-code-agent-type` branch, the first cut (`3bb14ff64`) and the fix (`60f203bc8`), and ask Everystate whether two requests running at the same time can break a rule. Point `FORGE_DIR` at a Forge clone that has both commits:

```sh
FORGE_DIR=/absolute/path/to/forge \
  mise x 'github:mattzcarey/everystate@0.4.14' -- go test -count=1 -v ./examples/t3code
```

| Question | Actors and Go functions | `3bb14ff64` | `60f203bc8` |
| --- | --- | --- | --- |
| Can a T3 agent keep running after workspace deletion removes its checkout? | Launcher: the launch function. Deleter: `runWorkspaceDeletion`. | Fails: deletion never stopped T3 threads. Stopping recorded threads alone still fails, because T3 can accept the launch before Forge records it. | Passes: each launch takes the runtime manager's launch admission, and deletion waits for admitted launches before it stops every recorded thread. |
| Does an embed request wait on another request's network call to T3? | Two callers of the session function every proxied request calls. | Fails: the client lock was held while the cached session was revalidated over the network. | Passes: a session cached for the same running server is returned after a file-only check. |
| Do two overlapping launch requests for one workspace create two T3 threads? | Two callers of `launchT3CodeWorkspaceSession`. | Fails. | Passes: overlapping identical launches share one. |
| Can stopping a session while its launch is in flight leave an agent no session tracks? | Launcher: `launchT3CodeThread`. Stopper: `stopWorkspaceRuntimeSession`. | `626565156` records the session before launching. Fails: Stop can forget the row just before T3 starts the thread. | `6c6576bde` passes: the launch holds the workspace runtime lock Stop takes, and a control without the lock fails. |
| Can a launch carrying its opening prompt and a request submitting that prompt deliver it twice? | Launcher: `launchT3CodeThread` at `076135074`. Submitter: the T3 Code path of `SubmitInitialMessageService`. | `076135074` fails: the launch makes the session visible before it reserves the prompt, so the request reserves and sends it too. | Reserving before recording passes, and so does the request taking the workspace runtime lock; `076135074` is the control. [Check](initial_prompt_test.go) |
| Is a prompt whose t3 executable vanished between `t3 thread show` and `t3 thread send` reported as unsent? | Prompter: the delivery steps and their caller's reading of the error. Remover: deletes the executable. | `076135074` fails: the send never started, but its error marks the prompt uncertain. | Treating a missing executable from the send as unsent passes; `076135074` is the control. [Check](initial_prompt_test.go) |

The deletion contracts assume T3 refuses a checkout that is already gone, and the model starts after the launcher has passed the workspace ready check. The session-lock check assumes the cached cookie is valid. The fixed deletion and session checks each have a control that fails, so their pass depends on the fix. The shared-launch contract encodes how `singleflight.Group` joins a launch in flight; the check shows Forge starts a thread only inside that shared launch. [Deletion and launch checks](t3code_test.go) · [Session check](session_test.go)
