package capacity

import (
	"context"
	"os/exec"

	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"github.com/vrooli/vrooli/packages/capacity/kinds"
)

// KindView is a ready-made kind as this computer can run it.
type KindView struct {
	ID       string                `json:"id"`
	Name     string                `json:"name"`
	Icon     string                `json:"icon"`
	Takes    string                `json:"takes"`
	Gives    string                `json:"gives"`
	AlwaysOn bool                  `json:"alwaysOn,omitempty"`
	Typed    bool                  `json:"typed,omitempty"`
	Need     sharedcapacity.Demand `json:"need"`
	Seconds  float64               `json:"seconds"`
	Inputs   []KindInput           `json:"inputs,omitempty"`
	// Missing says what to install first. Empty when it is ready.
	Missing string `json:"missing,omitempty"`
}

// KindInput is one input with the choices this computer has for it.
type KindInput struct {
	ID       string       `json:"id"`
	Label    string       `json:"label"`
	Type     string       `json:"type"`
	Required bool         `json:"required,omitempty"`
	Default  string       `json:"default,omitempty"`
	Choices  []KindChoice `json:"choices,omitempty"`
}

// KindChoice is one choice and what it needs.
type KindChoice struct {
	ID   string                `json:"id"`
	Name string                `json:"name"`
	Need sharedcapacity.Demand `json:"need"`
}

// Kinds lists the ready-made kinds of work on this computer.
func (s Service) Kinds(context.Context) ([]KindView, error) {
	var out []KindView
	for _, kind := range kinds.All() {
		view := KindView{
			ID: kind.ID, Name: kind.Name, Icon: kind.Icon, Takes: kind.Takes, Gives: kind.Gives, AlwaysOn: kind.AlwaysOn, Typed: kind.Typed,
			Need: kind.Guess.Demand(), Seconds: kind.Guess.Expected().Seconds(),
		}
		if program := kind.Requires.Program; program != "" {
			if _, err := exec.LookPath(program); err != nil {
				view.Missing = kind.Requires.Install
			}
		}
		for _, input := range kind.Inputs {
			shown := KindInput{ID: input.ID, Label: input.Label, Type: input.Type, Required: input.Required, Default: input.Default}
			if input.Type == kinds.InputChoice {
				choices, err := (kinds.ModelForge{}).List(input.From)
				if err != nil {
					return nil, err
				}
				for _, choice := range choices {
					shown.Choices = append(shown.Choices, KindChoice{ID: choice.ID, Name: choice.Name, Need: choice.Need})
				}
			}
			view.Inputs = append(view.Inputs, shown)
		}
		out = append(out, view)
	}
	return out, nil
}
