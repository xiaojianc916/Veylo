package view

import (
	"encoding/json"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"

	"veylo/internal/agent/core"
	"veylo/internal/locales"
	"veylo/internal/ui/comp"
	"veylo/internal/ui/theme"
)

// InteractionDrafts keeps the values the user typed into elicitation cards,
// keyed by interaction and field. The card is rebuilt every frame, so the
// strings must outlive one frame; the model owns one drafts set.
type InteractionDrafts struct {
	mu   sync.Mutex
	text map[core.InteractionID]map[string]*string
}

// NewInteractionDrafts returns an empty drafts set.
func NewInteractionDrafts() *InteractionDrafts {
	return &InteractionDrafts{text: map[core.InteractionID]map[string]*string{}}
}

// field returns a field's editable text, creating it from the default.
func (d *InteractionDrafts) field(id core.InteractionID, name, initial string) *string {
	d.mu.Lock()
	defer d.mu.Unlock()
	fields, ok := d.text[id]
	if !ok {
		fields = map[string]*string{}
		d.text[id] = fields
	}
	if value, ok := fields[name]; ok {
		return value
	}
	value := initial
	fields[name] = &value
	return &value
}

// values snapshots one interaction's answers.
func (d *InteractionDrafts) values(id core.InteractionID) map[string]string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := map[string]string{}
	for name, value := range d.text[id] {
		out[name] = *value
	}
	return out
}

// Complete reports whether every required field has text.
func (d *InteractionDrafts) Complete(id core.InteractionID, fields []core.ElicitationField) bool {
	values := d.values(id)
	for _, field := range fields {
		if field.Required && strings.TrimSpace(values[field.Name]) == "" {
			return false
		}
	}
	return true
}

// Clear forgets one interaction's answers after it is resolved.
func (d *InteractionDrafts) Clear(id core.InteractionID) {
	d.mu.Lock()
	delete(d.text, id)
	d.mu.Unlock()
}

// elicitationCard draws an MCP server's request. The fields come from the
// server's schema (the common subset); the answer goes back as an
// ElicitationResponse.
func elicitationCard(c *ui.Context, in core.Interaction, onRespond func(core.InteractionID, core.Response), drafts *InteractionDrafts) {
	t := theme.T(c)
	var req core.ElicitationRequest
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		comp.Text(c, comp.TextProps{Text: locales.ConvBadQuestion(), Style: t.Text.Caption, Color: t.Color.Danger.Fg})
		return
	}
	if drafts == nil {
		drafts = NewInteractionDrafts()
	}
	if req.Message != "" {
		comp.Text(c, comp.TextProps{Text: req.Message, Style: t.Text.Body, Color: t.Color.Fg.Default})
	}
	comp.Text(c, comp.TextProps{Text: locales.ConvElicitationHint(), Style: t.Text.Caption, Color: t.Color.Fg.Subtle})
	for _, field := range req.Fields {
		label := field.Title
		if label == "" {
			label = field.Name
		}
		if field.Required {
			label += " *"
		}
		value := drafts.field(in.ID, field.Name, field.Default)
		ui.Column(c).Gap(t.Space.Px2).Children(func() {
			comp.Text(c, comp.TextProps{Text: label, Style: t.Text.Caption, Color: t.Color.Fg.Muted})
			if field.Kind == "enum" && len(field.Options) > 0 {
				options := make([]comp.Option[string], 0, len(field.Options))
				for _, option := range field.Options {
					options = append(options, comp.Option[string]{Value: option, Label: option})
				}
				comp.Select(c, comp.SelectProps[string]{
					Selected: value, Options: options, Placeholder: field.Hint, A11yName: label,
				})
				return
			}
			if field.Kind == "boolean" {
				comp.Select(c, comp.SelectProps[string]{
					Selected: value,
					Options: []comp.Option[string]{
						{Value: "true", Label: locales.ConvElicitationYes()},
						{Value: "false", Label: locales.ConvElicitationNo()},
					},
					A11yName: label,
				})
				return
			}
			comp.Input(c, comp.InputProps{Value: value, Placeholder: field.Hint, A11yName: label})
		})
	}
	ui.Row(c).Gap(t.Space.Px6).Children(func() {
		decline := comp.Button(c, comp.ButtonProps{Label: locales.ConvReject(), Variant: comp.Secondary, Size: comp.SizeSM})
		if decline.Clicked() && onRespond != nil {
			raw, _ := json.Marshal(core.ElicitationResponse{Action: "decline"})
			onRespond(in.ID, core.Response{Answered: true, Data: raw})
			drafts.Clear(in.ID)
		}
		submit := comp.Button(c, comp.ButtonProps{
			Label: locales.ConvSubmit(), Variant: comp.Primary, Size: comp.SizeSM,
			Disabled: !drafts.Complete(in.ID, req.Fields),
		})
		if submit.Clicked() && onRespond != nil {
			raw, _ := json.Marshal(core.ElicitationResponse{Action: "accept", Content: drafts.values(in.ID)})
			onRespond(in.ID, core.Response{Answered: true, Data: raw})
			drafts.Clear(in.ID)
		}
	})
}
