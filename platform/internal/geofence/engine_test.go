package geofence

import "testing"

func TestEvalTransition(t *testing.T) {
	// First check outside -> no alarm
	act, next := EvalTransition(false, false, false, "both")
	if act != ActionNone || next {
		t.Fatalf("expected none/false, got %s/%v", act, next)
	}

	// First check inside with rule "enter" -> triggers enter
	act, next = EvalTransition(false, false, true, "enter")
	if act != ActionEnter || !next {
		t.Fatalf("expected enter/true, got %s/%v", act, next)
	}

	// Still inside -> no duplicate alarm
	act, next = EvalTransition(true, true, true, "both")
	if act != ActionNone || !next {
		t.Fatalf("expected none/true, got %s/%v", act, next)
	}

	// Inside -> outside with rule "both" -> triggers exit
	act, next = EvalTransition(true, true, false, "both")
	if act != ActionExit || next {
		t.Fatalf("expected exit/false, got %s/%v", act, next)
	}

	// Inside -> outside with rule "enter" -> ignored
	act, next = EvalTransition(true, true, false, "enter")
	if act != ActionNone || next {
		t.Fatalf("expected none/false, got %s/%v", act, next)
	}
}
