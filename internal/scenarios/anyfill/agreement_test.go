package anyfill

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestDecoderTargetsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"config through any leaves the other object alone": func(s *store) {
			s.other.Size = 7
			alias := s.conf
			_ = loose([]byte(`{"Port":1}`), alias)
			alias.Port = 9
		},
		"other through the same parameter leaves config alone": func(s *store) {
			alias := s.other
			_ = loose([]byte(`{"Size":2}`), alias)
			alias.Size = 8
		},
		"a typed nil forwarded twice reaches neither object": func(s *store) {
			s.other.Size = 3
			var dst *config
			_ = strict([]byte(`{"Port":1}`), dst)
		},
	}, func(s *store) string {
		return fmt.Sprintf(`goHeap[Box["conf"]]["Port"] = %d /\ goHeap[Box["other"]]["Size"] = %d`, s.conf.Port, s.other.Size)
	})
}
