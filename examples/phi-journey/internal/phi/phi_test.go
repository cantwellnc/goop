package phi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"testing"
)

func TestStringNeverLeaks(t *testing.T) {
	const secret = "Patient/jane-doe"
	s := New(secret)
	exported := struct{ Ref String }{s}
	unexported := struct{ ref String }{s}

	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	log.Info("x", "direct", s, "nested", exported, "hidden", unexported)

	marshaled, err := json.Marshal(exported)
	if err != nil {
		t.Fatal(err)
	}

	outputs := []string{
		logs.String(),
		string(marshaled),
		fmt.Sprint(s, &s, exported, unexported, &unexported),
		fmt.Sprintf("%s %q %x %v %+v %#v", s, s, s, exported, unexported, unexported),
		fmt.Errorf("lookup failed: %v", s).Error(),
	}
	for _, out := range outputs {
		if strings.Contains(out, "jane") || strings.Contains(out, fmt.Sprintf("%x", secret)) {
			t.Errorf("value leaked: %s", out)
		}
	}
	if s.Reveal() != secret {
		t.Errorf("Reveal() = %q", s.Reveal())
	}
}

func TestPseudonymIsStableAndKeyed(t *testing.T) {
	a, b := NewPseudonymizer([]byte("key-a")), NewPseudonymizer([]byte("key-b"))
	if a.Token("p1") != a.Token("p1") {
		t.Error("token not stable")
	}
	if a.Token("p1") == a.Token("p2") || a.Token("p1") == b.Token("p1") {
		t.Error("token must depend on both value and key")
	}
}
