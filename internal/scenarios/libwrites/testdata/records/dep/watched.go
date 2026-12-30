package dep

// Watched has a field that a contract reads, and no Go code outside does.
type Watched struct{ Level int }

func (w *Watched) Raise() { w.Level++ }
func (w *Watched) Look()  { _ = w.Level }

// LevelOf reads the field.
func LevelOf(w *Watched) int { return w.Level }

// KeptWatched keeps one.
type KeptWatched struct{ at *Watched }

func KeepWatched(w *Watched) *KeptWatched { return &KeptWatched{w} }
func (k *KeptWatched) Raise()             { k.at.Level++ }

// Shut has a private field, so a model holds it whole.
type Shut struct{ level int }

func (s *Shut) Raise() { s.level++ }

// ShutLevel reads the field.
func ShutLevel(s *Shut) int { return s.level }
