package profiling

import (
	"bytes"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/google/pprof/profile"
)

// FlameGraphNode is a single call site. Value is inclusive nanoseconds, Self
// is the weight of samples whose innermost known frame ended at this site.
type FlameGraphNode struct {
	Name     string            `json:"name"`
	File     string            `json:"file,omitempty"`
	Line     int64             `json:"line,omitempty"`
	Value    int64             `json:"value"`
	Self     int64             `json:"self"`
	Samples  int64             `json:"samples"`
	Children []*FlameGraphNode `json:"children,omitempty"`
}

type FlameGraph struct {
	Root        *FlameGraphNode `json:"root"`
	TotalTime   int64           `json:"total_time"`
	SampleCount int64           `json:"sample_count"`
}

// GenerateFlameGraph is for offline, whole-process profiles.
func GenerateFlameGraph(data []byte) (*FlameGraph, error) {
	return graph(data, "")
}

// RequestFlameGraph excludes other traffic, sampler overhead and unlabelled
// background work. Never substitute process samples for a missing request.
func RequestFlameGraph(data []byte, id string) (*FlameGraph, error) {
	if id == "" {
		return nil, fmt.Errorf("missing request ID")
	}
	return graph(data, id)
}

func graph(data []byte, id string) (*FlameGraph, error) {
	p, err := profile.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("read CPU profile: %w", err)
	}
	cpu, count := -1, -1
	for i, t := range p.SampleType {
		if t.Type == "cpu" && t.Unit == "nanoseconds" {
			cpu = i
		}
		if t.Type == "samples" && t.Unit == "count" {
			count = i
		}
	}
	if cpu < 0 {
		return nil, fmt.Errorf("missing CPU nanoseconds")
	}
	root := &FlameGraphNode{Name: "root"}
	type edge struct {
		parent   *FlameGraphNode
		function string
		file     string
		line     int64
	}
	indexes := make(map[edge]*FlameGraphNode)
	for _, sample := range p.Sample {
		if id != "" {
			labels := sample.Label["govisual.request"]
			if len(labels) != 1 || labels[0] != id {
				continue
			}
		}
		if cpu >= len(sample.Value) || sample.Value[cpu] <= 0 {
			continue
		}
		value, n := sample.Value[cpu], int64(1)
		if count >= 0 && count < len(sample.Value) && sample.Value[count] > 0 {
			n = sample.Value[count]
		}
		parent := root
		add := func(name, file string, line int64) {
			k := edge{parent, name, file, line}
			node := indexes[k]
			if node == nil {
				node = &FlameGraphNode{Name: name, File: file, Line: line}
				indexes[k] = node
				parent.Children = append(parent.Children, node)
			}
			node.Value += value
			node.Samples += n
			parent = node
		}
		for i := len(sample.Location) - 1; i >= 0; i-- {
			lines := sample.Location[i].Line
			for j := len(lines) - 1; j >= 0; j-- {
				l := lines[j]
				if l.Function == nil || l.Function.Name == "" {
					continue
				}
				file := l.Function.Filename
				if file != "" {
					file = filepath.Base(strings.ReplaceAll(file, "\\", "/"))
				}
				// Preserve receiver names and package identities. Shorten in the UI only.
				add(l.Function.Name, file, l.Line)
			}
		}
		if parent == root {
			add("Unknown frame", "", 0)
		}
		parent.Self += value
		root.Samples += n
		root.Value += value
	}
	return &FlameGraph{Root: root, TotalTime: root.Value, SampleCount: root.Samples}, nil
}

// GetHotSpots identifies the hottest code paths
func (fg *FlameGraph) GetHotSpots(threshold float64) []HotSpot {
	if fg.TotalTime == 0 {
		return nil
	}

	hotspots := make([]HotSpot, 0)
	findHotSpots(fg.Root, nil, fg.TotalTime, threshold, &hotspots)

	// Sort by percentage descending
	sort.Slice(hotspots, func(i, j int) bool {
		return hotspots[i].Percentage > hotspots[j].Percentage
	})

	// Return top 10
	if len(hotspots) > 10 {
		hotspots = hotspots[:10]
	}

	return hotspots
}

// HotSpot represents a performance hot spot
type HotSpot struct {
	Path       []string `json:"path"`
	Name       string   `json:"name"`
	Time       int64    `json:"time"`
	Percentage float64  `json:"percentage"`
}

// findHotSpots recursively finds hot spots in the flame graph
func findHotSpots(node *FlameGraphNode, path []string, totalTime int64, threshold float64, hotspots *[]HotSpot) {
	if node.Value == 0 {
		return
	}

	percentage := float64(node.Value) / float64(totalTime) * 100

	// Add current path
	currentPath := append(append([]string(nil), path...), node.Name)

	// Check if this node is a hotspot
	if percentage >= threshold && node.Name != "root" {
		*hotspots = append(*hotspots, HotSpot{
			Path:       currentPath,
			Name:       node.Name,
			Time:       node.Value,
			Percentage: percentage,
		})
	}

	// Recurse to children
	for _, child := range node.Children {
		findHotSpots(child, currentPath, totalTime, threshold, hotspots)
	}
}

// ConvertToD3Format converts the flame graph to D3.js compatible format
func (fg *FlameGraph) ConvertToD3Format() map[string]interface{} {
	return convertNodeToD3(fg.Root, fg.TotalTime)
}

// convertNodeToD3 converts a node to D3.js format
func convertNodeToD3(node *FlameGraphNode, totalTime int64) map[string]interface{} {
	d3Node := map[string]interface{}{
		"name":  node.Name,
		"value": node.Value,
		"self":  node.Self, "samples": node.Samples,
	}

	if node.File != "" {
		d3Node["file"] = node.File
		d3Node["line"] = node.Line
	}
	if totalTime > 0 {
		d3Node["percentage"] = fmt.Sprintf("%.2f%%", float64(node.Value)/float64(totalTime)*100)
	}

	if len(node.Children) > 0 {
		children := make([]map[string]interface{}, len(node.Children))
		for i, child := range node.Children {
			children[i] = convertNodeToD3(child, totalTime)
		}
		d3Node["children"] = children
	}

	return d3Node
}

// GenerateTextFlameGraph generates a text-based flame graph (folded stack format)
func (fg *FlameGraph) GenerateTextFlameGraph() string {
	var buf bytes.Buffer
	generateTextNode(&buf, fg.Root, []string{})
	return buf.String()
}

// generateTextNode recursively generates text representation
func generateTextNode(buf *bytes.Buffer, node *FlameGraphNode, stack []string) {
	if node.Name != "root" {
		stack = append(stack, node.Name)
	}

	// Write current stack with value
	if len(stack) > 0 && node.Self > 0 {
		fmt.Fprintf(buf, "%s %d\n", strings.Join(stack, ";"), node.Self)
	}

	// Process children
	for _, child := range node.Children {
		generateTextNode(buf, child, stack)
	}
}
