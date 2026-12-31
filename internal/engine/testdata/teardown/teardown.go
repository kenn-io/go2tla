package teardown

// admission tracks launches that are still starting so teardown can wait.
type admission interface {
	claim() error
	release()
	stopLaunches()
	resume()
}

type workspace interface {
	start()
	stopAll()
	remove()
}

// launch starts an agent unless teardown has already stopped launches.
func launch(w workspace, a admission) {
	if err := a.claim(); err != nil {
		return
	}
	defer a.release()
	w.start()
}

// teardown refuses new launches, waits for claimed ones, then removes the
// workspace after stopping everything that runs in it.
func teardown(w workspace, a admission) {
	a.stopLaunches()
	defer a.resume()
	w.stopAll()
	w.remove()
}
