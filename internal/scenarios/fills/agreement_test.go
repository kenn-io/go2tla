package fills

import (
	"encoding/json"
	"fmt"
	"testing"

	"go.kenn.io/go2tla/internal/scenariotest"
)

func TestDecoderLocalsAgreeWithGo(t *testing.T) {
	scenariotest.AsGo(t, fresh, map[string]func(*store){
		"a fresh slice each turn leaves the previous array alone": func(s *store) {
			s.names = []string{"old"}
			for range 2 {
				var names []string
				_ = json.Unmarshal([]byte(`["new"]`), &names)
				if len(names) > 0 {
					names[0] = "changed"
				}
				names = s.names
				names[0] += "!"
			}
			s.n = len(s.names[0])
		},
		"clearing a decoded any leaves its copy and input intact": func(s *store) {
			var value any
			_ = json.Unmarshal(s.data, &value)
			saved := value
			wasNil := value == nil
			value = nil
			if (saved == nil) == wasNil && value == nil {
				s.n = int(s.data[0]) + int(s.data[1])
			}
		},
	}, func(s *store) string {
		return fmt.Sprintf(`Box["n"] = %d`, s.n)
	})
}
