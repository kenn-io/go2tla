package merge

import "sync"

type request struct {
	lock       sync.Mutex
	superseded bool
}

func (r *request) acquire() func() {
	r.lock.Lock()
	return r.lock.Unlock
}

type provider interface{ enqueue() bool }

//tla:process
func merge(r *request, p provider, deferred bool) {
	release := r.acquire()
	defer release()
	if deferred && r.superseded {
		return
	}
	queued := p.enqueue()
	if queued {
		r.supersede()
	}
}

func (r *request) supersede() { r.superseded = true }
