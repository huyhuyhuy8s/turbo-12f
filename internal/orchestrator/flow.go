package orchestrator

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/huyle-gradion/turbo-12f/internal/project"
	"github.com/huyle-gradion/turbo-12f/internal/record"
)

const QA = "qa"

const EvFlowChosen = "flow-chosen"

type Flow struct {
	Name   string
	Steps  []string
	Owners map[string]string
}

const (
	ProductOwner = "Product Owner"
	TechLead     = "Tech Lead"
	Developer    = "Developer"
	QATester     = "QA"
	DevOps       = "DevOps"
)

var (
	Team = Flow{Name: "team", Steps: []string{Analyze, Engineer, QA, Policy, Merge, DeployDryRun}, Owners: map[string]string{
		Analyze: TechLead, Engineer: Developer, QA: QATester, Policy: DevOps, Merge: DevOps, DeployDryRun: DevOps,
	}}

	Flows = []Flow{Team}
)

func FlowNamed(name string) (Flow, error) {
	for _, f := range Flows {
		if f.Name == cmp.Or(name, Flows[0].Name) {
			return f, nil
		}
	}
	return Flow{}, fmt.Errorf("no flow %q; the flows are %v", name, project.FlowNames)
}

func FlowOf(events []record.Event) Flow {
	for _, e := range slices.Backward(events) {
		if e.Type == EvFlowChosen {
			name, _ := e.Detail["flow"].(string)
			if f, err := FlowNamed(name); err == nil {
				return f
			}
		}
	}
	return Team
}

func ChooseFlow(h record.Home, req, name string) (Flow, error) {
	events, err := h.Events(req)
	if err != nil {
		return Flow{}, err
	}
	if slices.ContainsFunc(events, func(e record.Event) bool { return e.Type == EvFlowChosen }) {
		return FlowOf(events), nil
	}
	f, err := FlowNamed(name)
	if err != nil {
		return Flow{}, err
	}
	_, err = h.Append(req, record.Event{Type: EvFlowChosen, Detail: map[string]any{"flow": f.Name, "steps": f.Steps}})
	return f, err
}

func (f Flow) Index(step string) int { return slices.Index(f.Steps, step) }

func (f Flow) Review() string { return f.Steps[f.Index(Policy)-1] }

func (f Flow) SendBackTarget(e record.Event) string {
	to, _ := e.Detail["to"].(string)
	to = cmp.Or(e.Step, to)
	if f.Index(to) >= 0 {
		return to
	}
	return Engineer
}
