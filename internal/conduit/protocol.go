// Package conduit implements the Conduit plugin protocol (version 1) for bujo.
//
// Conduit runs the plugin as a short-lived process, once per request:
//
//	bujo conduit manifest        → Manifest JSON on stdout
//	bujo conduit call <tool>     → CallRequest JSON on stdin, CallResult JSON on stdout
//	bujo conduit view <name>     → ViewResult JSON on stdout (a surface scene);
//	                               an optional ViewRequest JSON on stdin
//
// A tool-level failure (bad arguments, unknown id) is reported as
// {"ok": false, "error": "..."} with exit status 0. A non-zero exit status
// means the protocol itself failed; Conduit then reports stderr instead.
//
// The protocol is described in Conduit's docs/plugins.md.
package conduit

import "encoding/json"

// ProtocolVersion is the Conduit plugin protocol this package speaks.
const ProtocolVersion = 1

// Manifest describes the plugin to Conduit.
type Manifest struct {
	Protocol    int    `json:"protocol"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	// Guide is Markdown for the agent: when to use the tools and how the
	// domain works. Conduit adds it to the system prompt once.
	Guide string `json:"guide,omitempty"`
	Tools []Tool `json:"tools"`
	Views []View `json:"views,omitempty"`
}

// Tool is one callable operation.
type Tool struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// InputSchema is a JSON Schema object for the call's args.
	InputSchema map[string]any `json:"input_schema"`
	// Effect is "read" (no change to any data) or "write".
	Effect string `json:"effect"`
	// Changes names the views a successful call may change, so Conduit can
	// redraw tiles bound to them without asking the plugin.
	Changes []string `json:"changes,omitempty"`
}

// View is a scene the plugin can draw for a rich client.
type View struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Title       string `json:"title"`
	// Sheet marks a view that is opened from a row of another view and takes
	// arguments, rather than being a tile of its own.
	Sheet bool `json:"sheet,omitempty"`
}

// SheetCapability is what a gateway that opens sheets lists in a
// ViewRequest's Supports.
const SheetCapability = "surface.sheet.v1"

// ViewRequest is what a newer Conduit writes on stdin for `view`. An older
// one writes nothing, which reads as the zero request.
type ViewRequest struct {
	Protocol int    `json:"protocol"`
	View     string `json:"view"`
	// Args are the arguments of a sheet view, from the row that opened it.
	Args map[string]any `json:"args,omitempty"`
	// Supports names what the gateway can show beyond the first vocabulary.
	Supports []string `json:"supports,omitempty"`
}

// CallRequest is what Conduit writes on stdin for `call`.
type CallRequest struct {
	Protocol int             `json:"protocol"`
	Tool     string          `json:"tool"`
	Args     json.RawMessage `json:"args"`
	Context  CallContext     `json:"context"`
}

// CallContext says who is calling and from where.
type CallContext struct {
	// Origin is "agent" (a model turn), "tap" (a user gesture on a rich
	// client, no model involved) or "cli" (conduit plugins call).
	Origin    string `json:"origin,omitempty"`
	Principal string `json:"principal,omitempty"`
}

// CallResult is what the plugin writes on stdout for `call`.
type CallResult struct {
	OK bool `json:"ok"`
	// Content is Markdown for the model (or a person).
	Content string `json:"content,omitempty"`
	// Data is the structured result, for programs.
	Data any `json:"data,omitempty"`
	// Error is a short sentence saying what went wrong, when OK is false.
	Error string `json:"error,omitempty"`
	// Changed names the views this call changed.
	Changed []string `json:"changed,omitempty"`
}

// ViewResult is what the plugin writes on stdout for `view`.
type ViewResult struct {
	OK    bool   `json:"ok"`
	Title string `json:"title,omitempty"`
	// Root is the scene's root node in Conduit's surface vocabulary.
	Root  any    `json:"root,omitempty"`
	Error string `json:"error,omitempty"`
}
