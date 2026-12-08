package view

import (
	"encoding/json"
	"strings"
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/theme"
)

// InteractionDrafts keeps the values the user typed into elicitation cards,
// keyed by interaction and field. The card is rebuilt as the projection
// changes, so the signals must outlive it; the model owns one drafts set.
type InteractionDrafts struct {
	mu   sync.Mutex
	text map[core.InteractionID]map[string]*ui.Signal[string]
}

func NewInteractionDrafts() *InteractionDrafts {
	return &InteractionDrafts{text: map[core.InteractionID]map[string]*ui.Signal[string]{}}
}

func (d *InteractionDrafts) field(id core.InteractionID, name, initial string) *ui.Signal[string] {
	d.mu.Lock()
	defer d.mu.Unlock()
	fields, ok := d.text[id]
	if !ok {
		fields = map[string]*ui.Signal[string]{}
		d.text[id] = fields
	}
	if value, ok := fields[name]; ok {
		return value
	}
	value := ui.NewSignal(initial)
	fields[name] = value
	return value
}

func (d *InteractionDrafts) values(id core.InteractionID) map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]string{}
	for name, value := range d.text[id] {
		out[name] = value.Peek()
	}
	return out
}

// Complete reports whether every required field has a value. Reading the
// fields' signals, it is meant for a binding such as a submit button.
func (d *InteractionDrafts) Complete(id core.InteractionID, fields []core.ElicitationField) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	values := d.text[id]
	for _, field := range fields {
		if !field.Required {
			continue
		}
		value := ""
		if sig := values[field.Name]; sig != nil {
			value = sig.Get()
		}
		if strings.TrimSpace(value) == "" {
			return false
		}
	}
	return true
}

func (d *InteractionDrafts) Clear(id core.InteractionID) {
	d.mu.Lock()
	delete(d.text, id)
	d.mu.Unlock()
}

// elicitationCard draws an MCP server's request. The fields come from the
// server's schema (the common subset); the answer goes back as an
// ElicitationResponse.
func elicitationCard(in core.Interaction, onRespond func(core.InteractionID, core.Response), drafts *InteractionDrafts) {
	t := theme.T()
	var req core.ElicitationRequest
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		comp.Text(comp.TextProps{Text: locales.ConvBadQuestion(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		return
	}
	if drafts == nil {
		drafts = NewInteractionDrafts()
	}
	if req.Message != "" {
		comp.Text(comp.TextProps{Text: req.Message, Style: t.Text.Body, Color: t.Color.Fg.Default})
	}
	comp.Text(comp.TextProps{Text: locales.ConvElicitationHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	for _, field := range req.Fields {
		label := field.Title
		if label == "" {
			label = field.Name
		}
		if field.Required {
			label += " *"
		}
		value := drafts.field(in.ID, field.Name, field.Default)
		ui.Column().Style(s.Gap(t.Space.Px2)).Children(func() {
			comp.Text(comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			if field.Kind == "enum" && len(field.Options) > 0 {
				options := make([]comp.Option[string], 0, len(field.Options))
				for _, option := range field.Options {
					options = append(options, comp.Option[string]{Value: option, Label: option})
				}
				comp.Select(comp.SelectProps[string]{
					Selected: value, Options: options, Placeholder: field.Hint, A11yName: label,
				})
				return
			}
			if field.Kind == "boolean" {
				comp.Select(comp.SelectProps[string]{
					Selected: value,
					Options: []comp.Option[string]{
						{Value: "true", Label: locales.ConvElicitationYes()},
						{Value: "false", Label: locales.ConvElicitationNo()},
					},
					A11yName: label,
				})
				return
			}
			comp.Input(comp.InputProps{Value: value, Placeholder: field.Hint, A11yName: label})
		})
	}
	ui.Row().Style(s.Gap(t.Space.Px6)).Children(func() {
		decline := comp.Button(comp.ButtonProps{Label: locales.ConvReject(), Variant: comp.Secondary, Size: comp.SizeSM})
		decline.OnClick(func() {
			if onRespond != nil {
				raw, _ := json.Marshal(core.ElicitationResponse{Action: "decline"})
				onRespond(in.ID, core.Response{Answered: true, Data: raw})
				drafts.Clear(in.ID)
			}
		})
		submit := comp.Button(comp.ButtonProps{
			Label: locales.ConvSubmit(), Variant: comp.Primary, Size: comp.SizeSM,
		})
		submit.Disabled(func() bool { return !drafts.Complete(in.ID, req.Fields) })
		submit.OnClick(func() {
			if onRespond != nil {
				raw, _ := json.Marshal(core.ElicitationResponse{Action: "accept", Content: drafts.values(in.ID)})
				onRespond(in.ID, core.Response{Answered: true, Data: raw})
				drafts.Clear(in.ID)
			}
		})
	})
}
