package profiling

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/pprof/profile"
)

func labeledProfile(t *testing.T, cpuType string) []byte {
	t.Helper()
	a := &profile.Function{ID: 1, Name: "example.org/shop.(*Cart).Charge", Filename: "/private/location/cart.go"}
	b := &profile.Function{ID: 2, Name: "example.org/shop.discount", Filename: "discount.go"}
	c := &profile.Function{ID: 3, Name: "math.Round", Filename: "round.go"}
	parent := &profile.Location{ID: 1, Line: []profile.Line{{Function: a, Line: 18}}}
	inlined := &profile.Location{ID: 2, Line: []profile.Line{{Function: c, Line: 10}, {Function: b, Line: 30}}}
	sample := func(id string, ns, n int64, locations ...*profile.Location) *profile.Sample {
		s := &profile.Sample{Location: locations, Value: []int64{ns, n}}
		if id != "" {
			s.Label = map[string][]string{"govisual.request": {id}}
		}
		return s
	}
	p := profile.Profile{
		SampleType: []*profile.ValueType{{Type: cpuType, Unit: "nanoseconds"}, {Type: "samples", Unit: "count"}},
		Function:   []*profile.Function{a, b, c}, Location: []*profile.Location{parent, inlined},
		Sample: []*profile.Sample{sample("A", 20, 2, parent), sample("A", 30, 3, inlined, parent), sample("B", 80, 8, inlined, parent), sample("", 10, 1, parent)}}
	var data bytes.Buffer
	if err := p.Write(&data); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}

func TestRequestFlameGraphAttribution(t *testing.T) {
	data := labeledProfile(t, "cpu")
	g, err := RequestFlameGraph(data, "A")
	if err != nil {
		t.Fatal(err)
	}
	if g.SampleCount != 5 || g.TotalTime != 50 || g.Root.Value != 50 || len(g.Root.Children) != 1 || g.Root.Self != 0 {
		t.Fatal(g)
	}
	n := g.Root.Children[0]
	if n.Name != "example.org/shop.(*Cart).Charge" || n.File != "cart.go" || n.Line != 18 || n.Value != 50 || n.Self != 20 || n.Samples != 5 {
		t.Fatal(n)
	}
	inner := n.Children[0]
	if inner.Name != "example.org/shop.discount" || inner.Self != 0 || inner.Children[0].Name != "math.Round" || inner.Children[0].Self != 30 {
		t.Fatal(inner)
	}
	if got := g.GenerateTextFlameGraph(); !strings.HasSuffix(got, ";math.Round 30\n") || !strings.Contains(got, ".Charge 20\n") {
		t.Fatal(got)
	}
	if whole, err := GenerateFlameGraph(data); err != nil || whole.TotalTime != 140 {
		t.Fatal(whole, err)
	}
	if none, err := RequestFlameGraph(data, "C"); err != nil || none.Root.Value != 0 || none.SampleCount != 0 {
		t.Fatal(none, err)
	}
	if _, err := RequestFlameGraph(data, ""); err == nil {
		t.Fatal("missing id should fail closed")
	}
	if _, err := RequestFlameGraph(labeledProfile(t, "alloc"), "A"); err == nil {
		t.Fatal("non CPU profile")
	}
}
