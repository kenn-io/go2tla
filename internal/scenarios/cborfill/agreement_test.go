package cborfill

import (
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestCBORCopiesAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"clearing a decoded any keeps its copy": func(s *store) {
			var value any
			_ = decoder.Unmarshal(s.data, &value)
			saved := value
			wasNil := value == nil
			value = nil
			if (saved == nil) == wasNil && value == nil {
				s.n = int(s.data[0])
			}
		},
		"replacing a decoded map leaves the previous map alone": func(s *store) {
			var raw map[string][]byte
			_ = decoder.Unmarshal(s.data, &raw)
			saved := raw
			if raw != nil {
				raw["old"] = s.data
			}
			raw = map[string][]byte{"new": s.data}
			if saved == nil {
				s.n = int(raw["new"][0])
			} else {
				s.n = int(saved["old"][0])
			}
		},
		"forwarding through any leaves the input alone": func(s *store) {
			data := s.data
			var raw map[uint64]any
			_ = decodeCBOR(data, &raw)
			s.n = int(data[0])
			data[0]++
			s.n += int(s.data[0])
		},
	}, func(s *store) string {
		return fmt.Sprintf(`Box["n"] = %d`, s.n)
	})
}
