package middleware

import "testing"

func TestNestedTraces(t *testing.T) {
	rt := NewRequestTracer("req-1")

	rt.StartTrace("outer", "middleware", nil)
	rt.StartTrace("inner", "handler", nil)
	rt.StartTrace("innermost", "custom", nil)
	rt.EndTrace(nil)
	rt.EndTrace(nil)
	rt.EndTrace(nil)

	traces := rt.GetTraces()
	if len(traces) != 1 {
		t.Fatalf("expected 1 root trace, got %d", len(traces))
	}

	outer := traces[0]
	if outer.Name != "outer" || outer.Status != "completed" {
		t.Fatalf("root trace = %q (%s), want outer (completed)", outer.Name, outer.Status)
	}
	if len(outer.Children) != 1 || outer.Children[0].Name != "inner" {
		t.Fatalf("outer children = %+v, want [inner]", outer.Children)
	}

	inner := outer.Children[0]
	if inner.Status != "completed" {
		t.Fatalf("inner status = %s, want completed", inner.Status)
	}
	if len(inner.Children) != 1 || inner.Children[0].Name != "innermost" {
		t.Fatalf("inner children = %+v, want [innermost]", inner.Children)
	}
}

func TestNestedTraceSiblings(t *testing.T) {
	rt := NewRequestTracer("req-2")

	rt.StartTrace("root", "handler", nil)
	rt.StartTrace("step 1", "custom", nil)
	rt.EndTrace(nil)
	rt.StartTrace("step 2", "custom", nil)
	rt.EndTrace(nil)
	rt.EndTrace(nil)

	traces := rt.GetTraces()
	if len(traces) != 1 {
		t.Fatalf("expected 1 root trace, got %d", len(traces))
	}
	root := traces[0]
	if root.Status != "completed" {
		t.Fatalf("root status = %s, want completed", root.Status)
	}
	if len(root.Children) != 2 {
		t.Fatalf("expected 2 children, got %d", len(root.Children))
	}
	if root.Children[0].Name != "step 1" || root.Children[1].Name != "step 2" {
		t.Fatalf("children = [%s, %s], want [step 1, step 2]", root.Children[0].Name, root.Children[1].Name)
	}
}

func TestClosedTraceSnapshots(t *testing.T) {
	rt := NewRequestTracer("request")
	rt.StartTrace("handler", "handler", nil)
	m := rt.Branch("auth", "middleware", "main.go", 50)
	before := rt.GetTraces()[0].Children[0]
	m.BeginNext()
	late := m.Branch("goroutine", "function", "main.go", 55)
	m.EndNext()
	m.Finish(nil)
	rt.EndTrace(nil)
	rt.Complete()
	late.Finish(nil)
	late.RecordCustom("late work", nil)
	m.BeginNext()
	after := rt.GetTraces()[0].Children[0]
	if *before.NextCalls != 0 || before.Status != "running" || *after.NextCalls != 1 || after.Status != "completed" || after.NextTiming == nil {
		t.Fatal(before, after)
	}
	if g := after.Children[0]; g.Status != "unfinished" || len(g.Children) > 0 || g.EndTime.IsZero() {
		t.Fatal(g)
	}
}

func TestBoundedTrace(t *testing.T) {
	rt := NewRequestTracer("request")
	rt.StartTrace("handler", "handler", nil)
	child := rt
	for i := 1; i < maxTraceDepth; i++ {
		child = child.Branch("inner", "function", "", 0)
	}
	if child.Branch("ignored", "function", "", 0) != nil {
		t.Fatal("depth not bounded")
	}
	for range maxTraceEntries {
		rt.RecordCustom("event", nil)
	}
	root := rt.GetTraces()[0]
	if len(root.Children) != maxTraceEntries-maxTraceDepth+1 || root.Skipped != maxTraceDepth+1 {
		t.Fatal(len(root.Children), root.Skipped)
	}
}
